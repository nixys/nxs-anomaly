package tests

import (
	"errors"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

func TestBusinessImpact(t *testing.T) {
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
	for _, actor := range []authz.Actor{
		{Kind: authz.KindService, Role: authz.RoleAdmin, ID: "anonymous"},
		{Kind: authz.KindUser, Role: authz.RoleAdmin, Mobile: true},
	} {
		blocked := authz.NewContext(ctx, actor)
		if _, err := e.BusinessImpact(blocked, "", "", "", ""); !errors.Is(err, engine.ErrForbidden) || e.CanViewImpact(blocked) {
			t.Fatal("unexpected financial access", actor, err)
		}
	}
	team, err := e.CreateTeam(ctx, map[string]any{"name": "DBA"})
	check(err)
	u, err := e.CreateUser(ctx, map[string]any{"name": "Manager"})
	check(err)
	mgr := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleViewer, ID: u["id"].(string)})
	if _, err = e.BusinessImpact(mgr, "", "", "", ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatal("unassigned viewer", err)
	}
	grant := map[string]any{"team_id": team["id"], "user_id": u["id"], "enabled": true}
	_, err = e.SaveBusinessImpact(ctx, grant, true)
	check(err)
	if _, err = e.SaveBusinessImpact(mgr, grant, true); !errors.Is(err, engine.ErrForbidden) {
		t.Fatal("manager granted access", err)
	}
	if _, err = e.BusinessImpact(mgr, "", "", "another", ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatal("cross team", err)
	}
	a, err := e.CreateIntegration(ctx, map[string]any{"name": "A", "team_id": team["id"]})
	check(err)
	b, err := e.CreateIntegration(ctx, map[string]any{"name": "B", "team_id": team["id"]})
	check(err)
	rule := func(i map[string]any, p int) map[string]any {
		return map[string]any{"integration_id": i["id"], "labels": map[string]string{"service": "db"}, "percent": p}
	}
	service := map[string]any{"team_id": team["id"], "name": "DB", "rate": 50000, "start": 0, "end": 0, "off_rate": 0, "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC", "rules": []any{rule(a, 100), rule(b, 50)}}
	service["thresholds"] = []int64{500000, 100000}
	if !e.AnalyticsSupported() {
		if _, err = e.SaveBusinessImpact(ctx, service, false); err == nil {
			t.Fatal("Community accepted thresholds")
		}
		delete(service, "thresholds")
	}
	created, err := e.SaveBusinessImpact(ctx, service, false)
	check(err)
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	at := func(m int) string { return base.Add(time.Duration(m) * time.Minute).Format(time.RFC3339) }
	send := func(i map[string]any, first, last int) map[string]any {
		payload := map[string]any{"title": "Down", "labels": map[string]any{"service": "db"}, "starts_at": at(first), "status": "firing"}
		if last > 0 {
			payload["ends_at"] = at(last)
			payload["status"] = "resolved"
		}
		res, err := e.IngestAlert(ctx, i["key"].(string), payload)
		check(err)
		return res
	}
	send(a, 0, 0)
	res := send(a, 0, 0)
	send(b, 5, 0)
	service["id"] = created["id"]
	service["rate"] = 80000
	_, err = e.SaveBusinessImpact(ctx, service, false)
	check(err)
	_, err = e.ResolveGroup(ctx, res["group"].(map[string]any)["id"].(string))
	check(err)
	if send(a, 0, 10)["result"] != "resolved_without_group" {
		t.Fatal("expected source recovery after manual resolve")
	}
	send(b, 5, 14)
	_, err = e.CreateMaintenanceWindow(ctx, map[string]any{"team_id": team["id"], "name": "planned", "starts_at": at(1), "ends_at": at(3), "integration_ids": []any{a["id"]}})
	check(err)
	r, err := e.BusinessImpact(mgr, "", "", "", "")
	check(err)
	rows := r["rows"].([]impact.Row)
	if len(rows) != 1 || rows[0].End == nil || rows[0].Cost != 500000 || rows[0].Seconds != 720 {
		t.Fatalf("expected 8 min full + 4 min half: %+v", rows)
	}
	// A delayed, distinct source overlaps the just-closed outage.
	send(b, 20, 0)
	send(a, 0, 0) // replay while a different outage is open
	send(b, 20, 25)
	send(a, 22, 0)
	send(a, 22, 30)
	send(a, 22, 0) // old firing replayed after recovery
	r, err = e.BusinessImpact(mgr, "", "", "", "")
	check(err)
	rows = r["rows"].([]impact.Row)
	if len(rows) != 2 || rows[0].Cost != 720000 || rows[0].End == nil {
		t.Fatalf("expected 2 min half + 8 min full at updated rate: %+v", rows)
	}
	r, err = e.BusinessImpact(mgr, "", "", "", res["group"].(map[string]any)["id"].(string))
	check(err)
	if r["total"] != int64(500000) {
		t.Fatal("group filter", r)
	}
	// Two instances can be grouped under one title. The second keeps
	// the outage open after the first instance has already recovered.
	instance := func(name string, first, last int) {
		p := map[string]any{"title": "Down", "labels": map[string]any{"service": "db", "instance": name}, "starts_at": at(first)}
		if last != 0 {
			p["ends_at"] = at(last)
			p["status"] = "resolved"
		}
		_, err := e.IngestAlert(ctx, a["key"].(string), p)
		check(err)
	}
	instance("one", 35, 0)
	instance("two", 36, 0)
	instance("one", 35, 38)
	instance("two", 36, 45)
	r, err = e.BusinessImpact(mgr, at(35), at(46), "", "")
	check(err)
	if r["total"] != int64(800000) {
		t.Fatal("instance identity lost", r)
	}
	if !e.AnalyticsSupported() {
		if _, present := r["previous"]; present || r["rows"].([]impact.Row)[0].Analysis != nil {
			t.Fatal("Community returned advanced analytics")
		}
	} else {
		r, err = e.BusinessImpact(mgr, at(35), at(50), "", "")
		check(err)
		if r["previous"].(map[string]any)["total"] != int64(720000) {
			t.Fatal(r)
		}
		analysis := r["rows"].([]impact.Row)[0].Analysis
		if analysis.Unacknowledged != 800000 || analysis.Reached != 500000 {
			t.Fatal(analysis)
		}
		active := send(a, 55, 0)
		gid := active["group"].(map[string]any)["id"].(string)
		_, err = e.AcknowledgeGroup(ctx, gid)
		check(err)
		_, err = e.UnacknowledgeGroup(ctx, gid)
		check(err)
		r, err = e.BusinessImpact(mgr, at(55), "", "", gid)
		check(err)
		analysis = r["rows"].([]impact.Row)[0].Analysis
		if analysis.FirstACK == nil || analysis.Before == 0 || analysis.Before+analysis.After != r["total"].(int64) {
			t.Fatalf("first ACK lost: %+v", analysis)
		}
	}
	// The role follows ordinary team scoping, independently of legacy grants.
	finance := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleManager, ID: "finance", TeamScoped: true, TeamIDs: []string{team["id"].(string)}})
	if !e.CanViewImpact(finance) {
		t.Fatal("manager cannot open reports")
	}
	if _, err = e.SaveBusinessImpact(finance, service, false); !errors.Is(err, engine.ErrForbidden) {
		t.Fatal("manager changed service", err)
	}
	other, err := e.CreateTeam(ctx, map[string]any{"name": "Other"})
	check(err)
	if _, err = e.BusinessImpact(finance, "", "", other["id"].(string), ""); !errors.Is(err, engine.ErrForbidden) {
		t.Fatal("manager accessed another team", err)
	}
	if _, err = e.BusinessImpactCurrency(finance, "", "", "", "", "XYZ", ""); err == nil {
		t.Fatal("invalid currency accepted")
	}
	delete(service, "id")
	service["currency"] = "USD"
	usdService, err := e.SaveBusinessImpact(ctx, service, false)
	check(err)
	usdAlert := send(a, 35, 0)["alert"].(map[string]any)
	send(a, 35, 40)
	service["id"], service["currency"] = usdService["id"], "EUR"
	_, err = e.SaveBusinessImpact(ctx, service, false)
	check(err)
	eur, err := e.BusinessImpactCurrency(finance, "", "", "", "", "EUR", "")
	check(err)
	if len(eur["rows"].([]impact.Row)) != 0 {
		t.Fatal("currency edit rewrote history")
	}
	usd, err := e.BusinessImpactCurrency(finance, "", "", "", "", "USD", "")
	check(err)
	if usd["total"] != int64(400000) || len(usd["rows"].([]impact.Row)) != 1 {
		t.Fatalf("USD report: %+v", usd)
	}
	rub, err := e.BusinessImpact(finance, "", "", "", "")
	check(err)
	if rub["currency"] != "RUB" || rub["total"] == int64(0) {
		t.Fatal("legacy ruble history missing")
	}
	received, err := time.Parse(time.RFC3339, usdAlert["received_at"].(string))
	check(err)
	for _, tc := range []struct {
		from, to time.Time
		want     bool
	}{
		{received, received.Add(time.Second), true},
		{received.Add(-time.Second), received, false},
	} {
		page, err := e.ListCollectionPage(finance, "alerts", map[string]any{"from": tc.from.Format(time.RFC3339Nano), "to": tc.to.Format(time.RFC3339Nano)})
		check(err)
		found := false
		for _, item := range page["items"].([]map[string]any) {
			if item["id"] == usdAlert["id"] {
				found = true
			}
		}
		if found != tc.want {
			t.Fatalf("shift boundary %v: %v", tc, page)
		}
	}
	grant["enabled"] = false
	_, err = e.SaveBusinessImpact(ctx, grant, true)
	check(err)
	if e.CanViewImpact(mgr) {
		t.Fatal("revocation ignored")
	}
}

