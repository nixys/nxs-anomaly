package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

// ImpactChange is captured before operators can rewrite alert status. Entries
// follow envelope order, including upstream resolves without an open group.
type ImpactChange struct {
	Alert    map[string]any
	Key      string
	Resolved bool
}

func saveImpactChanges(ctx context.Context, tx pgx.Tx, events []ImpactChange) error {
	if len(events) == 0 {
		return nil
	}
	integration := utils.StrVal(events[0].Alert, "integration_id")
	labels := make([]map[string]string, 0, len(events))
	var resolved []string
	for _, event := range events {
		if event.Resolved {
			resolved = append(resolved, signalHash(event.Key))
		} else {
			m, _ := utils.CoerceLabelMap(event.Alert["labels"])
			labels = append(labels, m)
		}
	}
	// Ingest holds the integration lock. Lock only candidate services in id
	// order, then re-read the open snapshot after any concurrent writer.
	// A recovery-only envelope needs no rule evaluation. Mixed envelopes
	// also need the firing candidates, including signals opened in this batch.
	const recoveries = `SELECT o.service_id FROM nxs_impact_signals sig
 JOIN nxs_impact_outages o ON o.id=sig.outage_id
 WHERE sig.integration_id=$1 AND sig.signal_key=ANY($2::text[])
 AND sig.ended_at IS NULL AND o.ended_at IS NULL`
	const byTeam = `SELECT s.config FROM nxs_impact_services s
 JOIN nxs_anomaly_integrations i ON i.team_id=s.team_id AND i.id=$1 AND i.deleted_at IS NULL `
	const lock = ` ORDER BY s.id FOR UPDATE OF s`
	var rows pgx.Rows
	var err error
	if len(labels) == 0 {
		rows, err = tx.Query(ctx, byTeam+`WHERE s.id IN (`+recoveries+`)`+lock, integration, resolved)
	} else {
		rows, err = tx.Query(ctx, byTeam+`
 LEFT JOIN nxs_impact_outages o ON o.service_id=s.id AND o.ended_at IS NULL
 WHERE s.id IN (`+recoveries+`) OR EXISTS (
   SELECT 1 FROM jsonb_array_elements((s.config->'rules') || COALESCE(o.config->'rules','[]'::jsonb)) r
   WHERE r->>'integration_id'=i.id AND (r->'labels') <@ ANY($3::jsonb[]))`+lock, integration, resolved, labels)
	}
	if err != nil {
		return err
	}
	services, err := pgx.CollectRows(rows, pgx.RowTo[impact.Service])
	if err != nil {
		return err
	}
	for _, svc := range services {
		if err := recordServiceChanges(ctx, tx, svc, integration, events); err != nil {
			return err
		}
	}
	return nil
}

