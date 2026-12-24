package tests

import (
	"slices"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestIncidentEpisodeSplit(t *testing.T) {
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
	src := must(e.CreateIntegration(ctx, map[string]any{"name": "API", "team_id": team}))
	must(e.SaveBusinessImpact(ctx, map[string]any{
		"name": "Checkout", "team_id": team, "rate": 100000, "off_rate": 0, "start": 0, "end": 0, "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC",
		"rules": []any{map[string]any{"integration_id": src["id"], "labels": map[string]string{"service": "api"}, "percent": 100}},
	}, false))
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	end := start.Add(10 * time.Minute)
	checkCost := func() {
		t.Helper()
		report := must(e.BusinessImpact(ctx, start.Format(time.RFC3339), end.Format(time.RFC3339), team, ""))
		if report["total"] != int64(1000000) {
			t.Fatal(report)
		}
	}
	other := must(e.CreateTeam(ctx, map[string]any{"name": "Network"}))["id"].(string)
	otherSource := must(e.CreateIntegration(ctx, map[string]any{"name": "Network", "team_id": other}))
	var c store.Incident
	var move any
	for _, label := range []string{"a", "b", "c"} {
		source := src
		if label == "c" {
			source = otherSource
		}
		g := must(e.IngestAlert(ctx, source["key"].(string), map[string]any{"title": label, "starts_at": start.Format(time.RFC3339), "labels": map[string]any{"alertname": label, "service": "api"}}))["group"].(map[string]any)
		p := map[string]any{"action": "create", "title": "Incident", "team_id": team, "group_id": g["id"], "episode_id": g["episode_id"]}
		if c.ID != "" {
			p["action"], p["id"], p["revision"] = "attach", c.ID, c.Revision
		}
		if label == "c" {
			if _, err := e.Incidents(ctx, p, true); err == nil {
				t.Fatal("cross-team attach must be explicit")
			}
			p["cross_team"] = true
		}
		c = must(e.Incidents(ctx, p, true))["incident"].(store.Incident)
		must(e.EpisodeWork(ctx, map[string]any{"team_id": source["team_id"], "id": "charge-" + label, "source": "sms", "currency": "RUB", "group_id": g["id"], "episode_id": g["episode_id"], "channel": 50, "start": start}, true))
		move = g["episode_id"]
		p["action"], p["id"] = "create", ""
		if _, err := e.Incidents(ctx, p, true); err == nil {
			t.Fatal("duplicate ownership")
		}
	}
	if c.Revision != 3 || len(c.Episodes) != 3 {
		t.Fatal(c)
	}
	handover := must(e.Handover(ctx, map[string]any{"team_id": team, "from": start, "to": time.Now().UTC(), "note": "Follow " + c.ID}, true))
	if handover["id"] == "" {
		t.Fatal(handover)
	}
	verify := func() {
		var total int64
		for _, tid := range []string{team, other} {
			r := must(e.EpisodeWork(ctx, map[string]any{"team_id": tid, "currency": "RUB", "from": start.Format(time.RFC3339), "to": end.Format(time.RFC3339)}, false))
			total += r["total"].(int64)
		}
		if total != 150 {
			t.Fatal("charges", total)
		}
		restricted := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{team}})
		if list := must(e.Incidents(restricted, map[string]any{"team_id": team}, false))["items"].([]store.Incident); len(list) != 0 {
			t.Fatal("cross-team history leaked")
		}
	}
	verify()
	p := map[string]any{"action": "preview_split", "id": c.ID, "team_id": team, "revision": c.Revision, "episodes": []any{move}, "title": "Other"}
	checkCost()
	preview := must(e.Incidents(ctx, p, true))
	if len(preview["moving"].([]store.IncidentEpisode)) != 1 {
		t.Fatal(preview)
	}
	p["action"] = "split"
	result := must(e.Incidents(ctx, p, true))
	child := result["child"].(*store.Incident)
	c = result["incident"].(store.Incident)
	if len(c.Episodes) != 2 || child.Events[0].Related != c.ID || c.Events[3].Related != child.ID {
		t.Fatal(result)
	}
	if _, err := e.Incidents(ctx, p, true); err == nil {
		t.Fatal("stale revision accepted")
	}
	for _, action := range []string{"declare", "comment", "mitigate", "restore", "close"} {
		p["action"], p["comment"], p["revision"] = action, "ops", c.Revision
		c = must(e.Incidents(ctx, p, true))["incident"].(store.Incident)
	}
	checkCost()
	verify()
	if c.Status != "closed" {
		t.Fatal(c)
	}
	foreign := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{"other"}})
	if _, err := e.Incidents(foreign, p, false); err == nil {
		t.Fatal("foreign incident visible")
	}
	list := must(e.Incidents(ctx, map[string]any{"team_id": team}, false))["items"].([]store.Incident)
	if len(list) != 2 {
		t.Fatal(list)
	}
	// Rebuilding two related reviews must respect the split and retain the
	// full access boundary even for the case that lost its foreign episode.
	restricted := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, ID: "peer", Role: authz.RoleResponder, TeamScoped: true, TeamIDs: []string{team}})
	for _, item := range list {
		req := map[string]any{"team_id": team, "id": item.ID, "revision": item.Revision, "review_revision": 0, "action": "review_draft", "notes": "private"}
		r := must(e.Incidents(ctx, req, true))["review"].(store.IncidentReview)
		linked := 0
		for _, entry := range r.Timeline {
			if entry.Episode != "" && !slices.ContainsFunc(item.Episodes, func(ep store.IncidentEpisode) bool { return ep.Episode == entry.Episode }) {
				t.Fatal("cross-case event", entry)
			}
			if entry.Action == "linked" {
				linked++
			}
			if entry.Action == "comment" {
				t.Fatal("private comment in review")
			}
		}
		if linked != len(item.Episodes) {
			t.Fatal(r)
		}
		req["reviews"] = "true"
		if result := must(e.Incidents(restricted, req, false)); len(result["reviews"].([]store.IncidentReview)) != 0 {
			t.Fatal("cross-team review exposed")
		}
		req["review_revision"] = 1
		if _, err := e.Incidents(restricted, req, false); err == nil {
			t.Fatal("foreign export")
		}
		if _, err := e.Incidents(restricted, req, true); err == nil {
			t.Fatal("foreign edit")
		}
	}

}

