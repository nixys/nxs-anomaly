package store

import (
	"fmt"
	"testing"
	"time"
)

func TestReadinessChannelAndReplicationStats(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := t.Context()
	channel := fmt.Sprintf("ops-%d", time.Now().UnixNano())
	if _, err := s.pool.Exec(ctx, `
INSERT INTO nxs_anomaly_notification_delivery_attempts(id,channel,created_at,status,attempt,data)
VALUES ($1::text||'1',$1,now(),'delivered',2,'{"duration_ms":100}'),
 ($1||'2',$1,now(),'failed',1,'{"duration_ms":100,"provider_code":403}'),
 ($1||'3',$1,now(),'failed',1,'{"provider_code":429}'),
 ($1||'4',$1,now(),'skipped',1,'{"duration_ms":9999}'),
 ($1||'5',$1,now()-interval '25 hours','failed',1,'{"duration_ms":9999}')`, channel); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = s.pool.Exec(ctx, "DELETE FROM nxs_anomaly_notification_delivery_attempts WHERE channel=$1", channel)
	}()
	if _, err := s.ReplicationSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ChannelAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.Channel != channel {
			continue
		}
		if a.Delivered != 1 || a.Failed != 2 || a.Skipped != 1 || a.Retries != 1 || a.Denied != 1 || a.RateLimited != 1 || a.P95MS == nil || *a.P95MS != 100 {
			t.Fatalf("unexpected attempt stats: %+v", a)
		}
		return
	}
	t.Fatal("attempts missing")
}
