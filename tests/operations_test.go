package tests

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type opFields = map[string]any

func TestResponseOperations(t *testing.T) {
	actor := func(id string) context.Context {
		return authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: id})
	}
	ctx := actor("admin")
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
	users := []any{}
	for _, name := range []string{"anna", "peter", "kate"} {
		users = append(users, must(e.CreateUser(ctx, opFields{"name": name, "username": name, "role": "responder"}))["id"])
	}
	team := must(e.CreateTeam(ctx, opFields{"name": "Ops", "member_ids": users}))["id"].(string)
	do := func(p opFields) any {
		t.Helper()
		p["team_id"] = team
		v, err := e.Operations(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	sched := must(e.CreateSchedule(ctx, opFields{"team_id": team, "name": "main", "rotation": opFields{"enabled": true, "start_at": "2020-01-01T00:00:00Z", "handoff_interval": 1, "handoff_unit": "days", "participant_ids": []any{users[0]}}}))
	sid := sched["id"].(string)
	request := func(recipient any) any {
		v, err := e.Operations(actor(users[0].(string)), opFields{"team_id": team, "kind": "swap", "action": "request", "schedule_id": sid, "start_at": start.Format(time.RFC3339), "until": start.Add(time.Hour).Format(time.RFC3339), "recipient": recipient})
		if err != nil {
			t.Fatal(err)
		}
		return v.(opFields)["id"]
	}
	ids := []any{request(users[1]), request(users[2])}
	accept := func(i int, person any) error {
		_, err := e.Operations(actor(person.(string)), opFields{"team_id": team, "kind": "swap", "action": "accept", "schedule_id": sid, "id": ids[i]})
		return err
	}
	if accept(0, users[2]) == nil {
		t.Fatal("unrelated actor accepted request")
	}
	var wg sync.WaitGroup
	var errs [2]error
	for i := range 2 {
		wg.Go(func() { errs[i] = accept(i, users[i+1]) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("expected one winner %v", errs)
	}
	actual := must(e.GetItem(ctx, "schedules", sid))
	if len(actual["overrides"].([]any)) != 1 {
		t.Fatal("wrong override count")
	}
	src := must(e.CreateIntegration(ctx, opFields{"name": "api", "team_id": team}))
	for _, project := range []string{"shop", "ops", "shop"} {
		must(e.IngestAlert(ctx, src["key"].(string), opFields{"title": "Down", "labels": opFields{"project": project}}))
	}
	relative := opFields{"hours": "12", "group_by": "project", "integration_id": src["id"]}
	if v := must(e.ListCollectionPage(ctx, "alerts", relative)); v["total"] != 3 || len(v["groups"].([]opFields)) != 2 {
		t.Fatal("relative window missed freshly ingested alerts")
	}
	for _, invalid := range []opFields{{"hours": "0"}, {"hours": "745"}, {"hours": "-2"}, {"hours": "12", "to": start.Format(time.RFC3339)}, {"hours": "abc"}} {
		if _, err := e.ListCollectionPage(ctx, "alerts", invalid); err == nil {
			t.Fatalf("accepted invalid alert window %v", invalid)
		}
	}
	q := opFields{"from": start.Add(-13 * time.Hour).Format(time.RFC3339), "to": start.Format(time.RFC3339), "group_by": "project", "limit": 1}
	page := must(e.ListCollectionPage(ctx, "alerts", q))
	if len(page["groups"].([]opFields)) != 2 {
		t.Fatal("pagination truncated facets")
	}
	q["label"] = "project"
	q["value"] = "shop"
	if v := must(e.ListCollectionPage(ctx, "alerts", q)); v["total"] != 2 {
		t.Fatal("bad label selection", v["total"])
	}
	pageID := do(opFields{"kind": "page", "action": "create", "title": "Shop"}).(opFields)["id"].(string)
	do(opFields{"kind": "post", "action": "create", "page": pageID, "message": "Degraded", "state": "degraded", "component": "api"})
	feed, err := e.PublicStatus(ctx, pageID, "api")
	if err != nil || len(feed) != 2 {
		t.Fatal(err, feed)
	}
	if feed, err = e.PublicStatus(ctx, pageID, "other"); err != nil || len(feed) != 1 {
		t.Fatal("component leak")
	}
	db := st.(store.ResponseOperationsStore)
	email := "reader@example.org"
	digest := func(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
	if ok, err := db.RequestCode(ctx, pageID, email, digest("otp")); err != nil || !ok {
		t.Fatal("request", err)
	}
	if ok, err := db.RequestCode(ctx, pageID, email, digest("otp2")); err != nil || ok {
		t.Fatal("cooldown", err)
	}
	if _, err := e.StatusAction(ctx, pageID, "verify", email, "wrong", "", ""); err == nil {
		t.Fatal("bad code accepted")
	}
	token, err := e.StatusAction(ctx, pageID, "verify", email, "otp", "", "")
	if err != nil || token == "" {
		t.Fatal("verification", err)
	}
	if _, err = e.StatusAction(ctx, pageID, "verify", email, "otp", "", ""); err == nil {
		t.Fatal("replayed code")
	}
	change := func(action string) {
		t.Helper()
		if _, err = e.StatusAction(ctx, pageID, action, "", "", "api", token); err != nil {
			t.Fatal(action, err)
		}
	}
	change("subscribe")
	publish := func(component string) {
		do(opFields{"kind": "post", "action": "create", "page": pageID, "message": "Test", "state": "operational", "component": component})
	}
	publish("db")
	publish("api")
	m, err := db.NextStatusMail(ctx)
	if err != nil || m.Email != email || !strings.Contains(m.Body, "api") {
		t.Fatal("mail", m, err)
	}
	if other, err := db.NextStatusMail(ctx); err != nil || other.Page != "" {
		t.Fatal("duplicate or unfiltered", other, err)
	}
	if err = db.FinishStatusMail(ctx, m, false); err != nil {
		t.Fatal(err)
	}
	change("unsubscribe")
	publish("api")
	if other, err := db.NextStatusMail(ctx); err != nil || other.Page != "" {
		t.Fatal("unsubscribe", other, err)
	}
	change("subscribe")
	if e.AnalyticsSupported() {
		access := func(emails []any) {
			if do(opFields{"kind": "page", "action": "access", "id": pageID, "readers": emails}) != true {
				t.Fatal("ACL")
			}
		}
		access([]any{email})
		if _, err = e.PublicStatus(ctx, pageID, ""); !errors.Is(err, store.ErrStatusLogin) {
			t.Fatal("anonymous client read", err)
		}
		if _, reader, err := e.ReadStatus(ctx, pageID, "", token); err != nil || reader.Email != email || reader.Component == nil || *reader.Component != "api" {
			t.Fatal("reader", reader, err)
		}
		if ok, err := db.RequestCode(ctx, pageID, "other@example.org", "bad"); err != nil || ok {
			t.Fatal("outsider", err)
		}
		publish("api")
		access([]any{})
		if _, _, err := e.ReadStatus(ctx, pageID, "", token); !errors.Is(err, store.ErrStatusLogin) {
			t.Fatal("revoked session", err)
		}
		if other, err := db.NextStatusMail(ctx); err != nil || other.Page != "" {
			t.Fatal("revoked mail", other, err)
		}
	} else {
		if _, err := e.Operations(ctx, opFields{"team_id": team, "kind": "page", "action": "access", "id": pageID, "readers": []any{email}}); err == nil {
			t.Fatal("CE ACL")
		}
		change("logout")
		if _, err = e.StatusAction(ctx, pageID, "subscribe", "", "", "", token); err == nil {
			t.Fatal("stale session")
		}
	}
	if do(opFields{"kind": "page", "action": "disable", "id": pageID}) != true {
		t.Fatal("revoke")
	}
	if _, err = e.PublicStatus(ctx, pageID, ""); err == nil {
		t.Fatal("stale capability")
	}
	private := opFields{"team_id": team, "kind": "page", "action": "create", "client": "Private customer", "title": "Status"}
	v, err := e.Operations(ctx, private)
	if e.AnalyticsSupported() {
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.PublicStatus(ctx, v.(opFields)["id"].(string), ""); !errors.Is(err, store.ErrStatusLogin) {
			t.Fatal("client page open by default", err)
		}
	} else if err == nil {
		t.Fatal("client page accepted in community")
	}
	outsider := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "outsider", TeamScoped: true, TeamIDs: []string{"other"}})
	if _, err = e.Operations(outsider, opFields{"team_id": team, "kind": "page", "action": "list"}); err == nil {
		t.Fatal("foreign pages disclosed")
	}
	for _, source := range []string{"gitlab", "argocd"} {
		for _, env := range []string{"production", "stage"} {
			p := opFields{"kind": "deploy", "action": "create", "service": "cart", "source": source, "environment": env, "event_id": "123", "version": "abc"}
			if do(p).(opFields)["created"] != true || do(p).(opFields)["created"] != false {
				t.Fatal("deployment not idempotent")
			}
		}
	}
	if e.AnalyticsSupported() {
		rule := opFields{"kind": "runbook", "action": "preview", "trigger": "create", "service": "cart", "sample_service": "cart", "contains": "check", "sample_title": "Checkout", "steps": []any{opFields{"kind": "assign", "text": users[1], "when": "unassigned"}, opFields{"kind": "note", "text": "{{title}} / {{service}}", "when": "assigned"}, opFields{"kind": "task", "text": "skip", "when": "linked"}}}
		simulated := do(rule).(opFields)["steps"].([]store.ResponseStep)
		if len(simulated) != 3 || simulated[1].Text != "Checkout / cart" || simulated[1].CompletedBy != "runbook" || simulated[2].Outcome != "skipped" {
			t.Fatal(simulated)
		}
		rule["min_episodes"] = 1
		if len(do(rule).(opFields)["steps"].([]store.ResponseStep)) != 0 {
			t.Fatal("episode condition")
		}
		do(opFields{"kind": "runbook", "action": "create", "trigger": "create", "service": "cart", "steps": []any{opFields{"kind": "assign", "text": users[1]}, opFields{"kind": "task", "text": "Investigate"}}})
		pay := do(opFields{"kind": "payroll", "action": "preview", "schedules": []any{sid, sid}, "month": "2025-03", "timezone": "Europe/Berlin", "hourly_minor": 100, "limit_hours": 160})
		b, _ := json.Marshal(pay)
		if !strings.Contains(string(b), `"amount_minor":74300`) || !strings.Contains(string(b), `"overload":true`) {
			t.Fatal(string(b))
		}
	}
	c := must(e.Incidents(ctx, opFields{"team_id": team, "action": "create", "title": "Checkout", "service": "cart", "dashboard": "https://grafana.example/d/a?from=1&to=2&token=secret"}, true))["incident"].(store.Incident)
	if strings.Contains(c.Events[0].Detail, "secret") {
		t.Fatal("query leaked")
	}
	if e.AnalyticsSupported() && (len(c.Steps) != 2 || c.Coordinator != users[1]) {
		t.Fatal("missing automation", c)
	}
	if e.AnalyticsSupported() {
		done := opFields{"team_id": team, "action": "step_done", "revision": c.Revision, "id": c.ID, "step_id": c.Steps[1].ID}
		updated := must(e.Incidents(ctx, done, true))["incident"].(store.Incident)
		if updated.Steps[1].CompletedBy != "admin" {
			t.Fatal("step not completed")
		}
		if _, err = e.Incidents(ctx, done, true); err == nil {
			t.Fatal("replayed transition")
		}
	}
	if e.AnalyticsSupported() {
		must(e.UpdateTeam(ctx, team, opFields{"member_ids": []any{users[0], users[2]}}))
		failed := must(e.Incidents(ctx, opFields{"team_id": team, "action": "create", "title": "Retry", "service": "cart", "dashboard": "https://grafana.example/d/a"}, true))["incident"].(store.Incident)
		if len(failed.Steps) != 2 || failed.Steps[0].Outcome != "failed" {
			t.Fatal("missing failed step", failed)
		}
		retry := opFields{"team_id": team, "action": "step_retry", "revision": failed.Revision, "id": failed.ID, "step_id": failed.Steps[0].ID}
		if _, err = e.Incidents(ctx, retry, true); err == nil {
			t.Fatal("assigned removed member")
		}
		retry["coordinator"] = users[2]
		fixed := must(e.Incidents(ctx, retry, true))["incident"].(store.Incident)
		if fixed.Coordinator != users[2] || len(fixed.Steps) != 2 || fixed.Steps[1] != failed.Steps[1] {
			t.Fatal("retry changed other steps", fixed)
		}
		retry["revision"] = fixed.Revision
		if _, err = e.Incidents(ctx, retry, true); err == nil {
			t.Fatal("replayed completed step")
		}
	}
	matches := do(opFields{"kind": "correlate", "id": c.ID, "environment": "production"}).(opFields)["items"].([]store.Operation)
	if len(matches) != 2 || matches[0].Data["source"] == matches[1].Data["source"] {
		t.Fatal("bad changes", matches)
	}
}