func TestOneSignalAcrossSuccessiveGroups(t *testing.T) {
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
	src := must(e.CreateIntegration(ctx, map[string]any{"name": "Checkout", "team_id": team}))
	must(e.SaveBusinessImpact(ctx, map[string]any{"name": "Checkout", "team_id": team, "rate": 6000, "off_rate": 0, "start": 0, "end": 0, "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC", "rules": []any{map[string]any{"integration_id": src["id"], "labels": map[string]string{"service": "api"}, "percent": 100}}}, false))
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	fire := func() string {
		return must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down", "fingerprint": "same", "starts_at": start.Format(time.RFC3339), "labels": map[string]any{"service": "api"}}))["group"].(map[string]any)["id"].(string)
	}
	first := fire()
	must(e.ResolveGroup(ctx, first))
	second := fire()
	if first == second {
		t.Fatal("expected a new operational group")
	}
	must(e.AcknowledgeGroup(ctx, second))
	for _, id := range []string{"", first, second} {
		r := must(e.BusinessImpact(ctx, start.Format(time.RFC3339), "", team, id))
		rows := r["rows"].([]impact.Row)
		if len(rows) != 1 || len(rows[0].Groups) != 2 || !slices.Contains(rows[0].Groups, first) || !slices.Contains(rows[0].Groups, second) {
			t.Errorf("group filter %q lost links: %+v", id, rows)
			continue
		}
		if e.AnalyticsSupported() && rows[0].Analysis.FirstACK == nil {
			t.Error("lost ACK on second group")
		}
		if got := r["total"].(int64); got < 360000 || got > 362000 {
			t.Errorf("incorrect total %d", got)
		}
	}
}
