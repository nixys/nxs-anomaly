package store

import (
	"context"
	"fmt"
	"math"
	"time"
)

// AcquireDeliveryPermit serializes both the initial burst and subsequent
// refills across workers. The clock is sampled AFTER acquiring the row lock:
// transaction-start now() can be stale by the time a competing caller wins it.
func (s *pgStore) AcquireDeliveryPermit(ctx context.Context, key string, rate int) (time.Time, error) {
	if rate < 0 || rate > 1000 {
		return time.Time{}, fmt.Errorf("delivery rate must be between 0 and 1000")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `INSERT INTO nxs_anomaly_rate_buckets (bucket_key, tokens, updated_at)
	 VALUES ($1,$2,clock_timestamp()) ON CONFLICT (bucket_key) DO NOTHING`, key, rate)
	if err != nil {
		return time.Time{}, err
	}
	var tokens float64
	var updated time.Time
	var blocked *time.Time
	if err = tx.QueryRow(ctx, `SELECT tokens, updated_at, blocked_until FROM nxs_anomaly_rate_buckets WHERE bucket_key=$1 FOR UPDATE`, key).Scan(&tokens, &updated, &blocked); err != nil {
		return time.Time{}, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, err
	}
	var next time.Time
	if blocked != nil && blocked.After(now) {
		next = *blocked
	} else if rate > 0 {
		tokens = math.Min(float64(rate), tokens+math.Max(0, now.Sub(updated).Seconds())*float64(rate))
		if tokens >= 1 {
			tokens--
		} else {
			next = now.Add(time.Duration(math.Ceil((1 - tokens) / float64(rate) * float64(time.Second))))
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE nxs_anomaly_rate_buckets SET tokens=$2, updated_at=$3 WHERE bucket_key=$1`, key, tokens, now); err != nil {
		return time.Time{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return time.Time{}, err
	}
	return next, nil
}

// Concurrent responses can extend a cooldown, never shorten one. No token or
// endpoint is stored in the key: the caller supplies a hash of the bot identity.
func (s *pgStore) ExtendDeliveryCooldown(ctx context.Context, key string, delay time.Duration) error {
	if delay <= 0 || delay > time.Hour {
		return fmt.Errorf("delivery cooldown must be positive and at most one hour")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO nxs_anomaly_rate_buckets (bucket_key,tokens,updated_at,blocked_until)
	 VALUES ($1,0,clock_timestamp(),clock_timestamp()+$2::float8*interval '1 second')
	 ON CONFLICT (bucket_key) DO UPDATE SET
	 blocked_until=GREATEST(nxs_anomaly_rate_buckets.blocked_until,EXCLUDED.blocked_until),
	 tokens=0, updated_at=clock_timestamp()`, key, delay.Seconds())
	return err
}
