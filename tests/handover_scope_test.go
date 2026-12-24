package tests

import (
	"context"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestHandoverScopes(t *testing.T) {
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	team := func(name string) string {
		v, err := e.CreateTeam(ctx, map[string]any{"name": name})
		check(err)
		return v["id"].(string)
	}
	own, other, empty := team("Own"), team("Private"), team("Empty")
	var shared string
	for _, id := range []string{own, other, ""} {
		s, err := e.CreateIntegration(ctx, map[string]any{"name": "Source" + id, "team_id": id})
		check(err)
		if id == "" {
			shared = s["id"].(string)
		}
		_, err = e.IngestAlert(ctx, s["key"].(string), map[string]any{"title": "Down" + id, "status": "firing"})
		check(err)
	}
	now := time.Now()
	params := func(scope, id string) map[string]any {
		return map[string]any{"scope": scope, "team_id": id, "from": now.Add(-time.Hour).Format(time.RFC3339), "to": now.Add(time.Hour).Format(time.RFC3339)}
	}
	viewer := func(ids ...string) context.Context {
		return authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, ID: "member", TeamScoped: true, TeamIDs: ids})
	}
	report := func(c context.Context, scope, id string, want int) map[string]any {
		t.Helper()
		r, err := e.Handover(c, params(scope, id), false)
		check(err)
		rows := r["rows"].([]map[string]any)
		if r["alerts"] != want || len(rows) != want || r["integrations"] != want {
			t.Fatalf("unexpected report %+v", r)
		}
		load, present := r["load"].([]store.ShiftLoad)
		if (scope == "") != present {
			t.Fatalf("load visibility for scope %q: %v", scope, present)
		}
		if present {
			total := 0
			for _, row := range load {
				total += row.Events
			}
			if total != want {
				t.Fatalf("load %+v, want %d events", load, want)
			}
		}
		if scope != "" && len(r["history"].([]store.Handover)) != 0 {
			t.Fatal("aggregate includes history")
		}
		if !authz.FromContext(c).Can(authz.ActionAdmin) {
			if _, ok := r["overview"]; ok {
				t.Fatal("private overview")
			}
			for _, row := range rows {
				if !authz.FromContext(c).MayAccessTeam(row["team_id"].(string)) {
					t.Fatal("foreign incident")
				}
			}
		}
		return r
	}
	report(ctx, "", empty, 0)
	overview := report(ctx, "all", "", 3)["overview"].([]store.ShiftTeam)
	if len(overview) != 4 {
		t.Fatal(overview)
	}
	for _, v := range overview {
		if v.Open != v.Alerts || v.Integrations != v.Alerts || (v.ID == empty) != (v.Alerts == 0) {
			t.Fatal(v)
		}
	}
	user := viewer(own)
	report(user, "all", "", 2)
	report(viewer(), "all", "", 1)
	report(user, "unassigned", "", 1)
	report(user, "", own, 1)
	for _, p := range []map[string]any{params("", other), params("all", own), params("invalid", ""), params("", "")} {
		if _, err := e.Handover(user, p, false); err == nil {
			t.Fatal("allowed", p)
		}
	}
	for _, scope := range []string{"all", "unassigned"} {
		if _, err := e.Handover(ctx, params(scope, ""), true); err == nil {
			t.Fatal("aggregate write")
		}
	}
	lead := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, LeadOnly: true, LeadTeamIDs: []string{own}, TeamScoped: true})
	report(lead, "all", "", 1)
	if _, err := e.Handover(lead, params("unassigned", ""), false); err == nil {
		t.Fatal("lead-only access to unassigned sources")
	}
	editor := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleEditor, TeamScoped: true, TeamIDs: []string{own}})
	if _, err := e.UpdateIntegration(editor, shared, map[string]any{"team_id": other}); err == nil {
		t.Fatal("moved to inaccessible team")
	}
	move := func(id string) {
		_, err := e.UpdateIntegration(ctx, shared, map[string]any{"team_id": id})
		check(err)
	}
	move(other)
	if _, err := e.UpdateIntegration(editor, shared, map[string]any{"team_id": own}); err == nil {
		t.Fatal("moved from inaccessible team")
	}
	report(user, "all", "", 1)
	report(user, "unassigned", "", 0)
	report(ctx, "", other, 2)
	move("")
	report(user, "unassigned", "", 1)
}
