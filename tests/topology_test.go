package tests

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestTopologyHistory(t *testing.T) {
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
	team := must(e.CreateTeam(ctx, map[string]any{"name": "Ops"}))["id"].(string)
	if !e.AnalyticsSupported() {
		return
	}
	src := must(e.CreateIntegration(ctx, map[string]any{"name": "Checkout", "team_id": team}))
	service := func(name string) map[string]any {
		return map[string]any{"team_id": team, "name": name, "rate": 10000, "off_rate": 0, "start": 0, "end": 0, "timezone": "UTC", "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "rules": []any{map[string]any{"integration_id": src["id"], "labels": map[string]string{"service": name}, "percent": 100}}}
	}
	db, api := service("db"), service("api")
	db["id"] = must(e.SaveBusinessImpact(ctx, db, false))["id"]
	api["depends_on"] = []string{db["id"].(string)}
	api["id"] = must(e.SaveBusinessImpact(ctx, api, false))["id"]
	db["depends_on"] = []string{api["id"].(string)}
	if _, err := e.SaveBusinessImpact(ctx, db, false); err == nil {
		t.Fatal("cycle")
	}
	at := time.Now().UTC()
	delete(api, "depends_on")
	must(e.SaveBusinessImpact(ctx, api, false))
	ids := []string{api["id"].(string), db["id"].(string)}
	versions, err := st.(store.TopologyStore).Topology(ctx, ids, at, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if paths := impact.PotentialPaths(versions, ids[1], team, "", at); len(paths) != 1 || paths[0][1] != "api" {
		t.Fatal(paths, versions)
	}
	if paths := impact.PotentialPaths(versions, ids[1], team, "", at.Add(time.Hour)); len(paths) != 0 {
		t.Fatal(paths)
	}
	report := must(e.BusinessImpact(ctx, "", "", team, ""))
	if report["total"] != int64(0) {
		t.Fatal("links fabricated losses")
	}
}
