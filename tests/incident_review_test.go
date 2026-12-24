package tests

import (
	"context"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestIncidentReviewCycle(t *testing.T) {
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
	m := map[string]any{}
	user := must(e.CreateUser(ctx, map[string]any{"name": "Reviewer", "username": "peer"}))["id"].(string)
	team := must(e.CreateTeam(ctx, map[string]any{"name": "Review", "member_ids": []any{user}}))["id"].(string)
	peer := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, ID: user, TeamScoped: true, TeamIDs: []string{team}})
	src := must(e.CreateIntegration(ctx, map[string]any{"name": "Checkout", "team_id": team, "technical_service": map[string]any{"name": "Checkout", "criticality": "P1"}}))
	g := must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down", "severity": "critical"}))["group"].(map[string]any)
	c := must(e.Incidents(ctx, map[string]any{"action": "create", "title": "P1", "team_id": team, "group_id": g["id"], "episode_id": g["episode_id"]}, true))["incident"].(store.Incident)
	if c.Episodes[0].Priority != "P1" {
		t.Fatal(c)
	}
	m = map[string]any{"team_id": team, "id": c.ID, "revision": c.Revision, "review_revision": 0, "notes": "manual", "cause": "regression", "impact": "checkout", "response": "rollback", "reviews": "true"}
	change := func(actor context.Context, action string) store.IncidentReview {
		t.Helper()
		m["action"] = "review_" + action
		r := must(e.Incidents(actor, m, true))["review"].(store.IncidentReview)
		m["review_revision"] = r.Revision
		return r
	}
	reject := func(actor context.Context, action string) {
		t.Helper()
		m["action"] = "review_" + action
		if _, err := e.Incidents(actor, m, true); err == nil {
			t.Fatal("accepted", action)
		}
	}
	reject(ctx, "skip")
	r := change(ctx, "draft")
	if len(r.Timeline) < 3 {
		t.Fatal(r)
	}
	delete(m, "notes")
	must(e.AcknowledgeGroup(ctx, g["id"].(string)))
	r = change(ctx, "draft")
	ack := 0
	for _, event := range r.Timeline {
		if event.Action == "acknowledged" {
			ack++
		}
	}
	if ack != 1 || r.Notes != "manual" {
		t.Fatal(r)
	}
	if again := change(ctx, "draft"); len(again.Timeline) != len(r.Timeline) {
		t.Fatal(again)
	}
	m["action"] = "close"
	c = must(e.Incidents(ctx, m, true))["incident"].(store.Incident)
	m["revision"] = c.Revision
	change(ctx, "submit")
	reject(ctx, "sign")
	change(peer, "sign")
	reject(peer, "approve")
	approved := change(ctx, "approve")
	must(e.ResolveGroup(ctx, g["id"].(string)))
	m["review_revision"] = 1
	reject(ctx, "draft")
	m["review_revision"] = approved.Revision
	m["owner"], m["link"], m["task_title"], m["task_action"] = user, "release-2", "Fix", "assign"
	m["assign_by"], m["due"] = "2026-03-29T01:00:00+01:00", "2026-03-29T03:00:00+02:00"
	task := change(ctx, "task").Tasks[0]
	if task.Due.Sub(task.AssignBy) != time.Hour {
		t.Fatal(task)
	}
	db := st.(interface{ RemindReviewTasks(context.Context) error })
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- db.RemindReviewTasks(ctx) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	reminders := func() int { return len(must(e.Incidents(peer, m, false))["reminders"].([]string)) }
	if reminders() != 1 {
		t.Fatal("missing reminder")
	}
	must(e.UpdateTeam(ctx, team, map[string]any{"member_ids": []any{}}))
	if reminders() != 0 {
		t.Fatal("reminder after removal")
	}
	must(e.UpdateTeam(ctx, team, map[string]any{"member_ids": []any{user}}))
	m["task_id"], m["task_action"] = task.ID, "complete"
	reject(peer, "task")
	m["evidence"] = "test passed"
	change(peer, "task")
	if reminders() != 0 {
		t.Fatal("stale reminder")
	}
	m["task_action"] = "reopen"
	change(ctx, "task")
	m["task_action"], m["due"] = "assign", "2099-01-01T10:00:00Z"
	change(ctx, "task")
	if reminders() != 0 {
		t.Fatal("old deadline reminder")
	}
	m["cause"] = "new"
	change(ctx, "draft")
	latest := m["review_revision"]
	m["review_revision"] = approved.Revision
	old := must(e.Incidents(ctx, m, false))["reviews"].([]store.IncidentReview)[0]
	if old.Cause != "regression" || old.Status != "approved" {
		t.Fatal(old)
	}

	m["review_revision"] = latest
	m["reason"] = "Synthetic training case"
	if skipped := change(ctx, "skip"); skipped.Status != "skipped" || skipped.Reason == "" {
		t.Fatal(skipped)
	}
}
