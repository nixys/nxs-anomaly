package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestShiftLoad(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := context.Background()
	id := fmt.Sprintf("shift%d", time.Now().UnixNano())
	from := time.Date(2026, 1, 1, 18, 0, 0, 0, time.UTC)
	for _, table := range []string{"integrations", "users", "alert_groups", "alerts", "notifications"} {
		t.Cleanup(func() {
			if _, err := s.pool.Exec(ctx, "DELETE FROM nxs_anomaly_"+table+" WHERE left(id,length($1))=$1", id); err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, "DELETE FROM nxs_episode_quality WHERE team_id=$1", id) })
	for _, sql := range []string{
		`INSERT INTO nxs_anomaly_integrations(id,data,team_id,name) VALUES($1,'{}',$1,'ops')`,
		`INSERT INTO nxs_anomaly_users(id,data) VALUES($1,'{"timezone":"Asia/Novosibirsk"}'),($1||'2','{}'),($1||'3','{}')`,
		`INSERT INTO nxs_anomaly_alert_groups(id,data,integration_id) VALUES($1,'{}',$1)`,
		`INSERT INTO nxs_anomaly_alerts(id,data,integration_id,alert_group_id,status,received_at) VALUES($1,'{"episode_id":"e","labels":{"alertname":"CPU"},"payload":{"nxs_event_id":"evt1"}}',$1,$1,'firing','2026-01-01 18:00Z'),
 ($1||'b','{"episode_id":"e","payload":{"nxs_event_id":"evt2","nxs_test":true}}',$1,$1,'firing','2026-01-01 18:01Z'),
 ($1||'c','{"episode_id":"e"}',$1,$1,'firing','2026-01-01 18:02Z')`,
		`INSERT INTO nxs_episode_quality VALUES($1,$1,'e',1,'{"category":"duplicate"}'),($1,$1,'e',2,'{"category":"action"}')`,
		`INSERT INTO nxs_anomaly_notifications(id,data,user_id,alert_group_id,channel,status,updated_at,retry_count)
 SELECT $1||k,'{"episode_id":"e"}',$1||u,$1,c,st,'2026-01-01 18:00Z'::timestamptz+delta::interval,1 FROM
 (VALUES ('a','','telegram','delivered','0h'),('b','','email','delivered','0h'),('c','2','call','delivered','0h'),
 ('d','2','email','pending','0h'),('e','3','log','delivered','0h'),('f','3','email','delivered','1h')) v(k,u,c,st,delta)`,
	} {
		if _, err := s.pool.Exec(ctx, sql, id); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ShiftLoad(ctx, id, from, from.Add(time.Hour))
	want := ShiftLoad{Integration: id, Service: "ops", Rule: "CPU", Events: 3, Identified: 1, TestEvents: 1, Delivered: 3, Interruptions: 2, Night: 1, Reviewed: 2}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("%+v %v", got, err)
	}
	// The delivery exactly at the boundary belongs to the next shift.
	// It retains the original episode's rule without recounting its signals.
	next, err := s.ShiftLoad(ctx, id, from.Add(time.Hour), from.Add(2*time.Hour))
	carry := ShiftLoad{Integration: id, Service: "ops", Rule: "CPU", Delivered: 1, Interruptions: 1, Reviewed: 1}
	if err != nil || len(next) != 1 || next[0] != carry {
		t.Fatalf("next shift: %+v %v", next, err)
	}
	if _, err = s.pool.Exec(ctx, `INSERT INTO nxs_episode_quality VALUES($1,$1,'e',3,'{"category":"false_positive"}')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.pool.Exec(ctx, `INSERT INTO nxs_anomaly_notifications(id,data,user_id,alert_group_id,channel,status,updated_at)
	VALUES($1,'{}',$1,$1,'email','delivered',$2)`, id, from); err != nil {
		t.Fatal(err)
	}
	want.Noise = 2
	got, err = s.ShiftLoad(ctx, id, from, from.Add(time.Hour))
	if err != nil || len(got) != 2 || got[0].Unknown != 1 || got[0].Delivered != 1 || got[0].Interruptions != 0 || got[1] != want {
		t.Fatalf("unknown episode or quality revision: %+v %v", got, err)
	}
	if got, err = s.ShiftLoad(ctx, id+"other", from, from.Add(time.Hour)); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
