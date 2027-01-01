package engine

import (
	"context"
	"encoding/json"
	"github.com/nixys/nxs-anomaly/internal/model"
	"io"
	"net/http"
	"strings"
	"testing"
)

type maxTransport func(*http.Request) (*http.Response, error)

func (f maxTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestMaxButtons(t *testing.T) {
	c := &http.Client{Transport: maxTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "platform-api2.max.ru" || req.URL.Query().Get("user_id") != "123" || req.Header.Get("Authorization") != "secret" {
			t.Fatal("request")
		}
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(body)
		for _, label := range []string{"✅ ACK", "🟢 Resolve", "🔕 Silence 30 min", "🔔 Resume"} {
			if strings.Count(string(b), label) != 1 {
				t.Fatal(label)
			}
		}
		for _, cmd := range []string{"ack", "resolve", "silence", "unsilence"} {
			if !strings.Contains(string(b), cmd+":grp_1:epd_1:usr_1") {
				t.Fatal(string(b))
			}
		}
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("private provider response"))}, nil
	})}
	out := sendMax(context.Background(), c, "secret", "123", "usr_1", "alert", "grp_1", "epd_1", maxOptions{})
	if out.Status != deliveryFailed || strings.Contains(out.Err, "private") {
		t.Fatal(out)
	}
	if v := sendMax(t.Context(), c, "", "123", "usr_1", "test", "", "", maxOptions{}); v.Status != deliverySkipped {
		t.Fatal(v)
	}
}

func TestMaxFailureDoesNotBlockOtherChannels(t *testing.T) {
	s := newMemStore()
	e := deliveryEngine(s)
	s.seed("users", map[string]any{"id": "u1", "max_id": "10001"})
	e.deliveryCfg.MaxToken = "test"
	e.deliveryCfg.HTTPClient.Transport = maxTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	s.seed("notifications", makeNotification("max", model.NotificationDeliveryScheduled, "max", "10001", map[string]any{"title": "Down"}))
	s.seed("notifications", makeNotification("log", model.NotificationDeliveryScheduled, "log", "", map[string]any{"title": "Down"}))
	if _, err := e.ProcessNotificationDeliveries(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.row("notifications", "max")["status"] != model.NotificationRetryScheduled || s.row("notifications", "log")["status"] != model.NotificationDelivered {
		t.Fatal("channel isolation")
	}
	if out := e.deliverMax(t.Context(), "u1", "999", "", nil); out.Status != deliverySkipped {
		t.Fatal(out)
	}
}
