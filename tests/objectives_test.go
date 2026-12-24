package tests

import (
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

func TestObjectiveResponse(t *testing.T) {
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
	src := must(e.CreateIntegration(ctx, map[string]any{"team_id": team, "name": "API"}))
	policy := map[string]any{"target_ppm": 999000, "ack_minutes": 15, "response_minutes": 30, "recovery_minutes": 90, "timezone": "UTC", "days": []int{1, 2, 3, 4, 5, 6, 7}}
	service := map[string]any{"team_id": team, "name": "Checkout", "rate": 0, "off_rate": 0, "start": 0, "end": 0, "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC", "rules": []any{map[string]any{"integration_id": src["id"], "labels": map[string]string{"service": "api"}, "percent": 100}}, "objectives": policy}
	service["id"] = must(e.SaveBusinessImpact(ctx, service, false))["id"]
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	g := must(e.IngestAlert(ctx, src["key"].(string), map[string]any{"title": "Down", "starts_at": start.Format(time.RFC3339), "labels": map[string]any{"service": "api"}}))["group"].(map[string]any)
	must(e.AcknowledgeGroup(ctx, g["id"].(string)))
	must(e.ResolveGroup(ctx, g["id"].(string)))
	report := func() impact.Row { return must(e.BusinessImpact(ctx, "", "", team, ""))["rows"].([]impact.Row)[0] }
	row := report()
	if row.Objectives["response"].Status != "overdue" || row.Objectives["recovery"].Stopped != nil || row.Objectives["ack"].Status != "late" {
		t.Fatal(row)
	}
	policy["response_minutes"] = 5
	must(e.SaveBusinessImpact(ctx, service, false))
	p := map[string]any{"outage_id": row.ID, "responded_at": start.Add(10 * time.Minute).Format(time.RFC3339)}
	foreign := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleManager, TeamScoped: true, TeamIDs: []string{"other"}})
	if _, err := e.RecordCustomerResponse(foreign, p); err == nil {
		t.Fatal("foreign response")
	}
	must(e.RecordCustomerResponse(ctx, p))
	if _, err := e.RecordCustomerResponse(ctx, p); err == nil {
		t.Fatal("replaced first response")
	}
	if clock := report().Objectives["response"]; clock.Status != "met" || clock.Version == "" || clock.Version != row.Objectives["response"].Version {
		t.Fatal(clock)
	}

	query := map[string]any{"from": start, "to": start.Add(30 * time.Minute), "service_id": service["id"]}
	if a := must(e.Availability(ctx, query))["availability"].(impact.Availability); a.Status != "unknown" {
		t.Fatal(a)
	}
	query["complete"] = true
	if a := must(e.Availability(ctx, query))["availability"].(impact.Availability); a.Bad != 1800 || a.SLI != 0 || a.Status != "breached" {
		t.Fatal(a)
	}
	query["good"], query["eligible"] = 990, 1000
	if a := must(e.Availability(ctx, query))["availability"].(impact.Availability); a.Burn != 10 {
		t.Fatal(a)
	}
	if _, err := e.Availability(foreign, query); err == nil {
		t.Fatal("foreign SLI")
	}
}
