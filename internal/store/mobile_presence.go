package store

import (
	"context"
	"time"
)

// Store the last successful stream flush, not a claim of device delivery.
func (s *pgStore) TouchMobileStream(ctx context.Context, user string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO nxs_mobile_presence(user_id) VALUES ($1)
 ON CONFLICT(user_id) DO UPDATE SET seen=now() WHERE nxs_mobile_presence.seen<now()-interval '15 seconds'`, user)
	return err
}
func (s *pgStore) MobileStreams(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.pool.Query(ctx, "SELECT user_id,seen FROM nxs_mobile_presence WHERE seen>now()-interval '90 seconds'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]time.Time{}
	for rows.Next() {
		var id string
		var t time.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		seen[id] = t
	}
	return seen, rows.Err()
}
