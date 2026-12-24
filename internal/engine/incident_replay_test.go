package engine

import "testing"

func TestIncidentReplayAndRollback(t *testing.T) {
	integration := map[string]any{"team_id": "ops"}
	save := func(rule map[string]any, restore string) error {
		svc := map[string]any{"name": "Checkout", "criticality": "P1", "incident_rule": rule, "restore_rule_version": restore}
		return setTechnicalService(integration, map[string]any{"technical_service": svc})
	}
	current := func() map[string]any {
		return integration["technical_service"].(map[string]any)["incident_rule"].(map[string]any)
	}
	rule := map[string]any{"mode": "draft", "after_seconds": 60, "attach_if_unique": true, "suggest_category": "warning", "declare_for_team_id": "ops"}
	if save(rule, "") == nil {
		t.Fatal("skipped draft stage")
	}
	delete(rule, "declare_for_team_id")
	if err := save(rule, ""); err != nil {
		t.Fatal(err)
	}
	v := current()["version"].(string)
	rule["declare_for_team_id"] = "other"
	if save(rule, "") == nil {
		t.Fatal("foreign declaration")
	}
	rule["declare_for_team_id"] = "ops"
	if err := save(rule, ""); err != nil {
		t.Fatal(err)
	}
	cases := []map[string]any{{"open_seconds": 50}, {"open_seconds": 70, "cancelled": true}, {"open_seconds": 100, "manual_category": "warning"}, {"open_seconds": 100, "candidates": 2}, {"open_seconds": 100, "candidates": 1, "manual_category": "action"}}
	result, err := replayIncidentRule(current(), cases)
	if err != nil || result["declare"] != 1 || result["attach"] != 1 || result["skipped"] != 2 || result["reviewed"] != 2 || result["matched"] != 1 || result["manual_choice"] != 1 {
		t.Fatal(result, err)
	}
	cases[0]["user_id"] = "sensitive"
	if _, err := replayIncidentRule(current(), cases); err == nil {
		t.Fatal("unapproved replay fields")
	}
	if err := save(nil, v); err != nil || current()["version"] == v || current()["declare_for_team_id"] != nil {
		t.Fatal("rollback must invalidate old jobs", err, current())
	}
}
