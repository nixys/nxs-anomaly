package engine

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
)

func TestRouteDecisionAfterWait(t *testing.T) {
	e := newEngine()
	s := newState([]any{map[string]any{"kind": StepWait, "delay_minutes": 1}, timedScheduleStep()})
	s.Schedules["x"] = weeklyRotation("day")
	s.Schedules["s"] = weeklyRotation("night")
	s.Schedules["s"]["overrides"] = []any{map[string]any{"user_id": "u1", "start_at": "2026-12-14T11:00:00Z", "until": "2026-12-14T12:00:00Z"}}
	at := "2026-12-14T10:59:00Z"
	g := model.WrapAlertGroup(newGroup(0, 0))
	trace, err := e.traceChain(s, g, mustTime(t, at), false, 100)
	if err != nil || len(trace) != 3 || trace[1].Code != "override" || trace[2].User != "u1" || trace[2].Schedule != "s" {
		t.Fatal(trace, err)
	}
	if len(s.Notifications)+len(s.NotificationPolicyRuns)+len(s.KafkaOutbox)+len(s.ImpactChanges) != 0 || g.CurrentStep() != 0 {
		t.Fatal("simulation mutated state")
	}
	preview := e.notificationDebugPreview(s, newGroup(0, 0), mustTime(t, at))
	if len(preview) != 1 || preview[0]["user_id"] != "u1" {
		t.Fatal(preview)
	}
	e.advanceGroupLocked(s, g, at)
	if g.NextRunAt() != trace[2].At {
		t.Fatal(g.NextRunAt(), trace)
	}
	e.advanceGroupLocked(s, g, g.NextRunAt())
	if len(s.Notifications) != 1 {
		t.Fatal("missing delivery")
	}
	for _, n := range s.Notifications {
		if notificationMap(n)["user_id"] != trace[2].User {
			t.Fatal("recipient mismatch")
		}
	}
}

func TestRouteSimulationReadOnly(t *testing.T) {
	m := newMemStore()
	e := crudEngine(m)
	m.seed("integrations", map[string]any{"id": "int1", "key": "SECRET", "routes": []any{map[string]any{"id": "r", "is_default": true, "escalation_chain_id": "a"}}})
	m.seed("users", map[string]any{"id": "u", "notification_policies": map[string]any{"default": []any{
		map[string]any{"channel": "email", "wait_minutes": 1},
		map[string]any{"channel": "webhook", "target": "https://example.invalid/SECRET", "wait_minutes": 2},
		map[string]any{"channel": "log"},
	}}})
	m.seed("escalation_chains", map[string]any{"id": "a", "steps": []any{
		map[string]any{"kind": StepNotifyUser, "user_ids": []any{"u", "gone"}},
		map[string]any{"kind": StepTriggerWebhook, "webhook_url": "https://example.invalid/SECRET"},
		map[string]any{"kind": StepCreateIssue},
	}}, map[string]any{"id": "b", "steps": []any{map[string]any{"kind": StepResolve}}},
		map[string]any{"id": "foreign", "team_id": "ops"})
	input := map[string]any{"at": "2026-12-14T10:59:00Z", "event": map[string]any{}, "fail_first": true}
	before, _ := json.Marshal(m.data)
	a, err := e.SimulateRoute(adminCtx(), "int1", input)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.SimulateRoute(adminCtx(), "int1", input)
	after, _ := json.Marshal(m.data)
	if err != nil || !reflect.DeepEqual(a, b) || string(before) != string(after) {
		t.Fatal("unstable result or writes", err)
	}
	raw, _ := json.Marshal(a)
	if strings.Contains(string(raw), "SECRET") || !a.Samples[0].Changed || len(a.Versions) != 5 {
		t.Fatal(string(raw))
	}
	events := a.Samples[0].Candidate
	if events[1].Code != "policy_step_no_target" || events[2].Code != "simulated_failure" || events[3].At != "2026-12-14T11:02:00+00:00" || events[4].Code != "unknown_user" {
		t.Fatal(events)
	}
	input["candidate_chain_id"] = "b"
	input["until"] = "2026-12-14T11:01:00Z"
	b, err = e.SimulateRoute(adminCtx(), "int1", input)
	if err != nil || len(b.Samples) != 2 || b.Samples[1].Candidate[0].Code != StepResolve {
		t.Fatal(b, err)
	}
	input["candidate_chain_id"] = "foreign"
	if _, err = e.SimulateRoute(adminCtx(), "int1", input); err == nil {
		t.Fatal("accepted foreign chain")
	}
	delete(input, "candidate_chain_id")
	for _, actor := range []authz.Actor{{Role: authz.RoleAdmin, TeamScoped: true}, {Role: authz.RoleResponder}, {Role: authz.RoleViewer}, {Role: authz.RoleManager}} {
		if _, err = e.SimulateRoute(authz.NewContext(t.Context(), actor), "int1", input); err == nil {
			t.Fatal("unexpected access")
		}
	}
	m.seed("teams", map[string]any{"id": "t", "member_ids": []any{"u"}})
	c, err := e.SimulateRoute(adminCtx(), "int1", input)
	if err != nil || c.Versions["teams"] == a.Versions["teams"] {
		t.Fatal("version did not change")
	}
	input["until"] = "2026-12-15T10:59:00Z"
	if _, err = e.SimulateRoute(adminCtx(), "int1", input); err == nil {
		t.Fatal("silent truncation")
	}
	input["until"] = "2026-12-15T11:00:00Z"
	if _, err = e.SimulateRoute(adminCtx(), "int1", input); err == nil {
		t.Fatal("oversized window")
	}
}

