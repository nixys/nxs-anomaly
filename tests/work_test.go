package tests

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

func TestEpisodeWorkLedger(t *testing.T) {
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
	src := must(e.CreateIntegration(ctx, map[string]any{"team_id": team["id"], "name": "Checkout"}))
	g := must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down"}))["group"].(map[string]any)
	id, ep := g["id"].(string), g["episode_id"].(string)
	start := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	end := start.Add(time.Hour)
	p := map[string]any{"team_id": team["id"], "currency": "RUB", "id": "manual", "revision": 0, "user_id": u["id"], "start": start, "end": end, "hourly": 300000, "source": "shift", "group_id": id, "episode_id": ep}
	q := map[string]any{"team_id": team["id"], "currency": "RUB", "from": start.Format(time.RFC3339), "to": end.Format(time.RFC3339)}
	unpriced := must(e.EpisodeWork(ctx, map[string]any{"team_id": team["id"], "currency": "RUB", "from": start.Format(time.RFC3339), "to": end.Add(2 * time.Hour).Format(time.RFC3339)}, false))
	if unpriced["episodes"].(map[string]string)[ep] != id || len(unpriced["rows"].(map[string]impact.WorkCost)) != 0 {
		t.Fatal(unpriced)
	}
	must(e.EpisodeWork(ctx, p, true))
	if _, err := e.EpisodeWork(ctx, p, true); err == nil {
		t.Fatal("duplicate")
	}
	p["id"] = "manual2"
	p["hourly"] = 200000
	if _, err := e.EpisodeWork(ctx, p, true); err == nil {
		t.Fatal("concurrent rate")
	}
	p["id"] = "manual"
	p["revision"] = 1
	must(e.EpisodeWork(ctx, p, true))
	if _, err := e.EpisodeWork(ctx, p, true); err == nil {
		t.Fatal("stale revision")
	}
	fee := map[string]any{"team_id": team["id"], "currency": "RUB", "id": "sms-1", "start": start, "channel": 50, "source": "sms", "group_id": id, "episode_id": ep}
	must(e.EpisodeWork(ctx, fee, true))
	report := must(e.EpisodeWork(ctx, q, false))
	if report["total"] != int64(200050) {
		t.Fatal(report)
	}
	foreign := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleManager, ID: "other", TeamScoped: true, TeamIDs: []string{"other"}})
	if _, err := e.EpisodeWork(foreign, q, false); err == nil {
		t.Fatal("foreign report")
	}
	fee["id"] = "sms-2"
	if _, err := e.EpisodeWork(foreign, fee, true); err == nil {
		t.Fatal("foreign edit")
	}
}
