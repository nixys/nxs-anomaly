package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type RedmineReview struct {
	Marker   string    `json:"marker"`
	Group    string    `json:"group_id"`
	Episode  string    `json:"episode"`
	Project  string    `json:"project"`
	Updated  time.Time `json:"updated"`
	Delivery string    `json:"delivery"`
}

const pendingRedmine = `d.issue_id=0 AND (d.status='unknown'
 OR (d.status='sending' AND d.updated < now()-interval '2 minutes'))`

const matchingRedmine = `n.idempotency_key=d.marker AND n.channel='issue'
 AND n.data->'payload'->>'tracker_type'='redmine'
 AND n.data->'payload'->>'marker'=d.marker`

// A retained dispatch can outlive its notification. Keep it visible without
// exposing delivery credentials or attempting to reconstruct the request.
func (s *pgStore) RedmineReviews(ctx context.Context, limit, offset int) ([]RedmineReview, error) {
	rows, err := s.pool.Query(ctx, `SELECT d.marker,d.group_id,d.episode,d.project,d.updated,coalesce(n.status,'missing')
 FROM nxs_redmine_dispatch d LEFT JOIN nxs_anomaly_notifications n ON `+matchingRedmine+`
 WHERE `+pendingRedmine+` ORDER BY d.updated DESC,d.marker LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RedmineReview])
}

// The existing worker owns the provider token. Revive only a terminal
// notification bound to a disputed reservation, retaining its attempt history.
func (s *pgStore) QueueRedmineReview(ctx context.Context, marker string, audit AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r, err := tx.Exec(ctx, `UPDATE nxs_anomaly_notifications n
 SET status='retry_scheduled',next_retry_at=$2::timestamptz,updated_at=$2::timestamptz,
 data=jsonb_set(n.data,'{payload,reconcile_only}','true') ||
 jsonb_build_object('status','retry_scheduled','next_retry_at',$2::text,'updated_at',$2::text)
 FROM nxs_redmine_dispatch d
 WHERE d.marker=$1 AND n.status IN ('failed','skipped') AND `+matchingRedmine+` AND `+pendingRedmine, marker, audit.OccurredAt)
	if err != nil || r.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, audit); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
