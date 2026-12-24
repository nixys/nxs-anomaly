package tests

import (
	"slices"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestIncidentJobs(t *testing.T) {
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
	chain := must(e.CreateEscalationChain(ctx, map[string]any{"name": "wait", "steps": []any{map[string]any{"kind": "WAIT", "delay_minutes": 5}}}))
	arm := func(name string, rule map[string]any) map[string]any {
		return must(e.CreateIntegration(ctx, map[string]any{"name": name, "team_id": team, "technical_service": map[string]any{"name": name, "criticality": "P1", "incident_rule": rule}, "routes": []any{map[string]any{"name": "default", "match_type": "all", "is_default": true, "escalation_chain_id": chain["id"]}}}))
	}
	ingest := func(src map[string]any, title string) string {
		return must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": title, "labels": map[string]any{"alertname": title}}))["group"].(map[string]any)["id"].(string)
	}
	src := arm("Timeout", map[string]any{"mode": "draft", "after_seconds": 60})
	ingest(src, "eligible")
	ack := ingest(src, "ack")
	must(e.AcknowledgeGroup(ctx, ack))
	must(e.UnacknowledgeGroup(ctx, ack))
	silence := ingest(src, "silent")
	must(e.SilenceGroup(ctx, silence, 60))
	closed := ingest(src, "closed")
	must(e.ResolveGroup(ctx, closed))
	reopen := ingest(src, "reopen")
	must(e.ResolveGroup(ctx, reopen))
	must(e.UnresolveGroup(ctx, reopen))
	obsolete := arm("Revised", map[string]any{"mode": "draft", "after_seconds": 60})
	ingest(obsolete, "old")
	must(e.UpdateIntegration(ctx, obsolete["id"].(string), map[string]any{"technical_service": map[string]any{"name": "Revised", "criticality": "P1", "incident_rule": nil}}))
	ingest(arm("Step", map[string]any{"mode": "draft", "step": 1}), "step")
	ingest(arm("Not reached", map[string]any{"mode": "draft", "step": 2}), "unreached")
	ingest(arm("Preview", map[string]any{"mode": "preview", "step": 1}), "dry-run")
	list := func() []store.Incident {
		return must(e.Incidents(ctx, map[string]any{"team_id": team}, false))["items"].([]store.Incident)
	}
	must(e.RunWorkerCycle(ctx))
	if r := list(); len(r) != 1 || r[0].Title != "Step" {
		t.Fatal("step", r)
	}
	st2, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	now := time.Now().UTC().Add(2 * time.Minute)
	done := make(chan error, 2)
	for _, db := range []store.PostgreSQLStore{st, st2} {
		go func() {
			for {
				ok, err := db.(store.IncidentJobStore).RunIncidentJob(ctx, now)
				if err != nil || !ok {
					done <- err
					return
				}
			}
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if r := list(); len(r) != 2 || r[0].Title != "Timeout" {
		t.Fatal("after deadline", r)
	}
	if ok, err := st2.(store.IncidentJobStore).RunIncidentJob(ctx, now); err != nil || ok {
		t.Fatal("replayed", ok, err)
	}

	user := must(e.CreateUser(ctx, map[string]any{"username": "invited", "name": "Invite"}))
	must(e.UpdateTeam(ctx, team, map[string]any{"member_ids": []any{user["id"]}}))
	auto := arm("Unique", map[string]any{"mode": "draft", "step": 1, "attach_if_unique": true, "invite_user_ids": []any{user["id"], "foreign"}, "suggest_category": "warning"})
	preview := func(want string) {
		r := must(e.DebugRoute(ctx, auto["key"].(string), map[string]any{"title": "debug"}))
		if r["incident_preview"].(map[string]any)["decision"] != want {
			t.Fatal(r["incident_preview"])
		}
	}
	preview("draft")
	ingest(auto, "first")
	must(e.RunWorkerCycle(ctx))
	preview("attach")
	ingest(auto, "second")
	must(e.RunWorkerCycle(ctx))
	var matched store.Incident
	for _, c := range list() {
		if c.Title == "Unique" {
			matched = c
		}
	}
	if len(matched.Episodes) != 2 || len(matched.Invited) != 1 || matched.Invited[0] != user["id"] || matched.Episodes[1].Suggestion != "warning" {
		t.Fatal(matched)
	}
	id := ingest(auto, "manual")
	group := must(st.GetItem(ctx, "alert_groups", id))
	must(e.Incidents(ctx, map[string]any{"action": "create", "team_id": team, "title": "Manual", "group_id": id, "episode_id": group["episode_id"]}, true))
	preview("manual_choice")
	ingest(auto, "ambiguous")
	must(e.RunWorkerCycle(ctx))
	if len(list()) != 4 {
		t.Fatal("unexpected automatic attachment or duplicate", list())
	}

	staged := arm("Staged", map[string]any{"mode": "draft", "step": 1})
	service := staged["technical_service"].(map[string]any)
	old := service["incident_rule"].(map[string]any)["version"]
	ingest(staged, "pending")
	change := func(s map[string]any) {
		s["name"] = "Staged"
		s["criticality"] = "P1"
		must(e.UpdateIntegration(ctx, staged["id"].(string), map[string]any{"technical_service": s}))
	}
	change(map[string]any{"incident_rule": map[string]any{"mode": "draft", "step": 1, "declare_for_team_id": team}})
	newID := ingest(staged, "new")
	must(e.RunWorkerCycle(ctx))
	if r := list(); len(r) != 5 || !slices.ContainsFunc(r, func(c store.Incident) bool {
		return c.Title == "Staged" && c.Status == "declared" && len(c.Episodes) == 1 && c.Episodes[0].Group == newID
	}) {
		t.Fatal("expected one declared", r)
	}
	ingest(staged, "pending-at-rollback")
	change(map[string]any{"restore_rule_version": old})
	restoredID := ingest(staged, "restored")
	must(e.RunWorkerCycle(ctx))
	if r := list(); len(r) != 6 || !slices.ContainsFunc(r, func(c store.Incident) bool {
		return c.Title == "Staged" && c.Status == "draft" && len(c.Episodes) == 1 && c.Episodes[0].Group == restoredID
	}) {
		t.Fatal("restored rule", r)
	}

	// Membership may change after assignment but before the draft is created.
	pending := arm("Former coordinator", map[string]any{"mode": "draft", "step": 1})
	assign := func(title string) map[string]any {
		id := ingest(pending, title)
		g := must(st.GetItem(ctx, "alert_groups", id))
		return must(e.AssignCoordinator(ctx, id, g["episode_id"].(string), user["id"].(string)))
	}
	manual := assign("manual creation")
	assign("automated creation")
	must(e.UpdateTeam(ctx, team, map[string]any{"member_ids": []any{}}))
	created := must(e.Incidents(ctx, map[string]any{"action": "create", "team_id": team, "title": "Manual creation", "group_id": manual["id"], "episode_id": manual["episode_id"]}, true))["incident"].(store.Incident)
	if created.Coordinator != "" {
		t.Fatal("former member carried to manual draft")
	}
	must(e.RunWorkerCycle(ctx))
	if !slices.ContainsFunc(list(), func(c store.Incident) bool { return c.Title == "Former coordinator" && c.Coordinator == "" }) {
		t.Fatal("expected automated draft without former member")
	}
}