func TestBusinessImpactMixedEnvelope(t *testing.T) {
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	team, err := e.CreateTeam(ctx, map[string]any{"name": "Mixed"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := e.CreateIntegration(ctx, map[string]any{"team_id": team["id"], "name": "Monitoring"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"db", "shop"} {
		_, err = e.SaveBusinessImpact(ctx, map[string]any{
			"name": name, "team_id": team["id"], "enabled": true,
			"rate": 50000, "off_rate": 0, "start": 0, "end": 0, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC",
			"rules": []impact.Rule{{Integration: src["id"].(string), Labels: map[string]string{"service": name}, Percent: 100}},
		}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	at := func(m int) string { return base.Add(time.Duration(m) * time.Minute).Format(time.RFC3339) }
	alert := func(name string, start, end int) any {
		a := map[string]any{"fingerprint": name, "startsAt": at(start), "status": "firing", "labels": map[string]any{"service": name, "env": "prod"}}
		if end > 0 {
			// Only the fingerprint survives recovery.
			a["status"], a["endsAt"], a["labels"] = "resolved", at(end), map[string]any{"service": "changed"}
		}
		return a
	}
	send := func(alerts ...any) {
		t.Helper()
		_, err := e.IngestAlertmanager(ctx, src["key"].(string), map[string]any{"alerts": alerts})
		if err != nil {
			t.Fatal(err)
		}
	}
	send(alert("db", 0, 0))
	send(alert("db", 0, 2), alert("unrelated", 2, 0), alert("shop", 2, 0))
	send(alert("shop", 2, 5), alert("unrelated", 2, 5))
	report, err := e.BusinessImpact(ctx, "", "", team["id"].(string), "")
	if err != nil {
		t.Fatal(err)
	}
	rows := report["rows"].([]impact.Row)
	if len(rows) != 2 || rows[0].End == nil || rows[1].End == nil || rows[0].Cost != 150000 || rows[1].Cost != 100000 {
		t.Fatalf("unexpected mixed envelope losses: %+v", rows)
	}
}
