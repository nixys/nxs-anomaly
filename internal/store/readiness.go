package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// These are server-wide observations, never scoped to individual teams.
// Null lag is distinct from a measured zero (idle or absent standbys).
type ReplicationSnapshot struct {
	Connected      int      `json:"connected"`
	Streaming      int      `json:"streaming"`
	Synchronous    int      `json:"synchronous"`
	ReplayBytes    *int64   `json:"replay_bytes"`
	FlushMS        *float64 `json:"flush_ms"`
	SyncWaiters    int      `json:"sync_waiters"`
	FullVisibility bool     `json:"full_visibility"`
}

func (s *pgStore) ReplicationSnapshot(ctx context.Context) (ReplicationSnapshot, error) {
	var v ReplicationSnapshot
	err := s.pool.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE state='streaming'),
 count(*) FILTER (WHERE state='streaming' AND sync_state IN ('sync','quorum')),
 max(pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn))::bigint,
 max(extract(epoch FROM flush_lag)*1000)::float8,
 (SELECT count(*) FROM pg_stat_activity WHERE wait_event='SyncRep'),
 pg_has_role(current_user,'pg_read_all_stats','USAGE')
FROM pg_stat_replication`).Scan(&v.Connected, &v.Streaming, &v.Synchronous, &v.ReplayBytes, &v.FlushMS, &v.SyncWaiters, &v.FullVisibility)
	return v, err
}

type ChannelAttempts struct {
	Channel     string   `json:"channel"`
	Delivered   int      `json:"delivered"`
	Failed      int      `json:"failed"`
	Skipped     int      `json:"skipped"`
	Retries     int      `json:"retries"`
	Denied      int      `json:"denied"`
	RateLimited int      `json:"rate_limited"`
	P95MS       *float64 `json:"p95_ms"`
}

// Only fixed counts and timings leave the DB. Do not fetch addresses,
// provider responses or failure details, which may contain secrets.
func (s *pgStore) ChannelAttempts(ctx context.Context) ([]ChannelAttempts, error) {
	rows, err := s.pool.Query(ctx, `
SELECT CASE WHEN channel='chatops' AND data->>'provider_status'='slack_chatops' THEN 'slack'
            WHEN channel='chatops' AND data->>'provider_status'='mattermost_chatops' THEN 'mattermost'
            ELSE channel END,
 count(*) FILTER (WHERE status='delivered'),
 count(*) FILTER (WHERE status='failed'),
 count(*) FILTER (WHERE status='skipped'),
 count(*) FILTER (WHERE attempt>1),
 count(*) FILTER (WHERE status='failed' AND data->>'provider_code' IN ('401','403')),
 count(*) FILTER (WHERE status='failed' AND data->>'provider_code'='429'),
 percentile_cont(0.95) WITHIN GROUP (ORDER BY (data->>'duration_ms')::float8)
    FILTER (WHERE status IN ('failed','delivered') AND jsonb_typeof(data->'duration_ms')='number')
FROM nxs_anomaly_notification_delivery_attempts
WHERE created_at >= now()-interval '24 hours' AND created_at <= now() AND channel IS NOT NULL
GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ChannelAttempts])
}
