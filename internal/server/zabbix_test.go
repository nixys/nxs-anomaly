package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestZabbixLifecycle(t *testing.T) {
	s, st := newTestServer()
	seedIntegration(s)
	h := func(w http.ResponseWriter, r *http.Request) { s.handleSource(w, r, "zabbix", s.eng.IngestZabbix) }
	body := `{"event_id":"123","value":1,"name":"Database","severity":5,"tags":{"project":"test"}}`
	w := ingest(h, body, "k1")
	var result struct {
		Group struct {
			ID, Severity string
			Integration  string `json:"integration_id"`
			Labels       map[string]string
		}
	}
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Group.Severity != "critical" || result.Group.Labels["project"] != "test" {
		t.Fatal(w.Body.String())
	}
	if ingest(h, body, "k1").Code != 202 || st.Count("alerts") != 1 {
		t.Fatal("duplicate")
	}
	t.Setenv("NXS_ANOMALY_ZABBIX_ACK", `{"`+result.Group.Integration+`":{"url":"https://example.test","token":"fake"}}`)
	for range 2 {
		if _, err := s.eng.AcknowledgeGroup(context.Background(), result.Group.ID); err != nil {
			t.Fatal(err)
		}
	}
	if st.Count("notifications") != 1 {
		t.Fatal("ACK count", st.Count("notifications"))
	}
	if ingest(h, `{"event_id":"123","value":0,"severity":5}`, "k1").Code != 202 || st.Row("alert_groups", result.Group.ID)["status"] != "resolved" {
		t.Fatal("recovery")
	}
	if ingest(h, body, "k1").Code != 202 || st.Count("alert_groups") != 1 {
		t.Fatal("late firing")
	}
	if ingest(h, `{"event_id":"-1","value":1,"severity":5}`, "k1").Code != 400 {
		t.Fatal("invalid id")
	}
}
