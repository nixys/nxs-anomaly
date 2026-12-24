package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type IncidentPair struct {
	Group    string `json:"group_id"`
	Episode  string `json:"episode_id"`
	Service  string `json:"service"`
	Severity string `json:"severity"`
	Seconds  int    `json:"seconds"`
	Basis    string `json:"basis"`
}

// Only the selected incident's first episode anchors the comparison. Never
// expose raw labels, payloads, other teams or episodes already linked elsewhere.
func (s *pgStore) IncidentPairs(ctx context.Context, team string, anchor IncidentEpisode) ([]IncidentPair, error) {
	rows, err := s.pool.Query(ctx, `
 WITH facts AS NOT MATERIALIZED (
 SELECT g.id,g.created_at,g.severity,g.data->>'episode_id' ep,
 coalesce(nullif(g.data#>>'{labels,service}',''),nullif(i.data#>>'{technical_service,name}',''),i.name) svc,
 nullif(g.data#>>'{labels,depends_on}','') dep,
 nullif(g.data#>>'{labels,correlation_id}','') key,
 nullif(g.data#>>'{labels,alertname}','') rule,
 nullif(g.data#>>'{labels,instance}','') host
 FROM nxs_anomaly_alert_groups g JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 WHERE i.team_id=$1 AND i.deleted_at IS NULL
 )
 SELECT b.id,b.ep,b.svc,coalesce(b.severity,''),abs(extract(epoch from b.created_at-a.created_at))::int,
 CASE WHEN a.key=b.key THEN 'correlation'
 WHEN a.key IS NOT NULL AND b.key IS NOT NULL THEN 'conflict'
 WHEN a.dep=b.svc OR b.dep=a.svc OR a.dep=b.dep THEN 'dependency'
 WHEN a.svc=b.svc AND a.rule=b.rule AND a.host=b.host THEN 'instance'
 ELSE 'independent' END AS basis
 FROM facts a JOIN facts b ON b.created_at BETWEEN a.created_at-interval '5 minutes' AND a.created_at+interval '5 minutes'
 WHERE a.id=$2 AND a.ep=$3 AND b.id<>a.id AND b.ep<>''
 AND (a.key=b.key OR a.dep=b.svc OR b.dep=a.svc OR a.dep=b.dep OR (a.svc=b.svc AND a.rule=b.rule))
 AND NOT EXISTS (SELECT 1 FROM nxs_incident_episodes l WHERE l.group_id=b.id AND l.episode_id=b.ep AND l.unlinked_at IS NULL)
 ORDER BY 6,5,b.id LIMIT 30`, team, anchor.Group, anchor.Episode)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[IncidentPair])
}
