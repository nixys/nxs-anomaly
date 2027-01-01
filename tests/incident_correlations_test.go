package tests

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestIncidentCorrelationDecisions(t *testing.T) {
	type M = map[string]any
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	must := func(v M, err error) M {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	team := must(e.CreateTeam(ctx, M{"name": "Ops"}))["id"].(string)
	create := func(name, env string, deps []string) store.Incident {
		i := must(e.CreateIntegration(ctx, M{"name": name, "team_id": team, "technical_service": M{"name": name, "criticality": "P2", "depends_on": deps}}))
		g := must(e.IngestAlert(ctx, i["key"].(string), M{"title": name, "labels": M{"environment": env, "project": "sensitive-project", "correlation_id": "private-key"}}))["group"].(M)
		return must(e.Incidents(ctx, M{"action": "create", "team_id": team, "title": name, "group_id": g["id"], "episode_id": g["episode_id"]}, true))["incident"].(store.Incident)
	}
	api := create("api", "prod", []string{"db"})
	db := create("db", "prod", nil)
	create("staging", "test", []string{"db"})
	q := M{"team_id": team, "map": "true"}
	read := func(status string) M {
		t.Helper()
		v := must(e.Incidents(ctx, q, false))
		raw, err := json.Marshal(v)
		if err != nil || strings.Contains(string(raw), "private-key") || strings.Contains(string(raw), "sensitive-project") {
			t.Fatal("labels leaked", err)
		}
		var report struct {
			Relations []M
			Clusters  [][]string
		}
		if err = json.Unmarshal(raw, &report); err != nil || len(report.Relations) != 1 {
			t.Fatal(string(raw), err)
		}
		r := report.Relations[0]
		if r["upstream"] != db.ID || r["status"] != status || (len(report.Clusters) == 0) != (status == "rejected") {
			t.Fatal(string(raw))
		}
		return M{"team_id": team, "action": "correlation_accept", "id": r["from"], "related_id": r["to"], "token": r["token"]}
	}
	body := read("suggested")
	viewer := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, ID: "v", Role: authz.RoleViewer})
	if _, err := e.Incidents(viewer, body, true); err == nil {
		t.Fatal("viewer edited map")
	}
	other := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, ID: "v", Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{"other"}})
	if _, err := e.Incidents(other, q, false); err == nil {
		t.Fatal("map visible across teams")
	}
	if _, err := e.Incidents(other, body, true); err == nil {
		t.Fatal("cross-team decision")
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := e.Incidents(ctx, body, true); results <- err })
	}
	wg.Wait()
	firstErr, secondErr := <-results, <-results
	if (firstErr == nil) == (secondErr == nil) {
		t.Fatal("expected exactly one concurrent write")
	}
	unlink := read("accepted")
	unlink["action"] = "correlation_unlink"
	if _, err := e.Incidents(ctx, unlink, true); err == nil {
		t.Fatal("missing reason")
	}
	unlink["comment"] = "operator correction"
	must(e.Incidents(ctx, unlink, true))
	if _, err := e.Incidents(ctx, body, true); err == nil {
		t.Fatal("old proposal accepted after unlink")
	}
	reject := read("suggested")
	reject["action"] = "correlation_reject"
	reject["comment"] = "unrelated"
	must(e.Incidents(ctx, reject, true))
	read("rejected")
	for _, c := range []store.Incident{api, db} {
		current := must(e.Incidents(ctx, M{"team_id": team, "id": c.ID}, false))["items"].([]store.Incident)[0]
		if current.Revision != c.Revision || current.Status != c.Status || len(current.Episodes) != 1 {
			t.Fatal("case was modified", current)
		}
	}
}