func signalHash(key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

// Match recovery by signal identity even when the labels have changed or an
// operator has already closed the corresponding alert group.
func recordServiceChanges(ctx context.Context, tx pgx.Tx, svc impact.Service, integration string, events []ImpactChange) error {
	var id string
	var snapshot impact.Service
	err := tx.QueryRow(ctx, `SELECT id,config FROM nxs_impact_outages WHERE service_id=$1 AND ended_at IS NULL`, svc.ID).Scan(&id, &snapshot)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	for _, event := range events {
		a := event.Alert
		key := signalHash(event.Key)
		at, err := utils.ParseDatetime(utils.StrVal(a, "received_at"))
		if err != nil {
			return err
		}
		start, _ := utils.ParseDatetime(utils.StrVal(a, "starts_at"))
		if event.Resolved {
			if id == "" {
				continue
			}
			end, err := utils.ParseDatetime(utils.StrVal(a, "ends_at"))
			if err != nil || end.IsZero() || end.After(at.Add(time.Second)) {
				end = at
			}
			tag, err := tx.Exec(ctx, `UPDATE nxs_impact_signals SET ended_at=$4
    WHERE outage_id=$1 AND integration_id=$2 AND signal_key=$3 AND ended_at IS NULL
      AND started_at <= $4 AND ($5::timestamptz IS NULL OR started_at <= $5)`, id, integration, key, end, nullableStart(start))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			tag, err = tx.Exec(ctx, `UPDATE nxs_impact_outages
    SET ended_at=(SELECT max(ended_at) FROM nxs_impact_signals WHERE outage_id=$1)
    WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM nxs_impact_signals WHERE outage_id=$1 AND ended_at IS NULL)`, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				id = ""
			}
			continue
		}
		labels, _ := utils.CoerceLabelMap(a["labels"])
		if id == "" {
			snapshot = svc
		}
		pct := snapshot.Match(integration, labels)
		if !snapshot.Enabled || pct == 0 {
			continue
		}
		if start.IsZero() || start.After(at.Add(time.Second)) {
			start = at
		}
		// A second source may deliver its firing after the first has recovered.
		// Reuse the overlapping outage and its original tariff. Replays of the
		// same signal must never reopen a closed interval.
		var replay bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (
      SELECT 1 FROM nxs_impact_signals sig JOIN nxs_impact_outages o ON o.id=sig.outage_id
      WHERE o.service_id=$1 AND sig.integration_id=$2 AND sig.signal_key=$3 AND sig.ended_at>$4)`,
			svc.ID, integration, key, start).Scan(&replay)
		if err != nil {
			return err
		}
		if replay {
			continue
		}
		if id == "" {
			var previous string
			var prior impact.Service
			err := tx.QueryRow(ctx, `SELECT id,config FROM nxs_impact_outages
    WHERE service_id=$1 AND ended_at>$2 ORDER BY ended_at DESC LIMIT 1`, svc.ID, start).Scan(&previous, &prior)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if previous != "" {
				pct = prior.Match(integration, labels)
				if pct == 0 {
					continue
				}
				if _, err := tx.Exec(ctx, "UPDATE nxs_impact_outages SET ended_at=NULL WHERE id=$1", previous); err != nil {
					return err
				}
				id, snapshot = previous, prior
			} else {
				id = utils.MakeID("down")
				if _, err := tx.Exec(ctx, "INSERT INTO nxs_impact_outages(id,service_id,config,started_at) VALUES($1,$2,$3,$4)", id, svc.ID, snapshot, start); err != nil {
					return err
				}
			}
		}
		// The service lock serializes matching signals. A repeat firing can
		// associate a new episode without opening another priced interval.
		var inserted bool
		err = tx.QueryRow(ctx, `WITH added AS (
    INSERT INTO nxs_impact_signals(outage_id,integration_id,signal_key,group_id,percent,started_at)
    VALUES ($1,$2,$3,$4,$5,$6)
    ON CONFLICT DO NOTHING RETURNING id
), linked AS (
    INSERT INTO nxs_impact_signal_episodes(signal_id,group_id,episode_id)
    SELECT id, $4, $7 FROM (
        SELECT id FROM added
        UNION ALL
        SELECT id FROM nxs_impact_signals
        WHERE outage_id=$1 AND integration_id=$2 AND signal_key=$3 AND ended_at IS NULL
    ) active WHERE $7::text <> '' AND $4::text <> ''
    ON CONFLICT DO NOTHING
)
SELECT EXISTS(SELECT 1 FROM added)`, id, integration, key, utils.StrVal(a, "alert_group_id"), pct, start, utils.StrVal(a, "episode_id")).Scan(&inserted)
		if err != nil {
			return err
		}
		if inserted {
			if _, err := tx.Exec(ctx, `UPDATE nxs_impact_outages SET started_at=$2
     WHERE id=$1 AND started_at>$2 AND NOT EXISTS
       (SELECT 1 FROM nxs_impact_outages prev WHERE prev.service_id=$3 AND prev.ended_at > $2)`, id, start, svc.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
func nullableStart(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

type ImpactOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Team string `json:"team_id"`
}
type ImpactCatalog struct {
	Teams    []ImpactOption   `json:"teams"`
	Sources  []ImpactOption   `json:"sources"`
	Users    []ImpactOption   `json:"users"`
	Managers []ImpactOption   `json:"managers"`
	Services []impact.Service `json:"services"`
}

func (s *pgStore) IsImpactManager(ctx context.Context, user string) bool {
	var ok bool
	return s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM nxs_impact_managers WHERE user_id=$1)", user).Scan(&ok) == nil && ok
}

type ImpactStore interface {
	OperationsStore
	IsImpactManager(context.Context, string) bool
	ImpactCatalog(context.Context, authz.Actor) (ImpactCatalog, error)
	SaveImpact(context.Context, impact.Service, string, AuditEvent) error
	ImpactHistory(context.Context, []string, time.Time, time.Time, string) ([]impact.Outage, []impact.Span, error)
}

func (s *pgStore) ImpactCatalog(ctx context.Context, actor authz.Actor) (ImpactCatalog, error) {
	var c ImpactCatalog
	admin := actor.Role == authz.RoleAdmin
	manager := actor.Role == authz.RoleManager || actor.Finance
	rows, err := s.pool.Query(ctx, `SELECT id,name,'' FROM nxs_anomaly_teams t WHERE $1 OR ($2 AND t.id=ANY($3::text[])) OR (NOT $2 AND EXISTS
 (SELECT 1 FROM nxs_impact_managers m WHERE m.team_id=t.id AND user_id=$4)) ORDER BY name`, admin || (manager && !actor.TeamScoped), manager, actor.TeamIDs, actor.ID)
	if err != nil {
		return c, err
	}
	c.Teams, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ImpactOption])
	if err != nil {
		return c, err
	}
	ids := []string{}
	for _, t := range c.Teams {
		ids = append(ids, t.ID)
	}
	if admin {
		rows, err = s.pool.Query(ctx, `SELECT id,username,'' FROM nxs_anomaly_users ORDER BY username`)
		if err != nil {
			return c, err
		}
		c.Users, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ImpactOption])
		if err != nil {
			return c, err
		}
		rows, err = s.pool.Query(ctx, `SELECT user_id,username,team_id FROM nxs_impact_managers JOIN nxs_anomaly_users ON id=user_id ORDER BY username`)
		if err != nil {
			return c, err
		}
		c.Managers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ImpactOption])
		if err != nil {
			return c, err
		}
	}
	rows, err = s.pool.Query(ctx, `SELECT id,name,team_id FROM nxs_anomaly_integrations WHERE team_id=ANY($1) AND deleted_at IS NULL ORDER BY name`, ids)
	if err != nil {
		return c, err
	}
	c.Sources, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ImpactOption])
	if err != nil {
		return c, err
	}
	rows, err = s.pool.Query(ctx, `SELECT config FROM nxs_impact_services WHERE team_id=ANY($1) ORDER BY config->>'name'`, ids)
	if err != nil {
		return c, err
	}
	c.Services, err = pgx.CollectRows(rows, pgx.RowTo[impact.Service])
	return c, err
}

var ErrImpactDependency = errors.New("dependencies must be distinct services from the same team and cannot form a cycle")

// Serialize graph edits for one team. Checking the graph before the transaction
// would let two simultaneous requests add opposite edges.
func validateImpactLinks(ctx context.Context, tx pgx.Tx, svc impact.Service) error {
	if _, err := tx.Exec(ctx, "SELECT id FROM nxs_anomaly_teams WHERE id=$1 FOR UPDATE", svc.Team); err != nil {
		return err
	}
	var valid bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE upstream(id) AS (
   SELECT id FROM nxs_impact_services WHERE team_id=$1 AND id=ANY($2::text[])
   UNION
   SELECT jsonb_array_elements_text(config->'depends_on')
   FROM nxs_impact_services JOIN upstream USING(id) WHERE team_id=$1
 )
 SELECT (SELECT count(*) FROM nxs_impact_services WHERE team_id=$1 AND id=ANY($2::text[]))=cardinality($2::text[])
    AND NOT EXISTS(SELECT 1 FROM upstream WHERE id=$3)`, svc.Team, svc.DependsOn, svc.ID).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrImpactDependency
	}
	return nil
}

