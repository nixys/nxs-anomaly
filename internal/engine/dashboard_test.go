package engine

import (
	"encoding/json"
	"fmt"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func grafanaFixture(t testing.TB) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../frontend/e2e/fixtures/grafana.json")
	if err != nil {
		t.Fatal(err)
	}
	var input map[string]any
	if err = json.Unmarshal(b, &input); err != nil {
		t.Fatal(err)
	}
	return input
}
func TestGrafanaSettings(t *testing.T) {
	e := crudEngine(newMemStore())
	p := grafanaFixture(t)
	p["name"] = "test"
	row, err := e.CreateIntegration(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	id := row["id"].(string)
	row, err = e.UpdateIntegration(t.Context(), id, map[string]any{"name": "new"})
	if err != nil || row["grafana"] == nil {
		t.Fatal("lost config", err)
	}
	for _, bad := range []any{true, map[string]any{"base_url": "https://me:password@grafana.org"}, map[string]any{"base_url": "https://a.org", "dashboards": []any{map[string]any{}}}} {
		if _, err = e.UpdateIntegration(t.Context(), id, map[string]any{"grafana": bad}); err == nil {
			t.Fatal("accepted invalid config")
		}
	}
	row, err = e.UpdateIntegration(t.Context(), id, map[string]any{"grafana": nil})
	if err != nil || row["grafana"] != nil {
		t.Fatal("clear", err)
	}
}

func TestDashboardSelection(t *testing.T) {
	integration := grafanaFixture(t)
	integration["technical_service"] = map[string]any{"dashboard_url": "https://static.net/d/x", "runbook_url": "https://book"}
	labels := map[string]string{"alertname": "KubePodCrashLooping", "namespace": "payments", "instance": "node-1", "pod": "api-1"}
	payload := map[string]any{"starts_at": "2026-12-26T10:15:00Z"}
	now := time.Unix(10000, 0)
	choose := func() map[string]any { return dashboardLinks(integration, payload, labels, now) }
	result := choose()
	u, err := url.Parse(fmt.Sprint(result["dashboard_url"]))
	if err != nil || u.Path != "/grafana/d/k8s-pods/kubernetes" || u.Query().Get("orgId") != "1" || u.Query().Get("var-namespace") != "payments" || u.Query().Get("var-node") != "node-1" || u.Query().Get("var-pod") != "api-1" || u.Query().Has("viewPanel") || !strings.Contains(fmt.Sprint(result["panel_url"]), "viewPanel=12") {
		t.Fatal(result)
	}
	for k, hm := range map[string]string{"from": "09:45", "to": "10:25"} {
		target, _ := time.Parse(time.RFC3339, "2026-12-26T"+hm+":00Z")
		if u.Query().Get(k) != fmt.Sprint(target.UnixMilli()) {
			t.Fatal(u)
		}
	}
	labels["pod"] = "a & b 東京&orgId=2"
	payload["starts_at"] = "invalid"
	u, _ = url.Parse(fmt.Sprint(choose()["dashboard_url"]))
	if u.Query().Get("var-pod") != labels["pod"] || len(u.Query()["orgId"]) != 1 || u.Query().Get("from") != "8200000" {
		t.Fatal(u)
	}
	base := "https://grafana.example.org/grafana"
	a := base + "/d/uid/name?from=1&to=2"
	b := a + "&viewPanel=4"
	payload["annotations"] = map[string]any{"panel_url": b}
	for _, bad := range []string{"javascript:alert(1)", base + "-x/d/a/b", base + "/d/../b", base + "/d/a/%2e%2e", base + "/d/a/b?orgId=2", base + "/d/a/b?redirect=https://x", "https://user@grafana.example.org/grafana/d/a/b", base + "/d/a/b%0a", "https://grafana.example.org.evil/grafana/d/a/b", "http://grafana.example.org/grafana/d/a/b", "https://grafana.example.org:444/grafana/d/a/b", a + "&orgId=1&orgId=2"} {
		payload["grafana_alerting"] = map[string]any{"panel_url": bad}
		if got := choose(); got["panel_url"] != b || got["dashboard_url"] != nil || strings.Contains(fmt.Sprint(got), bad) {
			t.Fatal(bad, got)
		}
	}
	payload["grafana_alerting"] = map[string]any{"dashboard_url": a, "panel_url": b}
	if got := choose(); got["dashboard_url"] != a || got["panel_url"] != b {
		t.Fatal(got)
	}
	payload["grafana_alerting"] = map[string]any{"dashboard_url": a}
	if got := choose(); got["dashboard_url"] != a || got["panel_url"] != nil {
		t.Fatal(got)
	}
	delete(payload, "grafana_alerting")
	delete(payload, "annotations")
	delete(labels, "pod")
	if got := choose(); got["dashboard_source"] != "static" {
		t.Fatal(got)
	}
	cfg := integration["grafana"].(map[string]any)
	cfg["dashboards"] = append(cfg["dashboards"].([]any), map[string]any{"match": map[string]any{"namespace": "payments"}, "name": "second", "slug": "b", "dashboard_uid": "a"})
	if got := choose(); got["dashboard_rule"] != "second" {
		t.Fatal(got)
	}
	labels["pod"] = "abc"
	if got := choose(); got["dashboard_rule"] != "Kubernetes Pod" {
		t.Fatal(got)
	}
	delete(integration, "grafana")
	payload["annotations"] = map[string]any{"dashboard_url": a}
	if got := choose(); got["dashboard_source"] != "static" {
		t.Fatal(got)
	}
}

func TestDashboardNotification(t *testing.T) {
	p := map[string]any{"panel_url": "https://g/d/a?viewPanel=2", "dashboard_url": "https://g/d/a", "runbook_url": "https://book"}
	for _, tmpl := range []string{"", "{{ .panel_url }}", "[Panel]({{ .panel_url }})", "{{ .missing }}"} {
		text := renderNotificationText(nil, p, tmpl)
		for _, k := range []string{"panel_url", "runbook_url"} {
			if strings.Count(text, p[k].(string)) != 1 {
				t.Fatal(text)
			}
		}
		if !strings.Contains(text, "Dashboard: https://g/d/a") {
			t.Fatal(text)
		}
	}
}

func TestDashboardChannelsAndBatch(t *testing.T) {
	integration := grafanaFixture(t)
	const prefix = "https://grafana.example.org/grafana/d/pods/view?"
	now := time.Unix(10000, 0)
	envelope := map[string]any{"alerts": []any{map[string]any{"dashboardURL": prefix + "from=1"}, map[string]any{"dashboardURL": prefix + "from=2"}}}
	for i, raw := range anyList(envelope["alerts"]) {
		p := normalizeGrafanaAlertingAlert(envelope, annotationsAny(raw))
		if got := dashboardLinks(integration, p, nil, now); got["dashboard_url"] != prefix+fmt.Sprint("from=", i+1) {
			t.Fatal(got)
		}
	}
	payload := normalizeAlertmanagerAlert(nil, map[string]any{"annotations": map[string]any{"panel_url": prefix + "viewPanel=1"}})
	links := dashboardLinks(integration, payload, nil, now)
	if links["panel_url"] == nil {
		t.Fatal(links)
	}
	panel := links["panel_url"].(string)
	links["title"] = "alarm"
	if strings.Contains(callMessage(links), panel) {
		t.Fatal("voice link")
	}
	wire := toAlertmanagerPayload(links)
	b, _ := json.Marshal(wire)
	if !strings.Contains(string(b), "panel_url") {
		t.Fatal(string(b))
	}
	plain := telegramMessageWithActions("1", "alarm", "ag", telegramShiftOptions{}, "")
	buttons := telegramMessageWithActions("1", "alarm", "ag", telegramShiftOptions{panel: panel}, "")
	rows := func(v map[string]any) []any { return v["reply_markup"].(map[string]any)["inline_keyboard"].([]any) }
	if len(rows(buttons)) != len(rows(plain))+1 || !strings.Contains(fmt.Sprint(buttons), panel) {
		t.Fatal(buttons)
	}
}
func BenchmarkDashboardIngest(b *testing.B) {
	for _, mode := range []string{"without", "with"} {
		b.Run(mode, func(b *testing.B) {
			e := New(newMemStore())
			config := grafanaFixture(b)
			if mode == "without" {
				delete(config, "grafana")
			}
			config["id"] = "integration"
			config["routes"] = []any{map[string]any{"id": "default", "is_default": true, "match_type": "all"}}
			event := map[string]any{"labels": map[string]any{"alertname": "KubePodCrashLooping", "namespace": "payments", "instance": "node-1", "pod": "api-1"}, "starts_at": "2026-12-26T10:15:00Z"}
			p, err := e.prepareAlert(b.Context(), config, event)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				e.ingestOneLocked(store.NewState(), config, p, "2026-12-26T10:15:00Z", nil, func(map[string]any, model.AlertGroup, bool) {})
			}
		})
	}
}

func TestGrafanaRuleLimits(t *testing.T) {
	for _, bad := range []map[string]any{
		{"time_before": "-1ms"}, {"time_after": "1us"}, {"time_after": "3000000h"},
		{"time_before": "0s", "time_after": "0s"}, {"dashboard_uid": "../x"},
		{"slug": strings.Repeat("x", 129)}, {"match": map[string]any{}},
		{"panel_id": 1.5}, {"name": strings.Repeat("x", 129)},
	} {
		g := grafanaFixture(t)["grafana"].(map[string]any)
		r := anyList(g["dashboards"])[0].(map[string]any)
		for k, v := range bad {
			r[k] = v
		}
		if err := validateGrafana(g); err == nil || !strings.Contains(err.Error(), "dashboards[0]") {
			t.Fatalf("invalid rule %v: %v", bad, err)
		}
	}
}
