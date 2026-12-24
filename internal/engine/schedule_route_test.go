package engine

import (
	"errors"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
)

func timedScheduleStep() map[string]any {
	return map[string]any{"kind": StepNotifySchedule, "schedule_id": "x", "time_window": map[string]any{
		"start": "09:00", "end": "18:00", "days": []any{"mon", "tue", "wed", "thu", "fri"}, "timezone": "Asia/Novosibirsk", "outside_schedule_id": "s",
	}}
}

func TestTimedScheduleDelivery(t *testing.T) {
	for _, tc := range []struct{ at, want string }{
		{"2026-12-14T01:59:59Z", "u2"},
		{"2026-12-14T02:00:00Z", "u1"},
		{"2026-12-14T10:59:59Z", "u1"},
		{"2026-12-14T11:00:00Z", "u2"},
		{"2026-12-19T05:00:00Z", "u2"},
	} {
		t.Run(tc.at, func(t *testing.T) {
			s := newState([]any{timedScheduleStep()})
			s.Schedules["x"] = weeklyRotation("u1")
			s.Schedules["s"] = weeklyRotation("u2")
			s.Users["u2"] = map[string]any{"id": "u2", "notification_targets": []any{map[string]any{"type": "log", "target": ""}}}
			newEngine().advanceGroupLocked(s, model.WrapAlertGroup(newGroup(0, 0)), tc.at)
			if len(s.Notifications) != 1 {
				t.Fatalf("notifications: %v", s.Notifications)
			}
			for _, n := range s.Notifications {
				if notificationMap(n)["user_id"] != tc.want {
					t.Fatalf("wrong recipient: %v", n)
				}
			}
			for _, u := range []string{"u1", "u2"} {
				if chainConcernsUser(s, s.EscalationChains["chain1"], u, mustTime(t, tc.at)) != (u == tc.want) {
					t.Fatalf("mobile mismatch for %s", u)
				}
			}
		})
	}
}

func TestTimedScheduleGapContinuesWithoutPagingOtherBranch(t *testing.T) {
	s := newState([]any{timedScheduleStep(), map[string]any{"kind": StepWait, "delay_minutes": 5}})
	s.Schedules["x"] = map[string]any{"enabled": false}
	s.Schedules["s"] = weeklyRotation("u1")
	g := model.WrapAlertGroup(newGroup(0, 0))
	newEngine().advanceGroupLocked(s, g, "2026-12-14T02:00:00Z")
	if !logsContainType(g.Raw(), "schedule_gap") || len(s.Notifications) != 0 || g.CurrentStep() != 2 || g.NextRunAt() == "" {
		t.Fatal(g.Raw(), s.Notifications)
	}
}

func TestTimedScheduleAccessAndCoverage(t *testing.T) {
	e, ms := scheduleEngineWithUsers("u1", "u2")
	x, s := weeklyRotation("u1"), weeklyRotation("u2")
	x["id"], x["team_id"], x["timezone"] = "x", "teamX", "Asia/Novosibirsk"
	x["rotation"].(map[string]any)["restriction"] = map[string]any{"start": "09:00", "end": "18:00"}
	s["id"], s["team_id"] = "s", "teamS"
	ms.seed("schedules", x, s)
	admin := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin})
	editor := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleEditor})
	step := timedScheduleStep()
	payload := map[string]any{"name": "TeamX", "steps": []any{step}}
	var forbidden *forbiddenError
	if _, err := e.CreateEscalationChain(editor, payload); !errors.As(err, &forbidden) {
		t.Fatalf("cross-team create: %v", err)
	}
	chain, err := e.CreateEscalationChain(admin, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.UpdateEscalationChain(editor, chain["id"].(string), payload); !errors.As(err, &forbidden) {
		t.Fatalf("cross-team update: %v", err)
	}
	report, err := e.ScheduleCoverageReport(admin)
	if err != nil || report["degraded_attached"] != 0 {
		t.Fatalf("gaps outside selected hours: %v %v", report, err)
	}
	saved := asMaps(chain["steps"])[0]
	if !stepReferences(saved, "schedules", "s") || stepScheduleID(saved, mustTime(t, "2026-12-19T05:00:00Z")) != "s" {
		t.Fatal(saved)
	}
	s["team_id"] = "teamX"
	ms.seed("schedules", s)
	if _, err = e.sanitizeStep(editor, step, 0); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{"timezone": "bad/zone", "days": []any{"bad"}, "start": "18:00", "end": "26:30", "outside_schedule_id": "missing"} {
		invalid := timedScheduleStep()
		invalid["time_window"].(map[string]any)[key] = value
		if _, err = e.sanitizeStep(admin, invalid, 0); err == nil {
			t.Fatal("accepted invalid", key)
		}
	}
	ms.seed("teams", map[string]any{"id": "teamS"})
	if _, err = e.UpdateSchedule(editor, "s", map[string]any{"team_id": "teamS"}); !errors.As(err, &forbidden) {
		t.Fatalf("owner change: %v", err)
	}
	s["enabled"] = false
	ms.seed("schedules", s)
	if _, err = e.sanitizeStep(admin, step, 0); err == nil {
		t.Fatal("ignored night gap")
	}
	step["allow_uncovered"] = true
	if _, err = e.sanitizeStep(admin, step, 0); err != nil {
		t.Fatal(err)
	}
}

