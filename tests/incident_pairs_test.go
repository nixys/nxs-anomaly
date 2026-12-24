package tests

import (
	"reflect"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestIncidentPairs(t *testing.T) {
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	type M = map[string]any
	must := func(v M, err error) M {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	team := must(e.CreateTeam(ctx, M{"name": "Ops"}))["id"].(string)
	other := must(e.CreateTeam(ctx, M{"name": "Hidden"}))["id"].(string)
	src := must(e.CreateIntegration(ctx, M{"name": "API", "team_id": team}))
	hidden := must(e.CreateIntegration(ctx, M{"name": "Secret", "team_id": other}))
	ingest := func(i M, host, svc, dep, key, sev string) M {
		return must(e.IngestAlert(ctx, i["key"].(string), M{"title": host, "dedupe_key": host, "severity": sev, "labels": M{"alertname": "CPU", "service": svc, "depends_on": dep, "instance": host, "correlation_id": key}}))["group"].(M)
	}
	a := ingest(src, "a", "api", "db", "root", "critical")
	b := ingest(src, "b", "api", "", "root", "warning")
	independent := ingest(src, "c", "api", "", "", "critical")
	ingest(src, "d", "db", "", "", "critical")
	ingest(src, "e", "api", "", "other", "warning")
	ingest(hidden, "f", "api", "", "root", "critical")
	must(e.AcknowledgeGroup(ctx, b["id"].(string)))
	before := must(e.GetItem(ctx, "alert_groups", b["id"].(string)))
	c := must(e.Incidents(ctx, M{"action": "create", "team_id": team, "title": "P1", "group_id": a["id"], "episode_id": a["episode_id"]}, true))["incident"].(store.Incident)
	q := M{"team_id": team, "id": c.ID, "pairs": "true"}
	preview := must(e.Incidents(ctx, q, false))
	pairs := preview["pairs"].([]store.IncidentPair)
	kinds := map[string]bool{}
	for _, p := range pairs {
		kinds[p.Basis] = true
	}
	if len(pairs) != 4 || !kinds["correlation"] || !kinds["independent"] || !kinds["dependency"] || !kinds["conflict"] {
		t.Fatal(pairs)
	}
	p := M{"id": c.ID, "team_id": team, "revision": 1, "action": "pair_accept", "pair_version": preview["pair_version"], "group_id": independent["id"], "episode_id": independent["episode_id"]}
	if _, err := e.Incidents(ctx, p, true); err == nil {
		t.Fatal("counterexample accepted")
	}
	p["action"], p["comment"] = "pair_reject", "different machines"
	must(e.Incidents(ctx, p, true))
	p["action"], p["group_id"], p["episode_id"], p["revision"], p["comment"] = "pair_accept", b["id"], b["episode_id"], 2, ""
	denied := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, ID: "admin", Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{other}})
	if _, err := e.Incidents(denied, p, true); err == nil {
		t.Fatal("revoked access")
	}
	for range 2 {
		c = must(e.Incidents(ctx, p, true))["incident"].(store.Incident)
		if c.Revision != 3 || len(c.Episodes) != 2 || c.Events[2].Pair.Basis != "correlation" {
			t.Fatal(c)
		}
	}
	p["action"], p["revision"], p["comment"] = "pair_undo", 3, "operator correction"
	result := must(e.Incidents(ctx, p, true))
	c = result["incident"].(store.Incident)
	if len(c.Episodes) != 1 || result["child"].(*store.Incident).Episodes[0].Episode != b["episode_id"] || c.Events[3].Detail != "operator correction" {
		t.Fatal(result)
	}
	after := must(e.GetItem(ctx, "alert_groups", b["id"].(string)))
	if before["acknowledged_at"] == nil || !reflect.DeepEqual(before, after) {
		t.Fatal("operational group, ACK or timeline changed")
	}
	if len(must(e.Incidents(ctx, q, false))["pairs"].([]store.IncidentPair)) != 2 {
		t.Fatal("decisions resurfaced")
	}
}
