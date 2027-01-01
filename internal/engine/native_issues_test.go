package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type trackerTransport func(*http.Request) (*http.Response, error)

func (f trackerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTrackerCreateIssue(t *testing.T) {
	for _, tc := range []struct {
		kind, project, path, authHeader, auth, response, id string
	}{
		{"jira", "OPS", "/rest/api/3/issue", "Authorization", "Basic YTpi", `{"key":"OPS-1"}`, "OPS-1"},
		{"gitlab", "ops/infra", "/api/v4/projects/ops%2Finfra/issues", "PRIVATE-TOKEN", "a:b", `{"id":44,"iid":2}`, "2"},
		{"yandex_tracker", "OPS", "/v3/issues", "Authorization", "OAuth a:b", `{"key":"OPS-3"}`, "OPS-3"},
		{"youtrack", "0-4", "/api/issues?fields=idReadable", "Authorization", "Bearer a:b", `{"idReadable":"OPS-4"}`, "OPS-4"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			e := deliveryEngine(newMemStore())
			t.Setenv("TRACKER_TOKEN", "a:b")
			step, err := e.sanitizeStep(t.Context(), map[string]any{"kind": StepCreateIssue, "tracker_type": tc.kind, "url": "https://tracker.example/root/", "token_env": "TRACKER_TOKEN", "project": tc.project, "yandex_org_id": "42", "jira_issue_type": "Incident"}, 0)
			if err != nil {
				t.Fatal(err)
			}
			step["subject"], step["body"] = "Outage", "Investigate"
			step["alert_group_id"], step["episode_id"] = "grp", "ep"
			e.deliveryCfg.HTTPClient.Transport = trackerTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != "POST" || req.URL.String() != "https://tracker.example/root"+tc.path || req.Header.Get(tc.authHeader) != tc.auth || req.Header.Get("Content-Type") != "application/json" {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				}
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				switch tc.kind {
				case "jira":
					fields := body["fields"].(map[string]any)
					desc := fields["description"].(map[string]any)
					if fields["summary"] != "Outage" || fields["project"].(map[string]any)["key"] != "OPS" || fields["issuetype"].(map[string]any)["name"] != "Incident" || desc["type"] != "doc" || !strings.Contains(fmt.Sprint(desc["content"]), "Investigate") {
						t.Fatal(body)
					}
				case "gitlab":
					if body["title"] != "Outage" || body["description"] != "Investigate" {
						t.Fatal(body)
					}
				case "yandex_tracker":
					if body["unique"] != nativeIssueKey("grp", "ep", step) || body["queue"] != "OPS" || body["summary"] != "Outage" || body["description"] != "Investigate" || req.Header.Get("X-Org-ID") != "42" {
						t.Fatal(body)
					}
				case "youtrack":
					if body["project"].(map[string]any)["id"] != "0-4" || body["summary"] != "Outage" || body["description"] != "Investigate" {
						t.Fatal(body)
					}
				}
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})
			out := e.deliverIssue(context.Background(), step)
			if out.Status != deliveryDelivered || out.Code != 201 || out.Response != tc.id {
				t.Fatal(out)
			}
		})
	}
}

func TestTrackerErrors(t *testing.T) {
	e := deliveryEngine(newMemStore())
	p := map[string]any{"kind": StepCreateIssue, "url": "https://tracker.example", "tracker_type": "gitlab", "project": "42", "token_env": "TRACKER_TOKEN"}
	t.Setenv("TRACKER_TOKEN", "")
	calls := 0
	code := 201
	e.deliveryCfg.HTTPClient.Transport = trackerTransport(func(*http.Request) (*http.Response, error) {
		calls++
		if code == 0 {
			return nil, fmt.Errorf("response lost")
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Retry-After": {"10"}, "Location": {"https://other.example"}}, Body: io.NopCloser(strings.NewReader(`{"error":"private"}`))}, nil
	})
	if out := e.deliverIssue(t.Context(), p); out.Status != deliverySkipped || calls != 0 {
		t.Fatal(out)
	}
	t.Setenv("TRACKER_TOKEN", "secret")
	for _, status := range []int{201, 302, 400, 500, 0, 429} {
		code = status
		calls = 0
		out := e.deliverIssue(t.Context(), p)
		if calls != 1 || out.Status != deliveryFailed || strings.Contains(fmt.Sprint(out), "private") {
			t.Fatal(out)
		}
		n := model.WrapNotification(makeNotification("i", model.NotificationDeliveryScheduled, "issue", "https://tracker.example", p))
		e.applyOutcome(n, out, "2027-01-02T00:00:00Z")
		if status == 429 {
			if n.Status() != model.NotificationRetryScheduled || out.RetryAfter != 10*time.Second {
				t.Fatal(out)
			}
		} else if n.Status() != model.NotificationFailed {
			t.Fatal(out)
		}
	}
	for _, change := range []map[string]any{{"project": ""}, {"project": ".."}, {"url": "http://tracker.example"}, {"url": "https://tracker.example/?token=x"}, {"tracker_type": "yandex_tracker"}, {"tracker_type": "yandex_tracker", "yandex_org_id": "1", "yandex_cloud_org_id": "2"}, {"token_env": ""}} {
		raw := copyMap(p)
		for k, v := range change {
			raw[k] = v
		}
		if _, err := e.sanitizeStep(t.Context(), raw, 0); err == nil {
			t.Errorf("accepted %v", change)
		}
	}
}

func TestTrackerNotificationScope(t *testing.T) {
	e := deliveryEngine(newMemStore())
	state := store.NewState()
	g := model.WrapAlertGroup(map[string]any{"id": "grp_1", "episode_id": "ep_1", "title": "Outage"})
	t.Setenv("TRACKER_TOKEN", "private")
	step := map[string]any{"tracker_type": "yandex_tracker", "project": "OPS", "url": "https://api.tracker.yandex.net", "yandex_cloud_org_id": "hub", "token_env": "TRACKER_TOKEN"}
	schedule := func() { e.executeCreateIssue(state, g, step, "2027-01-02T00:00:00Z") }
	schedule()
	schedule()
	if len(state.Notifications) != 1 {
		t.Fatalf("scheduled %d notifications", len(state.Notifications))
	}
	for _, raw := range state.Notifications {
		p := raw.(model.Notification).Payload()
		if p["yandex_cloud_org_id"] != "hub" || p["token_env"] != "TRACKER_TOKEN" || strings.Contains(fmt.Sprint(p), "private") {
			t.Fatal(p)
		}
	}
	step["project"] = "DB"
	schedule()
	g.StartEpisode()
	schedule()
	if len(state.Notifications) != 3 {
		t.Fatalf("scheduled %d notifications", len(state.Notifications))
	}
}
