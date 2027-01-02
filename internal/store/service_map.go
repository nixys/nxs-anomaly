package store

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/authz"
)

type ServiceAlertGroup struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Severity  string `json:"severity"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	Job       string `json:"job"`
}

type ServiceAlerts struct {
	Count  int                 `json:"count"`
	Groups []ServiceAlertGroup `json:"groups"`
}

type ServiceNode struct {
	Active       *ServiceAlerts `json:"active,omitempty"`
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Incidents    []string       `json:"incidents"`
	Integrations []string       `json:"integrations"`
}

type ServiceEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Source string `json:"source"`
}

// IncidentSignal is internal evidence, never the API response.
type IncidentSignal struct {
	Incident, Title, Status, Episode, Group, Service, DependsOn string
	Environment, Project, Cluster, Namespace, CorrelationID     string
	Revision                                                    int
	Started                                                     time.Time
}

var ErrServiceMapLimit = errors.New("service map exceeds team limits")

// Read just the current, linked episode. Old groups may have been reopened.
// Missing episode time stays unknown when both the snapshot and alerts are gone.
const serviceSignalsSQL = `
SELECT c.id,c.revision,c.data->>'title',c.data->>'status',l.episode_id,g.id,i.id,
 coalesce(nullif(btrim(i.data#>>'{technical_service,name}'),''),
          nullif(btrim(g.data#>>'{labels,service}'),''),i.name,i.id),
 coalesce(g.data#>>'{labels,depends_on}',''),
 coalesce(nullif(g.data#>>'{labels,environment}',''),g.data#>>'{labels,env}',''),
 coalesce(g.data#>>'{labels,project}',''), coalesce(g.data#>>'{labels,cluster}',''),
 coalesce(g.data#>>'{labels,namespace}',''), coalesce(g.data#>>'{labels,correlation_id}',''),
 coalesce(nullif(g.data->>'episode_started_at','')::timestamptz,
          (SELECT min(a.received_at) FROM nxs_anomaly_alerts a
           WHERE a.alert_group_id=g.id AND a.data->>'episode_id'=l.episode_id))
FROM nxs_incidents c
JOIN nxs_incident_episodes l ON l.incident_id=c.id AND l.unlinked_at IS NULL
JOIN nxs_anomaly_alert_groups g ON g.id=l.group_id AND g.data->>'episode_id'=l.episode_id
JOIN nxs_anomaly_integrations i ON i.id=g.integration_id AND i.team_id=c.team_id AND i.deleted_at IS NULL
WHERE c.team_id=$1 AND c.data->>'status' IN ('draft','declared','mitigated','restored')
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(nullif(c.data->'required_teams','null')) t(team) WHERE team<>$1)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements(nullif(c.data->'episodes','null')) ep WHERE nullif(ep->>'team_id','')<>$1)
ORDER BY c.id,l.episode_id LIMIT 1001`

const serviceCatalogSQL = `
SELECT id,data#>>'{technical_service,name}',data#>'{technical_service,depends_on}'
FROM nxs_anomaly_integrations
WHERE team_id=$1 AND deleted_at IS NULL AND nullif(data#>>'{technical_service,name}','') IS NOT NULL
LIMIT 2001`

// Use only integrations from the team's catalog. Rank across integrations
// sharing a service and count all groups before limiting the detail payload.
var serviceAlertsSQL = `
WITH ranked AS (
 SELECT c.service, g.id, g.status, g.severity,
 count(*) OVER (PARTITION BY c.service) AS total,
 row_number() OVER (PARTITION BY c.service ORDER BY ` + severityRankSQL() + ` DESC,
  g.last_received_at DESC NULLS LAST, g.id) AS pos
 FROM unnest($1::text[], $2::text[]) AS c(integration_id,service)
 JOIN nxs_anomaly_alert_groups g ON g.integration_id=c.integration_id
 WHERE g.status IN ('open','acknowledged')
)
SELECT r.service,r.total,r.id,r.status,coalesce(r.severity,''),
 left(coalesce(nullif(g.data#>>'{labels,alertname}',''),nullif(g.data->>'title',''),r.id),200),
 left(coalesce(g.data#>>'{labels,cluster}',''),128),
 left(coalesce(g.data#>>'{labels,namespace}',''),128),
 left(coalesce(g.data#>>'{labels,service}',''),128),
 left(coalesce(g.data#>>'{labels,job}',''),128)
FROM ranked r JOIN nxs_anomaly_alert_groups g ON g.id=r.id
WHERE r.pos<=50 ORDER BY r.service,r.pos`

// Only project a business dependency if both names already occur on the
// technical map. Never expose the private financial catalog or customer data.
const serviceImpactSQL = `
WITH visible AS (
 SELECT id,btrim(config->>'name') AS name,config->'depends_on' AS parents
 FROM nxs_impact_services
 WHERE team_id=$1 AND config->>'enabled'='true' AND btrim(config->>'name')=ANY($2::text[])
)
SELECT DISTINCT child.name,parent.name FROM visible child
CROSS JOIN LATERAL jsonb_array_elements_text(nullif(child.parents,'null')) dep(id)
JOIN visible parent ON parent.id=dep.id AND child.name<>parent.name LIMIT 2001`

func serviceMapName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 200 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	return name
}

// The catalog, incident links and impact edges must reflect one snapshot.
func (s *pgStore) ServiceMap(ctx context.Context, team string) ([]ServiceNode, []ServiceEdge, []IncidentSignal, error) {
	if team == "" || !authz.FromContext(ctx).MayAccessTeam(team) {
		return nil, nil, nil, errors.New("team access required")
	}
	nodes := map[string]*ServiceNode{}
	edges := map[[2]string]ServiceEdge{}
	ids := map[string]bool{}
	signals := []IncidentSignal{}
	node := func(name string) *ServiceNode {
		if nodes[name] == nil {
			nodes[name] = &ServiceNode{ID: name, Name: name, Incidents: []string{}, Integrations: []string{}}
		}
		return nodes[name]
	}
	addEdge := func(from, to, source string) {
		if to == "" || from == to {
			return
		}
		node(to)
		key := [2]string{from, to}
		// Prefer configured over impact over label when evidence overlaps.
		if prev, ok := edges[key]; !ok || source < prev.Source {
			edges[key] = ServiceEdge{From: from, To: to, Source: source}
		}
	}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, serviceCatalogSQL, team)
		if err != nil {
			return err
		}
		var integration, name string
		var catalogIDs, serviceNames []string
		var deps []string
		count := 0
		_, err = pgx.ForEachRow(rows, []any{&integration, &name, &deps}, func() error {
			count++
			if count > 2000 {
				return ErrServiceMapLimit
			}
			id := serviceMapName(name)
			if id == "" {
				return nil
			}
			n := node(id)
			catalogIDs = append(catalogIDs, integration)
			serviceNames = append(serviceNames, id)
			n.Active = &ServiceAlerts{Groups: []ServiceAlertGroup{}}
			n.Integrations = append(n.Integrations, integration)
			for _, d := range deps {
				addEdge(id, serviceMapName(d), "configured")
			}
			if len(nodes) > 500 || len(edges) > 2000 {
				return ErrServiceMapLimit
			}
			return nil
		})
		if err != nil {
			return err
		}

		if len(catalogIDs) > 0 {
			rows, err = tx.Query(ctx, serviceAlertsSQL, catalogIDs, serviceNames)
			if err != nil {
				return err
			}
			var group ServiceAlertGroup
			var total int
			_, err = pgx.ForEachRow(rows, []any{
				&name, &total, &group.ID, &group.Status, &group.Severity, &group.Title,
				&group.Cluster, &group.Namespace, &group.Service, &group.Job,
			}, func() error {
				active := nodes[name].Active
				active.Count = total
				active.Groups = append(active.Groups, group)
				return nil
			})
			if err != nil {
				return err
			}
		}

		rows, err = tx.Query(ctx, serviceSignalsSQL, team)
		if err != nil {
			return err
		}
		var f IncidentSignal
		var dep string
		var started *time.Time
		_, err = pgx.ForEachRow(rows, []any{
			&f.Incident, &f.Revision, &f.Title, &f.Status, &f.Episode, &f.Group,
			&integration, &f.Service, &dep, &f.Environment, &f.Project, &f.Cluster,
			&f.Namespace, &f.CorrelationID, &started,
		}, func() error {
			ids[f.Incident] = true
			if len(ids) > 300 || len(signals) >= 1000 {
				return ErrServiceMapLimit
			}
			f.Started = time.Time{}
			if started != nil {
				f.Started = started.UTC()
			}
			f.Service = serviceMapName(f.Service)
			if f.Service == "" {
				f.Service = integration
			}
			n := node(f.Service)
			n.Integrations = append(n.Integrations, integration)
			n.Incidents = append(n.Incidents, f.Incident)
			f.DependsOn = serviceMapName(dep)
			if f.DependsOn == f.Service {
				f.DependsOn = ""
			}
			addEdge(f.Service, f.DependsOn, "label")
			signals = append(signals, f)
			if len(nodes) > 500 || len(edges) > 2000 {
				return ErrServiceMapLimit
			}
			return nil
		})
		if err != nil || len(nodes) < 2 {
			return err
		}

		rows, err = tx.Query(ctx, serviceImpactSQL, team, slices.Collect(maps.Keys(nodes)))
		if err != nil {
			return err
		}
		var from, to string
		_, err = pgx.ForEachRow(rows, []any{&from, &to}, func() error {
			addEdge(from, to, "impact")
			if len(edges) > 2000 {
				return ErrServiceMapLimit
			}
			return nil
		})
		return err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	out := make([]ServiceNode, 0, len(nodes))
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		n := nodes[id]
		slices.Sort(n.Integrations)
		n.Integrations = slices.Compact(n.Integrations)
		slices.Sort(n.Incidents)
		n.Incidents = slices.Compact(n.Incidents)
		out = append(out, *n)
	}
	links := make([]ServiceEdge, 0, len(edges))
	for _, edge := range edges {
		links = append(links, edge)
	}
	slices.SortFunc(links, func(a, b ServiceEdge) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To)) })
	return out, links, signals, nil
}
