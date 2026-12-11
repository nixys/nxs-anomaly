package store

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeliveryPermitSharedBurst(t *testing.T) {
	a, b := newRateLimitTestStore(t), newRateLimitTestStore(t)
	key := fmt.Sprintf("delivery:test:%d", time.Now().UnixNano())
	var admitted atomic.Int32
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := a
			if i%2 == 0 {
				s = b
			}
			next, err := s.AcquireDeliveryPermit(context.Background(), key, 1)
			if err != nil {
				t.Error(err)
				return
			}
			if next.IsZero() {
				admitted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	// Account for genuine refill during a slow CI run, but never multiply
	// the initial burst by the number of callers or connection pools.
	maxAllowed := 1 + int(math.Ceil(time.Since(start).Seconds()))
	if got := int(admitted.Load()); got < 1 || got > maxAllowed {
		t.Fatalf("admitted %d, want 1..%d", got, maxAllowed)
	}
	ageRateBucket(t, a, key)
	if next, err := b.AcquireDeliveryPermit(context.Background(), key, 1); err != nil || !next.IsZero() {
		t.Fatalf("refill: %v %v", next, err)
	}
}

func TestDeliveryCooldownSharedMonotonicAndIsolated(t *testing.T) {
	a, b := newRateLimitTestStore(t), newRateLimitTestStore(t)
	ctx := context.Background()
	key := fmt.Sprintf("delivery:cooldown:%d", time.Now().UnixNano())
	if err := a.ExtendDeliveryCooldown(ctx, key, time.Minute); err != nil {
		t.Fatal(err)
	}
	until, err := b.AcquireDeliveryPermit(ctx, key, 0)
	if err != nil || until.IsZero() {
		t.Fatalf("unpaced worker bypassed cooldown: %v %v", until, err)
	}
	if err := b.ExtendDeliveryCooldown(ctx, key, time.Second); err != nil {
		t.Fatal(err)
	}
	after, err := a.AcquireDeliveryPermit(ctx, key, 10)
	if err != nil || after.Before(until) {
		t.Fatalf("cooldown shortened: %v %v", after, err)
	}
	if next, err := b.AcquireDeliveryPermit(ctx, key+":other", 1); err != nil || !next.IsZero() {
		t.Fatalf("other bot blocked: %v %v", next, err)
	}
	if _, err := a.pool.Exec(ctx, `UPDATE nxs_anomaly_rate_buckets SET updated_at=clock_timestamp()-interval '2 hours' WHERE bucket_key=$1`, key); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PruneRateBuckets(ctx, time.Now().Add(-time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if next, err := b.AcquireDeliveryPermit(ctx, key, 0); err != nil || next.IsZero() {
		t.Fatalf("pruned active cooldown: %v %v", next, err)
	}
	if _, err := a.pool.Exec(ctx, `UPDATE nxs_anomaly_rate_buckets SET blocked_until=clock_timestamp()-interval '1 second' WHERE bucket_key=$1`, key); err != nil {
		t.Fatal(err)
	}
	if next, err := b.AcquireDeliveryPermit(ctx, key, 0); err != nil || !next.IsZero() {
		t.Fatalf("expired cooldown: %v %v", next, err)
	}
}

func TestDeliveryClaimHonorsNotBefore(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := context.Background()
	id := fmt.Sprintf("ntf_gate_%d", time.Now().UnixNano())
	// No real user/integration is needed: nullable references are deliberately
	// omitted, so this test never touches another test's incident data.
	_, err := s.pool.Exec(ctx, `INSERT INTO nxs_anomaly_notifications(id,status,next_retry_at,data)
	VALUES ($1,'delivery_scheduled',clock_timestamp()+interval '1 hour',jsonb_build_object('id',$1::text,'status','delivery_scheduled'))`, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM nxs_anomaly_notifications WHERE id=$1`, id) })
	rows, err := s.ClaimDeliverableNotifications(ctx, "gate-test", time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row["id"] == id {
			t.Fatal("claimed deferred delivery")
		}
	}
	if _, err = s.pool.Exec(ctx, `UPDATE nxs_anomaly_notifications SET next_retry_at=clock_timestamp()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	rows, err = s.ClaimDeliverableNotifications(ctx, "gate-test", time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row["id"] == id {
			return
		}
	}
	t.Fatal("did not claim due delivery")
}