func (s *pgStore) SaveImpact(ctx context.Context, svc impact.Service, user string, audit AuditEvent) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if len(svc.DependsOn) > 0 {
		if err := validateImpactLinks(ctx, tx, svc); err != nil {
			return err
		}
	}
	switch {
	case user != "" && svc.Enabled:
		_, err = tx.Exec(ctx, "INSERT INTO nxs_impact_managers(team_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", svc.Team, user)
	case user != "":
		_, err = tx.Exec(ctx, "DELETE FROM nxs_impact_managers WHERE team_id=$1 AND user_id=$2", svc.Team, user)
	case audit.Action == "create":
		_, err = tx.Exec(ctx, "INSERT INTO nxs_impact_services(id,team_id,config) VALUES($1,$2,$3)", svc.ID, svc.Team, svc)
	default:
		err = tx.QueryRow(ctx, "UPDATE nxs_impact_services SET config=$3 WHERE id=$1 AND team_id=$2 RETURNING id", svc.ID, svc.Team, svc).Scan(&svc.ID)
	}
	if err != nil {
		return err
	}
	if user == "" {
		_, err = tx.Exec(ctx, `INSERT INTO nxs_impact_topology(service_id,team_id,name,customer,enabled,parents)
 SELECT id,team_id,config->>'name',COALESCE(config->>'customer',''),(config->>'enabled')::boolean,COALESCE(config->'depends_on','[]'::jsonb)
 FROM nxs_impact_services WHERE id=$1 AND team_id=$2`, svc.ID, svc.Team)
		if err != nil {
			return err
		}
	}
	if err = insertAuditEventExec(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *pgStore) ImpactHistory(ctx context.Context, ids []string, from, to time.Time, group string) ([]impact.Outage, []impact.Span, error) {
	return impactHistoryFrom(ctx, s.pool, ids, from, to, group)
}
func impactHistoryFrom(ctx context.Context, db costReader, ids []string, from, to time.Time, group string) ([]impact.Outage, []impact.Span, error) {
	// Include competitors even for a single alert group. A short report
	// may need older overlaps for a still-active outage's cumulative threshold.
	rows, err := db.Query(ctx, `WITH selected AS (
   SELECT o.id, o.started_at, o.config->>'team_id' AS team, o.config->>'revenue_group' AS revenue
   FROM nxs_impact_outages o
   WHERE o.service_id=ANY($1) AND o.started_at<$3 AND (o.ended_at IS NULL OR o.ended_at>$2)
     AND ($4='' OR EXISTS (SELECT 1 FROM nxs_impact_signals g WHERE g.outage_id=o.id AND (g.group_id=$4
       OR EXISTS (SELECT 1 FROM nxs_impact_signal_episodes l WHERE l.signal_id=g.id AND l.group_id=$4))))
 ), shared AS (
   SELECT team,revenue,min(started_at) AS earliest FROM selected WHERE revenue<>'' GROUP BY team,revenue
 )
 SELECT o.id,o.config,o.started_at,o.ended_at,o.first_ack_at,o.customer_response_at,o.review,s.integration_id,s.started_at,s.ended_at,s.percent,s.group_id,
 ARRAY(SELECT DISTINCT l.group_id FROM nxs_impact_signal_episodes l
       WHERE l.signal_id=s.id AND l.group_id<>s.group_id ORDER BY l.group_id)
 FROM nxs_impact_outages o JOIN nxs_impact_signals s ON o.id=s.outage_id
 WHERE o.service_id=ANY($1) AND o.started_at<$3 AND (o.id IN (SELECT id FROM selected)
 OR EXISTS (SELECT 1 FROM shared WHERE team=o.config->>'team_id' AND revenue=o.config->>'revenue_group'
            AND (o.ended_at IS NULL OR o.ended_at>earliest)))
 ORDER BY o.started_at DESC,o.id,s.id`, ids, from, to, group)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []impact.Outage
	sources := map[string]bool{}
	for rows.Next() {
		var o impact.Outage
		var a impact.Span
		var linked []string
		var end, stop *time.Time
		if err := rows.Scan(&o.ID, &o.Service, &o.Start, &end, &o.FirstACK, &o.CustomerResponse, &o.Review, &a.Integration, &a.Start, &stop, &a.Percent, &a.Group, &linked); err != nil {
			return nil, nil, err
		}
		// A threshold belongs to the whole outage. Include maintenance
		// before the visible report interval when computing accumulated loss.
		if o.Start.Before(from) {
			from = o.Start
		}
		if end != nil {
			o.End = *end
		}
		if stop != nil {
			a.End = *stop
		}
		if len(out) == 0 || out[len(out)-1].ID != o.ID {
			out = append(out, o)
		}
		last := &out[len(out)-1]
		last.Signals = append(last.Signals, a)
		last.LinkedGroups = append(last.LinkedGroups, linked...)
		sources[a.Integration] = true
	}
	if rows.Err() != nil || len(out) == 0 {
		return out, nil, rows.Err()
	}
	windows, err := impactWindowsFrom(ctx, db, sources, from, to)
	return out, windows, err
}