func TestRouteSimulationSuppression(t *testing.T) {
	step := timedScheduleStep()
	step["duty_role"] = "backup"
	s := newState([]any{step})
	s.Schedules["x"] = weeklyRotation("u1")
	at := mustTime(t, "2026-12-14T02:00:00Z")
	check := func(status, code string) {
		t.Helper()
		g := newGroup(0, 0)
		g["status"] = status
		got, err := newEngine().traceChain(s, model.WrapAlertGroup(g), at, false, 100)
		if err != nil || got[0].Code != code {
			t.Fatal(got, err)
		}
	}
	check(model.StatusOpen, "role_mismatch")
	step["duty_role"] = ""
	check(model.StatusOpen, sourceRotation)
	check(model.StatusAcknowledged, "acknowledged")
	check(model.StatusSilenced, "silenced")
	s.MaintenanceWindows["w"] = map[string]any{"integration_ids": []any{"int1"}, "starts_at": "2026-12-14T02:00:00Z", "ends_at": "2026-12-14T03:00:00Z"}
	check(model.StatusOpen, "maintenance")
}

func TestRouteSimulationNightAndDST(t *testing.T) {
	step := timedScheduleStep()
	step["time_window"] = map[string]any{"start": "22:00", "end": "02:45", "timezone": "Europe/Berlin", "outside_schedule_id": "s"}
	s := newState([]any{step})
	s.Schedules["x"] = weeklyRotation("u1")
	s.Schedules["s"] = weeklyRotation("u2")
	for _, tc := range []struct{ at, id string }{
		{"2026-03-28T20:59:59Z", "s"}, {"2026-03-28T21:00:00Z", "x"},
		{"2026-03-29T00:59:59Z", "x"}, {"2026-03-29T01:00:00Z", "s"},
		{"2026-10-25T00:44:59Z", "x"}, {"2026-10-25T00:45:00Z", "s"},
		{"2026-10-25T01:00:00Z", "x"}, {"2026-10-25T01:45:00Z", "s"},
	} {
		e := newEngine()
		g := model.WrapAlertGroup(newGroup(0, 0))
		got, err := e.traceChain(s, g, mustTime(t, tc.at), false, 100)
		if err != nil || got[0].Schedule != tc.id {
			t.Fatal(tc, got, err)
		}
	}
}