func TestTimedScheduleOvernight(t *testing.T) {
	step := timedScheduleStep()
	w := step["time_window"].(map[string]any)
	w["start"], w["end"], w["days"] = "22:00", "06:00", []any{"fri"}
	for at, want := range map[string]string{"2026-12-18T16:00:00Z": "x", "2026-12-18T22:59:00Z": "x", "2026-12-18T23:00:00Z": "s", "2026-12-19T16:00:00Z": "s"} {
		if stepScheduleID(step, mustTime(t, at)) != want {
			t.Fatal(at)
		}
	}
}

func TestTimedScheduleAfterWaitUsesCurrentOverride(t *testing.T) {
	e := newEngine()
	s := newState([]any{map[string]any{"kind": StepWait, "delay_minutes": 1}, timedScheduleStep()})
	s.Schedules["x"] = weeklyRotation("day")
	s.Schedules["s"] = weeklyRotation("night")
	s.Schedules["s"]["overrides"] = []any{map[string]any{
		"user_id": "u1", "start_at": "2026-12-14T11:00:00Z", "until": "2026-12-14T12:00:00Z",
	}}
	g := model.WrapAlertGroup(newGroup(0, 0))
	e.advanceGroupLocked(s, g, "2026-12-14T10:59:00Z")
	if len(s.Notifications) != 0 {
		t.Fatal("notified before wait elapsed")
	}
	e.advanceGroupLocked(s, g, g.NextRunAt())
	if len(s.Notifications) != 1 {
		t.Fatal("missing replacement after shift boundary", g.Raw())
	}
	for _, n := range s.Notifications {
		if notificationMap(n)["user_id"] != "u1" {
			t.Fatal(n)
		}
	}
}

func TestDutyRoleGuardsRouting(t *testing.T) {
	for _, tc := range []struct {
		duty, required string
		want           bool
	}{
		{"", "primary", true}, {"backup", "", true}, {"primary", "coordinator", false}, {"db", "db", true},
	} {
		step := timedScheduleStep()
		step["duty_role"] = tc.required
		s := newState([]any{step})
		s.Schedules["x"] = weeklyRotation("u1")
		s.Schedules["x"]["duty_role"] = tc.duty
		s.Schedules["s"] = weeklyRotation("u1")
		g := model.WrapAlertGroup(newGroup(0, 0))
		const at = "2026-12-14T02:00:00Z"
		newEngine().advanceGroupLocked(s, g, at)
		if (len(s.Notifications) == 1) != tc.want || logsContainType(g.Raw(), "schedule_gap") == tc.want || chainConcernsUser(s, s.EscalationChains["chain1"], "u1", mustTime(t, at)) != tc.want {
			t.Errorf("%+v notifications=%d", tc, len(s.Notifications))
		}
	}
}

func TestDutyRoleCoverage(t *testing.T) {
	e, ms := scheduleEngineWithUsers("u1")
	ctx := adminCtx()
	x := weeklyRotation("u1")
	x["id"] = "x"
	x["duty_role"] = "backup"
	ms.seed("schedules", x)
	if _, err := e.CreateSchedule(ctx, map[string]any{"name": "broken", "duty_role": "A B"}); err == nil {
		t.Fatal("invalid duty accepted")
	}
	step := map[string]any{"kind": StepNotifySchedule, "schedule_id": "x", "duty_role": "coordinator"}
	payload := map[string]any{"name": "test", "steps": []any{step}}
	if _, err := e.CreateEscalationChain(ctx, payload); err == nil {
		t.Fatal("silent role mismatch")
	}
	step["allow_uncovered"] = true
	if _, err := e.CreateEscalationChain(ctx, payload); err != nil {
		t.Fatal(err)
	}
	report, err := e.ScheduleCoverageReport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows := asMaps(report["items"])
	if len(rows) != 1 || rows[0]["role_mismatch"] != true || rows[0]["duty_role"] != "backup" {
		t.Fatal(report)
	}
	preview, err := e.PreviewSchedule(ctx, "x", "", "")
	if err != nil || preview["duty_role"] != "backup" {
		t.Fatal(preview, err)
	}
}
