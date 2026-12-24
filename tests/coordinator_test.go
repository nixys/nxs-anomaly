package tests

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
)

func TestCoordinatorEpisodePersistence(t *testing.T) {
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	must := func(v map[string]any, err error) map[string]any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	u := must(e.CreateUser(ctx, map[string]any{"name": "Coordinator", "username": "coord"}))
	members := []any{u["id"]}
	team := must(e.CreateTeam(ctx, map[string]any{"name": "Ops", "member_ids": members}))
	must(e.CreateSchedule(ctx, map[string]any{"team_id": team["id"], "name": "Ops", "duty_role": "coordinator", "rotation": map[string]any{"start_at": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), "handoff_interval": 1, "handoff_unit": "days", "participant_ids": members}}))
	src := must(e.CreateIntegration(ctx, map[string]any{"team_id": team["id"], "name": "Checkout"}))
	g := must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down"}))["group"].(map[string]any)
	id, ep := g["id"].(string), g["episode_id"].(string)
	for _, user := range []string{"", u["id"].(string)} {
		must(e.AssignCoordinator(ctx, id, ep, user))
		saved := must(st.GetItem(ctx, "alert_groups", id))
		decision := saved["coordinator"].(map[string]any)
		if decision["user_id"] != u["id"] || (decision["source"] == "manual") != (user != "") {
			t.Fatal(decision)
		}
	}
	must(e.ResolveGroup(ctx, id))
	must(e.UnresolveGroup(ctx, id))
	next := must(st.GetItem(ctx, "alert_groups", id))
	if next["coordinator"] != nil || next["episode_id"] == ep {
		t.Fatal(next)
	}
}
