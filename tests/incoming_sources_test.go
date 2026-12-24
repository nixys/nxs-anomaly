package tests

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func postSource(t *testing.T, url, body string, want int) string {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatal(err, res.StatusCode, string(raw))
	}
	return string(raw)
}

func TestIncomingSlack(t *testing.T) {
	hs, e, st := liveIngestServer(t, t.Context())
	key := liveIntegration(t, e, "Slack", []any{map[string]any{"kind": "WAIT", "delay_minutes": 10}, map[string]any{"kind": "RESOLVE"}})
	path := hs.URL + "/integrations/v1/slack/" + key
	for _, body := range []string{`{"text":"Disk","client_msg_id":"1"}`, `{"attachments":[{"title":"CPU","text":"Hot"}],"nxs_event_id":"2"}`, `{"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"Pods"}}],"nxs_event_id":"3"}`} {
		for range 2 {
			if s := postSource(t, path, body, 200); s != "ok" {
				t.Fatal(s)
			}
		}
	}
	postSource(t, path, `{"blocks":[]}`, 400)
	alerts, err := st.ListCollection(t.Context(), "alerts")
	if err != nil || len(alerts) != 3 {
		t.Fatal(err, alerts)
	}
	for _, a := range alerts {
		if a["labels"].(map[string]any)["source"] != "slack" || a["title"] == "" || strings.Contains(a["message"].(string), key) {
			t.Fatal(a)
		}
	}
}

func TestIncomingMonium(t *testing.T) {
	hs, e, st := liveIngestServer(t, t.Context())
	key := liveIntegration(t, e, "Monium", []any{map[string]any{"kind": "WAIT", "delay_minutes": 10}, map[string]any{"kind": "RESOLVE"}})
	path := hs.URL + "/integrations/v1/monium/" + key
	send := func(host, status, id string) {
		t.Helper()
		postSource(t, path, `{"alertId":"latency","alertName":"Slow","alertStatus":"`+status+`","labels":{"host":"`+host+`","service":"api"},"annotations":{"description":"slow"},"nxs_event_id":"`+id+`"}`, 202)
	}
	for range 2 {
		send("a", "ALARM", "1")
		send("b", "WARN", "2")
	}
	send("a", "OK", "3")
	send("a", "OK", "3")
	send("a", "ALARM", "1")
	groups, err := st.ListCollection(t.Context(), "alert_groups")
	if err != nil || len(groups) != 2 {
		t.Fatal(err, groups)
	}
	open := 0
	for _, g := range groups {
		if g["status"] != "resolved" {
			open++
			if g["labels"].(map[string]any)["host"] != "b" {
				t.Fatal(g)
			}
		}
	}
	if open != 1 {
		t.Fatal(groups)
	}
	send("b", "OK", "4")
	groups, err = st.ListCollection(t.Context(), "alert_groups")
	if err != nil || len(groups) != 2 || groups[0]["status"] != "resolved" || groups[1]["status"] != "resolved" {
		t.Fatal(groups, err)
	}
	postSource(t, path, `{"alertStatus":"OK"}`, 400)
	postSource(t, path, `{"alertId":"x","alertStatus":"UNKNOWN"}`, 400)
	postSource(t, path, `{"alertId":"x","alertStatus":"OK","labels":{"host":123}}`, 400)
	alerts, err := st.ListCollection(t.Context(), "alerts")
	if err != nil || len(alerts) != 4 {
		t.Fatal(err, alerts)
	}
}
