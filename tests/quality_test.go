package tests

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestEpisodeQuality(t *testing.T) {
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
	actor := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{team["id"].(string)}, ID: u["id"].(string)})
	p := map[string]any{"episode_id": ep, "category": "false_positive", "author": "forged", "flapping": true}
	history := func() []store.EpisodeQuality {
		return must(e.Quality(actor, id, p, false))["items"].([]store.EpisodeQuality)
	}
	if len(history()) != 0 {
		t.Fatal("automatic classification")
	}
	must(e.Quality(actor, id, p, true))
	if _, err := e.Quality(actor, id, p, true); err == nil {
		t.Fatal("stale revision")
	}
	p["revision"] = 1
	p["category"] = "action"
	must(e.Quality(actor, id, p, true))
	rows := history()
	if len(rows) != 2 || rows[0].Author != u["id"] || rows[1].Category != "false_positive" || !rows[1].Flapping {
		t.Fatal(rows)
	}
	if _, err := e.EpisodeWork(actor, map[string]any{"team_id": team["id"], "currency": "RUB", "from": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), "to": time.Now().UTC().Format(time.RFC3339)}, false); err == nil {
		t.Fatal("financial access")
	}

	report := must(e.EpisodeWork(ctx, map[string]any{"team_id": team["id"], "currency": "RUB", "from": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), "to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}, false))
	if report["quality"].(map[string]store.QualityFact)[ep].Category != "action" {
		t.Fatal(report)
	}
	// A retry and subsequent recovery in the next window are not new episodes.
	boundary := time.Now().UTC().Truncate(time.Second).Add(time.Second)
	time.Sleep(time.Until(boundary))
	for _, status := range []string{"firing", "resolved"} {
		must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down", "status": status}))
		facts, err := st.(store.WorkStore).WorkEpisodes(ctx, team["id"].(string), boundary, boundary.Add(time.Hour), nil)
		if err != nil || len(facts) != 0 {
			t.Errorf("%s re-counted episode: %v %v", status, facts, err)
		}
	}
}
