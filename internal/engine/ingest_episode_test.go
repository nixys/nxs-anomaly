package engine

import "testing"

func TestAlertRetainsEpisodeAcrossReopen(t *testing.T) {
	ms := ingestStore()
	src := ms.data["integrations"]["int-1"]
	src["team_id"] = "ops"
	rule := map[string]any{"version": "v1", "after_seconds": 10}
	src["technical_service"] = map[string]any{"incident_rule": rule}
	e := crudEngine(ms)
	e.reopenAckedOnNewAlert = true
	first := ingestOne(t, e, "disk")
	group := first["id"].(string)
	a := first["episode_id"].(string)
	if _, err := e.AcknowledgeGroup(adminCtx(), group); err != nil {
		t.Fatal(err)
	}
	rule["version"] = "v2"
	second := ingestOne(t, e, "disk")
	b := second["episode_id"].(string)
	if second["id"] != group || a == b || a == "" || b == "" {
		t.Fatal(first, second)
	}
	job, _ := second["incident_job"].(map[string]any)
	if job["key"] != group+"/"+b+"/v2" || job["due_at"] == nil {
		t.Errorf("new episode missing its own rule: %v", job)
	}
	counts := map[any]int{}
	for _, alert := range ms.data["alerts"] {
		if alert["alert_group_id"] != group || alert["route_id"] != "r1" {
			t.Fatal(alert)
		}
		counts[alert["episode_id"]]++
	}
	if counts[a] != 1 || counts[b] != 1 {
		t.Fatal(counts)
	}
	res, err := e.IngestAlert(adminCtx(), "key-1", map[string]any{"labels": map[string]any{"alertname": "disk"}, "status": "resolved", "title": "disk"})
	if err != nil {
		t.Fatal(err)
	}
	alert := res["alert"].(map[string]any)
	if alert["episode_id"] != b || alert["alert_group_id"] != group {
		t.Fatal(alert)
	}
}
