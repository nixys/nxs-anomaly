package store

import (
	"fmt"
	"testing"
	"time"
)

func TestMobileStreamExpiryAndDeletion(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := t.Context()
	id := fmt.Sprintf("qa-stream-%d", time.Now().UnixNano())
	exec := func(sql string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, id); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO nxs_anomaly_users(id,data) VALUES ($1,'{}')")
	const remove = "DELETE FROM nxs_anomaly_users WHERE id=$1"
	defer exec(remove)
	check := func(want bool) {
		t.Helper()
		seen, err := s.MobileStreams(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := seen[id]; ok != want {
			t.Fatalf("recent stream=%v, want %v", ok, want)
		}
	}
	check(false)
	for range 2 {
		if err := s.TouchMobileStream(ctx, id); err != nil {
			t.Fatal(err)
		}
		check(true)
		exec("UPDATE nxs_mobile_presence SET seen=now()-interval '91 seconds' WHERE user_id=$1")
		check(false)
	}
	if err := s.TouchMobileStream(ctx, id); err != nil {
		t.Fatal(err)
	}
	exec(remove)
	check(false)
	if err := s.TouchMobileStream(ctx, id); err == nil {
		t.Fatal("deleted user recreated presence")
	}
}