func TestRouteSimulationDrill(t *testing.T) {
	m := ingestStore()
	e := crudEngine(m)
	m.seed("users", map[string]any{"id": "u2"}, map[string]any{"id": "reserve"})
	m.data["escalation_chains"]["chain-1"]["steps"] = []any{
		map[string]any{"kind": StepNotifyUser, "user_ids": []any{"usr-1", "u2"}},
		map[string]any{"kind": StepWait, "delay_minutes": 5},
		map[string]any{"kind": StepNotifyUser, "user_ids": []any{"reserve"}},
	}
	before, _ := json.Marshal(m.data)
	args := map[string]any{"coordinator": "usr-1", "executor": "u2", "coordinator_ack_at": "2026-12-22T00:01:00Z", "stop_at": "2026-12-22T00:03:00Z"}
	input := map[string]any{"event": map[string]any{}, "training": args, "at": "2026-12-22T00:00:00Z"}
	deny := func() {
		t.Helper()
		if _, err := e.SimulateRoute(adminCtx(), "int-1", input); err == nil {
			t.Fatal("unsafe training plan")
		}
	}
	t.Setenv("ROUTE_DRILL_USER_IDS", "usr-1,u2,reserve")
	deny()
	args["confirm"] = true
	t.Setenv("ROUTE_DRILL_USER_IDS", "")
	deny()
	t.Setenv("ROUTE_DRILL_USER_IDS", "usr-1,u2")
	deny()
	t.Setenv("ROUTE_DRILL_USER_IDS", "usr-1,u2,reserve")
	check := func(code string, reserve bool) {
		t.Helper()
		sim, err := e.SimulateRoute(adminCtx(), "int-1", input)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(sim.Samples[0].Current)
		if !strings.Contains(string(b), "training_first_ack") || !strings.Contains(string(b), code) || strings.Contains(string(b), "reserve") != reserve {
			t.Fatal(string(b))
		}
	}
	check("training_stopped", false)
	delete(args, "stop_at")
	check("training_ack", true)
	args["executor_ack_at"] = "2026-12-22T00:02:00Z"
	check("training_all_ready", false)
	after, _ := json.Marshal(m.data)
	if string(before) != string(after) {
		t.Fatal("drill wrote live data")
	}
}

func TestRouteDecisionWorkerRestart(t *testing.T) {
	for _, ack := range []bool{false, true} {
		m := ingestStore()
		m.seed("users", map[string]any{"id": "backup"})
		m.data["escalation_chains"]["chain-1"]["steps"] = []any{
			map[string]any{"kind": StepNotifyUser, "user_ids": []any{"usr-1"}},
			map[string]any{"kind": StepWait, "delay_minutes": 1},
			map[string]any{"kind": StepNotifyUser, "user_ids": []any{"backup"}},
		}
		e := crudEngine(m)
		group := ingestOne(t, e, "P1")
		id := group["id"].(string)
		m.data["alert_groups"][id]["next_run_at"] = "2020-01-01T00:00:00Z"
		want := 2
		if ack {
			if _, err := e.AcknowledgeGroup(adminCtx(), id); err != nil {
				t.Fatal(err)
			}
			want = 1
		}
		for range 2 {
			worker := deliveryEngine(m)
			worker.store = &refFailStore{memStore: m, dueGroups: []map[string]any{m.data["alert_groups"][id]}}
			if _, err := worker.ProcessDueEscalations(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if len(m.data["notifications"]) != want {
			t.Fatal(ack, m.data["notifications"])
		}
	}
}

func TestRouteSimulationMissingContact(t *testing.T) {
	m := ingestStore()
	e := crudEngine(m)
	input := map[string]any{"event": map[string]any{"notification_channels": []any{"email"}}, "at": "2026-12-22T00:00:00Z"}
	sim, err := e.SimulateRoute(adminCtx(), "int-1", input)
	if err != nil {
		t.Fatal(err)
	}
	events := sim.Samples[0].Current
	if len(events) != 3 || events[1].Code != "channel_no_target" || events[2].Channel != "log" {
		t.Fatal(events)
	}
	preview, err := e.DebugRoute(adminCtx(), "key-1", map[string]any{})
	raw, _ := json.Marshal(preview)
	if err != nil || strings.Contains(string(raw), "key-1") {
		t.Fatal("debug key leak", err)
	}
}
