package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestDiagnosticEpisode(t *testing.T) {
	const pattern = "https://git.example/projects/{project}/diagnostics/{alertname}.md"
	svc := map[string]any{"name": "ops", "criticality": "P2", "runbook_url_template": pattern, "runbook_url": "https://git.example/index"}
	data := map[string]any{"technical_service": svc}
	i := map[string]any{}
	if err := parseTechnicalService(i, data); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{"project": "Team_A", "alertname": "Disk-High"}
	links := dashboardLinks(i, nil, labels, time.Now())
	g := model.WrapAlertGroup(map[string]any{"id": "g"})
	g.SetEpisodeLinks(links)
	for _, bad := range []string{"a.b", "..", "%2f", " x", "/", "a\\b", "", strings.Repeat("x", 129), "а"} {
		labels["project"] = bad
		r := dashboardLinks(i, nil, labels, time.Now())
		if r["runbook_url"] != svc["runbook_url"] || r["runbook_reason"] == nil {
			t.Fatal(r)
		}
	}
	p := notificationPayload(g, nil, "page")
	if p["runbook_url"] != "https://git.example/projects/Team_A/diagnostics/Disk-High.md" || appendServiceText("text", p, true) != "text" || !strings.Contains(appendServiceText("text", p, false), "Team_A") {
		t.Fatal(p)
	}
	for _, bad := range []string{pattern + "?x", pattern + "#x", pattern + "{x}", pattern + "{project}", "https://{project}.git/{alertname}", "https://x:y@git/{project}/{alertname}", pattern + "{{.Labels}}", pattern + "%7B", pattern + strings.Repeat("a", 2048)} {
		svc["runbook_url_template"] = bad
		if parseTechnicalService(i, data) == nil {
			t.Fatal(bad)
		}
	}
	svc["runbook_url_template"] = ""
	svc["runbook_url"] = ""
	if err := parseTechnicalService(i, data); err != nil {
		t.Fatal(err)
	}
	g.SetEpisodeLinks(dashboardLinks(i, nil, nil, time.Now()))
	if g.Raw()["runbook_url"] != nil {
		t.Fatal("stale URL")
	}
}

func TestBotActionLabels(t *testing.T) {
	for _, msg := range []map[string]any{SlackMessagePayload("text", "g", "https://anomaly"), MattermostMessagePayload("text", "g", "https://anomaly", "secret"), telegramMessageWithActions("c", "text", "g", telegramShiftOptions{}, "https://anomaly")} {
		b, _ := json.Marshal(msg)
		for _, label := range []string{"✅ Acknowledge", "🟢 Resolve", "🔕 Silence 1h", "🔕 Silence 4h", "🔕 Silence 8h", "🔗 Open in nxs-anomaly"} {
			if strings.Count(string(b), label) != 1 {
				t.Fatalf("%s %s", label, b)
			}
		}
	}
	for key, label := range map[string]string{"unack": "↩️ Undo acknowledge", "unresolve": "🔄 Reopen"} {
		for _, msg := range []any{SlackSettledPayload("text", "done", key, "g"), MattermostSettledUpdate("done", key, "g", "https://anomaly", "secret"), TelegramUndoRow(key, "g")} {
			b, _ := json.Marshal(msg)
			if !strings.Contains(string(b), label) {
				t.Fatal(string(b))
			}
		}
	}
	for mask := range 4 {
		o := telegramShiftOptions{}
		if mask&1 != 0 {
			o.issue = "n"
		}
		if mask&2 != 0 {
			o.runbook = "https://git"
		}
		msg := telegramMessageWithActions("1", "text", "g", o, "")
		b, _ := json.Marshal(msg)
		if strings.Contains(string(b), "issue:n") != (mask&1 != 0) ||
			strings.Contains(string(b), "📋 Create issue") != (mask&1 != 0) ||
			strings.Contains(string(b), "🔍 Runbooks") != (mask&2 != 0) || strings.Contains(string(b), "[]") {
			t.Fatal(string(b))
		}
	}
}

