package engine

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestCoordinatorPriorityAndScope(t *testing.T) {
	state := store.NewState()
	for _, role := range []string{"coordinator", "database", "urgent"} {
		state.Users[role] = map[string]any{"id": role}
		schedule := weeklyRotation(role)
		schedule["duty_role"], schedule["team_id"] = role, "a"
		state.Schedules[role] = schedule
	}
	state.Teams["a"] = map[string]any{"member_ids": []any{"coordinator", "database", "urgent"}}
	svc := map[string]any{}
	integration := map[string]any{"team_id": "a", "technical_service": svc}
	route := map[string]any{}
	check := func(id, source string) {
		t.Helper()
		got := coordinatorSuggestion(state, integration, route, time.Now())
		if got["user_id"] != id || got["source"] != source {
			t.Fatal(got)
		}
	}
	check("coordinator", "team")
	svc["coordinator_role"] = "database"
	check("database", "service")
	route["coordinator_role"] = "urgent"
	check("urgent", "route")
	state.Teams["a"]["member_ids"] = []any{"database"}
	if got := coordinatorSuggestion(state, integration, route, time.Now()); got["warning"] != "gap" || got["user_id"] != nil {
		t.Fatal("former member selected", got)
	}
	state.Teams["a"]["member_ids"] = []any{"urgent"}
	state.Schedules["urgent"]["team_id"] = "foreign"
	got := coordinatorSuggestion(state, integration, route, time.Now())
	if got["warning"] != "gap" || got["user_id"] != nil {
		t.Fatal(got)
	}
}

func TestDebugRejectsForeignIntegration(t *testing.T) {
	ms := ingestStore()
	ms.data["integrations"]["int-1"]["team_id"] = "foreign"
	actor := authz.Actor{Kind: authz.KindUser, Role: authz.RoleEditor, TeamScoped: true, TeamIDs: []string{"a"}}
	got, err := crudEngine(ms).DebugRoute(authz.NewContext(t.Context(), actor), "key-1", map[string]any{"title": "Down"})
	if err == nil || got != nil {
		t.Fatal("out of scope preview")
	}
}

func TestCoordinatorAssignment(t *testing.T) {
	ms := ingestStore()
	ms.data["integrations"]["int-1"]["team_id"] = "a"
	ms.seed("teams", map[string]any{"id": "a", "member_ids": []any{"usr-1"}})
	schedule := weeklyRotation("usr-1")
	schedule["id"], schedule["duty_role"], schedule["team_id"] = "s", "coordinator", "a"
	ms.seed("schedules", schedule)
	e := crudEngine(ms)
	group := ingestOne(t, e, "Down")
	id, ep := group["id"].(string), group["episode_id"].(string)
	for _, user := range []string{"", "usr-1"} {
		got, err := e.AssignCoordinator(adminCtx(), id, ep, user)
		if err != nil {
			t.Fatal(err)
		}
		d := got["coordinator"].(map[string]any)
		if d["user_id"] != "usr-1" || (d["source"] == "manual") != (user != "") {
			t.Fatal(d)
		}
	}
	if _, err := e.AssignCoordinator(adminCtx(), id, ep, "foreign"); err == nil {
		t.Fatal("foreign member")
	}
	if _, err := e.AssignCoordinator(adminCtx(), id, "old", "usr-1"); err == nil {
		t.Fatal("stale assignment")
	}
	actor := authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{"b"}}
	if _, err := e.AssignCoordinator(authz.NewContext(t.Context(), actor), id, ep, "usr-1"); err == nil {
		t.Fatal("foreign group")
	}
}
