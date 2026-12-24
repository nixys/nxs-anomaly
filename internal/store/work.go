package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

// Shared by the live ledger and the repeatable-read financial snapshot.
type costReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type WorkStore interface {
	WorkEpisodes(context.Context, string, time.Time, time.Time, []string) (map[string]QualityFact, error)
	WorkEntries(context.Context, string, string, time.Time, time.Time) ([]impact.WorkEntry, error)
	SaveWork(context.Context, impact.WorkEntry, AuditEvent) (bool, error)
}

func (s *pgStore) WorkEntries(ctx context.Context, team, currency string, from, to time.Time) ([]impact.WorkEntry, error) {
	return workEntriesFrom(ctx, s.pool, team, currency, from, to)
}

func workEntriesFrom(ctx context.Context, db costReader, team, currency string, from, to time.Time) ([]impact.WorkEntry, error) {
	rows, err := db.Query(ctx, `SELECT data FROM nxs_episode_work
 WHERE team_id=$1 AND currency=$2 AND superseded_at IS NULL AND started_at<$4
 AND (ended_at>$3 OR (ended_at IS NULL AND started_at>=$3)) ORDER BY started_at,entry_id`, team, currency, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[impact.WorkEntry])
}

func (s *pgStore) SaveWork(ctx context.Context, w impact.WorkEntry, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize financial edits for this team, independent of the ingest lock.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "work:"+w.Team); err != nil {
		return false, err
	}
	if w.Revision > 0 {
		tag, err := tx.Exec(ctx, `UPDATE nxs_episode_work SET superseded_at=now() WHERE team_id=$1 AND entry_id=$2 AND revision=$3
 AND data->>'episode_id'=$4 AND currency=$5 AND superseded_at IS NULL`, w.Team, w.ID, w.Revision, w.Episode, w.Currency)
		if err != nil || tag.RowsAffected() != 1 {
			return false, err
		}
	}
	// The first signal determines attribution. Never trust client-supplied dimensions.
	err = tx.QueryRow(ctx, `SELECT i.id, COALESCE(i.data#>>'{technical_service,name}',i.data->>'name',''),
 COALESCE(NULLIF(a.data#>>'{labels,alertname}',''),NULLIF(a.route_id,''),'')
 FROM nxs_anomaly_alert_groups g JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 LEFT JOIN LATERAL (SELECT data,route_id FROM nxs_anomaly_alerts
 WHERE alert_group_id=g.id AND data->>'episode_id'=$3 ORDER BY received_at,id LIMIT 1) a ON true
 WHERE g.id=$1 AND i.team_id=$2 AND i.deleted_at IS NULL AND
 (g.data->>'episode_id'=$3 OR a.data IS NOT NULL) FOR SHARE OF g,i`, w.Group, w.Team, w.Episode).Scan(&w.Integration, &w.Service, &w.Rule)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A correction must retain the original rate context and episode attribution.
	var previous impact.WorkEntry
	err = tx.QueryRow(ctx, `SELECT data FROM nxs_episode_work WHERE team_id=$1 AND data->>'episode_id'=$2 ORDER BY recorded_at,entry_id LIMIT 1`, w.Team, w.Episode).Scan(&previous)
	if err == nil {
		if previous.Group != w.Group {
			return false, nil
		}
		w.Integration, w.Service, w.Rule = previous.Integration, previous.Service, previous.Rule
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var end any
	if w.User != "" {
		end = w.End
		var conflict bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nxs_episode_work
 WHERE team_id=$1 AND data->>'user_id'=$2 AND superseded_at IS NULL AND started_at<$3 AND ended_at>$4
 AND (currency<>$5 OR (data->>'hourly')::bigint<>$6))`, w.Team, w.User, w.End, w.Start, w.Currency, w.Hourly).Scan(&conflict)
		if err != nil || conflict {
			return false, err
		}
	}
	w.Revision++
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_episode_work(team_id,entry_id,revision,currency,started_at,ended_at,data)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, w.Team, w.ID, w.Revision, w.Currency, w.Start, end, w)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// Include work-only episodes and the first retained firing in the window.
// Night is 22:00–06:00 UTC. Count distinct recipients, excluding resolutions.
func (s *pgStore) WorkEpisodes(ctx context.Context, team string, from, to time.Time, work []string) (map[string]QualityFact, error) {
	rows, err := s.pool.Query(ctx, `WITH cohort AS (
 SELECT DISTINCT a.data->>'episode_id' ep,a.alert_group_id gid
 FROM nxs_anomaly_alerts a JOIN nxs_anomaly_integrations i ON i.id=a.integration_id
 WHERE i.team_id=$1 AND i.deleted_at IS NULL AND a.received_at >= $2 AND a.received_at < $3
 AND a.alert_group_id IS NOT NULL AND COALESCE(a.data->>'episode_id','')<>''
 AND a.status NOT IN ('ok','resolved','closed')
 AND NOT EXISTS (SELECT 1 FROM nxs_anomaly_alerts prior WHERE prior.alert_group_id=a.alert_group_id
 AND prior.data->>'episode_id'=a.data->>'episode_id' AND prior.received_at<$2
 AND prior.status NOT IN ('ok','resolved','closed'))
 UNION SELECT data->>'episode_id',data->>'group_id' FROM nxs_episode_work
 WHERE team_id=$1 AND data->>'episode_id'=ANY($4::text[]) AND superseded_at IS NULL
 )
 SELECT c.ep,c.gid,COALESCE(i.id,''),COALESCE(i.data#>>'{technical_service,name}',i.data->>'name',''),
 COALESCE(NULLIF(a.data#>>'{labels,alertname}',''),a.route_id,''),COALESCE(q.data->>'category','unknown'),
 COALESCE((q.data->>'first_useful')::boolean,false),
 (SELECT count(DISTINCT n.user_id) FROM nxs_anomaly_notifications n
 WHERE n.alert_group_id=c.gid AND n.data->>'episode_id'=c.ep AND n.status='delivered'
 AND COALESCE(n.data->>'reason','')<>'alert resolved' AND n.updated_at >= $2 AND n.updated_at < $3
 AND extract(hour FROM n.updated_at AT TIME ZONE 'UTC') NOT BETWEEN 6 AND 21)
 FROM cohort c
 LEFT JOIN nxs_anomaly_alert_groups g ON g.id=c.gid
 LEFT JOIN nxs_anomaly_integrations i ON i.id=g.integration_id AND i.team_id=$1
 LEFT JOIN LATERAL (SELECT data,route_id FROM nxs_anomaly_alerts WHERE alert_group_id=c.gid AND data->>'episode_id'=c.ep AND integration_id=i.id AND status NOT IN ('ok','resolved','closed') ORDER BY received_at,id LIMIT 1) a ON true
 LEFT JOIN LATERAL (SELECT data FROM nxs_episode_quality WHERE team_id=$1 AND group_id=c.gid AND episode_id=c.ep ORDER BY revision DESC LIMIT 1) q ON true`, team, from, to, work)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]QualityFact{}
	for rows.Next() {
		var ep string
		var v QualityFact
		if err = rows.Scan(&ep, &v.Group, &v.Integration, &v.Service, &v.Rule, &v.Category, &v.First, &v.Night); err != nil {
			return nil, err
		}
		result[ep] = v
	}
	return result, rows.Err()
}
