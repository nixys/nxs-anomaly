package tests

import (
	"encoding/json"
	"fmt"
	"github.com/nixys/nxs-anomaly/internal/authz"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/engine"
)

func TestDashboardEpisode(t *testing.T) {
	t.Setenv("NXS_ANOMALY_NOTIFY_ON_RESOLVE", "true")
	ctx := t.Context()
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	must := func(v opFields, err error) opFields {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	sent := make(chan string, 10)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body opFields
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(400)
			return
		}
		text, _ := body["text"].(string)
		sent <- text
		w.WriteHeader(200)
	}))
	defer hook.Close()
	user := must(e.CreateUser(ctx, opFields{"name": "Dashboard", "username": "dashboard", "notification_targets": []any{opFields{"type": "slack", "target": hook.URL}}}))
	chain := must(e.CreateEscalationChain(ctx, opFields{"name": "dash", "steps": []any{opFields{"kind": "NOTIFY_USER", "user_ids": []any{user["id"]}}}}))
	raw, err := os.ReadFile("../frontend/e2e/fixtures/grafana.json")
	if err != nil {
		t.Fatal(err)
	}
	var config opFields
	if err = json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	config["name"] = "pods"
	config["group_by"] = []any{"alertname"}
	config["routes"] = []any{opFields{"name": "all", "match_type": "all", "is_default": true, "escalation_chain_id": chain["id"]}}
	row := must(e.CreateIntegration(ctx, config))
	key, id := row["key"].(string), row["id"].(string)
	e = engine.New(st)
	event := opFields{"title": "Down", "starts_at": "2026-12-26T10:15:00Z", "labels": opFields{"alertname": "KubePodCrashLooping", "namespace": "payments", "instance": "node-1", "pod": "api-1"}}
	preview := must(e.DebugRoute(ctx, key, event))
	panel, _ := preview["panel_url"].(string)
	if !strings.Contains(panel, "viewPanel=12") {
		t.Fatal("missing preview", preview)
	}
	fire := func() opFields { t.Helper(); return must(e.IngestAlert(ctx, key, event))["group"].(opFields) }
	group := fire()
	if group["panel_url"] != panel {
		t.Fatal("snapshot", group)
	}
	verify := func() {
		t.Helper()
		for range 3 {
			must(e.RunWorkerCycle(ctx))
			select {
			case text := <-sent:
				if !strings.Contains(text, panel) {
					t.Fatal(text)
				}
				return
			default:
			}
		}
		t.Fatal("expected webhook")
	}
	verify()
	must(e.UpdateIntegration(ctx, id, opFields{"grafana": nil}))
	e = engine.New(st)
	event["labels"].(opFields)["pod"] = "api-2"
	if fire()["panel_url"] != panel {
		t.Fatal("repeat rewrote snapshot")
	}
	event["status"] = "resolved"
	if fire()["panel_url"] != panel {
		t.Fatal("resolve rewrote snapshot")
	}
	verify()
	event["status"] = "firing"
	if fire()["panel_url"] != nil {
		t.Fatal("stale panel after reopen")
	}
}

func TestGrafanaCatalog(t *testing.T) {
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	must := func(v opFields, err error) opFields {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	team := must(e.CreateTeam(ctx, opFields{"name": "mine"}))["id"].(string)
	other := must(e.CreateTeam(ctx, opFields{"name": "other"}))["id"].(string)
	base := "https://grafana.example"
	target := opFields{"id": "svc", "name": "API", "base_url": base, "org_id": 1, "dashboard_uid": "old", "slug": "service", "panel_id": 5}
	save := opFields{"grafana_catalog": []any{target}}
	_, err := e.UpdateTeam(ctx, team, save)
	if !e.AnalyticsSupported() {
		if err == nil {
			t.Fatal("CE accepted catalog")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	outsider := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "outside", TeamScoped: true, TeamIDs: []string{other}})
	if _, err = e.UpdateTeam(outsider, team, save); err == nil {
		t.Fatal("foreign catalog write")
	}
	rule := opFields{"name": "Service", "match": opFields{"env": "prod"}, "catalog_id": "svc"}
	settings := opFields{"base_url": base, "org_id": 1, "dashboards": []any{rule}}
	input := opFields{"team_id": other, "name": "bad", "grafana": settings}
	if _, err = e.CreateIntegration(ctx, input); err == nil {
		t.Fatal("foreign id")
	}
	input["team_id"] = team
	settings["org_id"] = 2
	if _, err = e.CreateIntegration(ctx, input); err == nil {
		t.Fatal("wrong organization")
	}
	settings["org_id"] = 1
	rule["slug"] = "mixed"
	if _, err = e.CreateIntegration(ctx, input); err == nil {
		t.Fatal("mixed catalog and local")
	}
	delete(rule, "slug")
	i := must(e.CreateIntegration(ctx, input))
	id, key := i["id"].(string), i["key"].(string)
	if _, err = e.UpdateIntegration(ctx, id, opFields{"team_id": other}); err == nil {
		t.Fatal("move")
	}
	if _, err = e.UpdateTeam(ctx, team, opFields{"grafana_catalog": []any{}}); err == nil {
		t.Fatal("deleted used record")
	}
	event := opFields{"labels": opFields{"env": "prod"}, "title": "service"}
	before := must(e.IngestAlert(ctx, key, event))["group"].(opFields)
	if !strings.Contains(fmt.Sprint(before["panel_url"]), "/old/") {
		t.Fatal(before)
	}
	target["dashboard_uid"] = "new"
	must(e.UpdateTeam(ctx, team, save))
	if got := must(e.DebugRoute(ctx, key, event)); !strings.Contains(fmt.Sprint(got["dashboard_url"]), "/new/") {
		t.Fatal(got)
	}
	if got := must(e.IngestAlert(ctx, key, event))["group"].(opFields); got["panel_url"] != before["panel_url"] {
		t.Fatal("catalog changed episode")
	}
	must(e.UpdateIntegration(ctx, id, opFields{"grafana": nil}))
	must(e.UpdateTeam(ctx, team, opFields{"grafana_catalog": []any{}}))
}
