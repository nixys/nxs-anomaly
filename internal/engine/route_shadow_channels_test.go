package engine

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/model"
)

// Exercise the actual delivery queue. The transport is in-process and no
// message or credential leaves the test.
func TestShadowChannelParity(t *testing.T) {
	for _, tc := range []struct{ channel, target string }{
		{"telegram", "42"}, {"webhook", "https://hook.example.org/test"}, {"slack", "https://slack.example.org/test"}, {"mattermost", "https://mm.example.org/test"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			run := func(shadow bool) []string {
				var result []string
				for _, n := range shadowDeliveries(t, tc.channel, tc.target, shadow) {
					result = append(result, n.Channel()+"/"+n.Target()+"/"+n.UserID())
				}
				slices.Sort(result)
				return result
			}
			if !slices.Equal(run(false), run(true)) {
				t.Fatal("shadow altered live deliveries")
			}
		})
	}
}

func shadowDeliveries(t *testing.T, channel, target string, shadow bool) []model.Notification {
	t.Helper()
	m := ingestStore()
	m.data["users"]["usr-1"]["notification_targets"] = []any{map[string]any{"type": channel, "target": target}}
	m.seed("escalation_chains", map[string]any{"id": "alternate", "steps": []any{map[string]any{"kind": StepResolve}}})
	e := deliveryEngine(m)
	sink := &shadowSink{}
	e.SetMetricsSink(sink)
	if shadow {
		e.shadow = &routeShadow{integration: "int-1", candidate: "alternate", every: 10}
	}
	var calls atomic.Int32
	e.deliveryCfg.TelegramToken = "test"
	e.deliveryCfg.HTTPClient = &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}
	for i := range 10 {
		ingestOne(t, e, fmt.Sprint(i))
	}
	if shadow {
		waitShadow(t, e.shadow)
		if sink.changed.Load() != 1 {
			t.Fatal("missing shadow observation")
		}
	}
	if _, err := e.ProcessNotificationDeliveries(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []model.Notification
	for _, row := range m.data["notifications"] {
		n := model.WrapNotification(row)
		if n.Channel() != channel || n.Target() != target || n.UserID() != "usr-1" || n.Status() != model.NotificationDelivered {
			t.Fatalf("unexpected %s %s", n.Channel(), n.Status())
		}
		got = append(got, n)
	}
	if len(got) != 10 || calls.Load() != 10 {
		t.Fatalf("got %d notifications and %d provider calls", len(got), calls.Load())
	}

	return got
}