func TestTelegramIssueLabels(t *testing.T) {
	for _, tc := range []struct {
		status string
		tapped bool
		want   string
	}{
		{"", false, "Create issue"},
		{"", true, "Creating…"},
		{"sending", false, "Creating…"},
		{"unknown", false, "Review required"},
		{"forbidden", false, "Access denied"},
		{"invalid", false, "Check fields"},
		{"unavailable", false, "Redmine unavailable"},
		{"created", false, "Redmine #42"},
	} {
		a := boundMessage{dispatch: store.RedmineDispatch{Status: tc.status, ID: 42}, tapped: tc.tapped}
		if got, _ := a.issueStatus(); got != tc.want {
			t.Errorf("status=%q tapped=%t: got %q, want %q", tc.status, tc.tapped, got, tc.want)
		}
	}
}

func TestManualRedminePermissions(t *testing.T) {
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_TEAM_ID", "team")
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_PROJECT", "42")
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_URL", "https://tracker/rm")
	svc := map[string]any{"redmine_profile": "OPS", "name": "monitoring"}
	step := manualRedmine(svc, "team")
	a := boundMessage{tapped: true, TelegramAction: store.TelegramAction{Group: "grp-1", Action: "n", Episode: "e", Destination: redmineDestination(step), Recipient: "usr-bob"}}
	ms := chatopsFixture("team", "team")
	i := ms.row("integrations", "int-1")
	i["technical_service"] = svc
	ms.seed("integrations", i)
	g := ms.row("alert_groups", "grp-1")
	g["episode_id"] = "e"
	g["redmine_action"] = a.Destination
	g["runbook_url"] = "https://git"
	g["labels"] = map[string]any{"environment": "production", "alertname": "DiskUsageHigh", "project": "other"}
	ms.seed("alert_groups", g)
	e := crudEngine(ms)
	ctx := scopedCtx(authz.RoleResponder, "team")
	if _, err := postCommand(t, e, ctx, "issue grp-1"); err == nil {
		t.Fatal("typed issue")
	}
	bound := func(ctx context.Context) context.Context { return context.WithValue(ctx, telegramActionKey{}, a) }
	for _, bad := range []context.Context{scopedCtx(authz.RoleViewer, "team"), scopedCtx(authz.RoleResponder, "other"), context.Background()} {
		if _, err := postCommand(t, e, bound(bad), "issue grp-1"); err == nil {
			t.Fatal("unauthorized")
		}
	}
	a.Recipient = "other"
	if _, err := postCommand(t, e, bound(ctx), "issue grp-1"); err == nil {
		t.Fatal("wrong recipient")
	}
	a.Recipient = "usr-bob"
	for _, cmd := range []string{"issue grp-1", "ack grp-1", "issue grp-1"} {
		r, err := postCommand(t, e, bound(ctx), cmd)
		if err != nil {
			t.Fatal(err)
		}
		markup := e.TelegramActionMarkup(bound(ctx), r["response"].(map[string]any))
		b, _ := json.Marshal(markup)
		if !strings.Contains(string(b), "issue:n") || !strings.Contains(string(b), "🔍") || cmd == "ack grp-1" && !strings.Contains(string(b), "unack:") {
			t.Fatal(string(b))
		}
	}
	a.Episode = "old"
	if _, err := postCommand(t, e, bound(ctx), "issue grp-1"); err == nil {
		t.Fatal("stale")
	}
	if len(ms.data["notifications"]) == 0 {
		t.Fatal("not scheduled")
	}
	for _, n := range ms.data["notifications"] {
		payload := model.WrapNotification(n).Payload()
		if payload["subject"] != "Monitoring Alert: [production] DiskUsageHigh" || payload["project"] != "42" {
			t.Fatal(payload)
		}
	}
}