func (s *pgStore) impactWindows(ctx context.Context, sources map[string]bool, from, to time.Time) ([]impact.Span, error) {
	return impactWindowsFrom(ctx, s.pool, sources, from, to)
}
func impactWindowsFrom(ctx context.Context, db costReader, sources map[string]bool, from, to time.Time) ([]impact.Span, error) {
	rows, err := db.Query(ctx, `SELECT data->'integration_ids',starts_at,ends_at FROM nxs_anomaly_maintenance_windows WHERE starts_at<$2 AND ends_at>$1
 UNION ALL SELECT integration_ids,starts_at,ends_at FROM nxs_impact_maintenance WHERE starts_at<$2 AND ends_at>$1`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var windows []impact.Span
	for rows.Next() {
		var integrations []string
		var w impact.Span
		if err := rows.Scan(&integrations, &w.Start, &w.End); err != nil {
			return nil, err
		}
		for _, id := range integrations {
			if sources[id] {
				w.Integration = id
				windows = append(windows, w)
			}
		}
	}
	return windows, rows.Err()
}

type ResponseStore interface {
	RecordCustomerResponse(context.Context, string, []string, time.Time, AuditEvent) (bool, error)
}

func (s *pgStore) RecordCustomerResponse(ctx context.Context, id string, teams []string, at time.Time, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE nxs_impact_outages SET customer_response_at=$3
 WHERE id=$1 AND config->>'team_id'=ANY($2::text[]) AND started_at<=$3 AND customer_response_at IS NULL
 AND (config#>>'{objectives,response_minutes}')::integer>0`, id, teams, at)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
