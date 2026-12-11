package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
)

type gateStore struct {
	*memStore
	gateMu sync.Mutex
	until  map[string]time.Time
	fail   bool
}

func (s *gateStore) AcquireDeliveryPermit(_ context.Context, key string, _ int) (time.Time, error) {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	if s.fail {
		return time.Time{}, errors.New("database unavailable")
	}
	if at := s.until[key]; at.After(time.Now()) {
		return at, nil
	}
	return time.Time{}, nil
}
func (s *gateStore) ExtendDeliveryCooldown(_ context.Context, key string, d time.Duration) error {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	next := time.Now().Add(d)
	if next.After(s.until[key]) {
		s.until[key] = next
	}
	return nil
}

func TestTelegramCooldownDefersBothQueuesAcrossWorkers(t *testing.T) {
	s := &gateStore{memStore: newMemStore(), until: map[string]time.Time{}}
	var calls atomic.Int32
	client := &http.Client{Transport: diagnosticTransport(func(*http.Request) (*http.Response, error) {
		code, body := 200, `{"ok":true}`
		if calls.Add(1) == 1 {
			code, body = 429, `{"parameters":{"retry_after":3600}}`
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	one, two := deliveryEngine(s.memStore), deliveryEngine(s.memStore)
	for i, e := range []*Engine{one, two} {
		e.store = s
		e.workerID = []string{"one", "two"}[i]
		e.deliveryCfg.TelegramToken = "123:private"
		e.deliveryCfg.HTTPClient = client
	}
	ctx := context.Background()
	s.seed("notifications", makeNotification("first", model.NotificationDeliveryScheduled, "telegram", "chat", map[string]any{}))
	if _, err := one.ProcessNotificationDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	s.seed("notifications", makeNotification("queued", model.NotificationDeliveryScheduled, "telegram", "other-chat", map[string]any{}))
	s.seed("notifications", makeNotification("log", model.NotificationDeliveryScheduled, "log", "", map[string]any{}))
	retry := makeNotification("retry", model.NotificationRetryScheduled, "telegram", "third-chat", map[string]any{})
	retry["next_retry_at"] = "2020-01-01T00:00:00Z"
	retry["retry_count"] = 1
	s.seed("notifications", retry)
	if _, err := two.ProcessNotificationDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := two.ProcessNotificationRetries(ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("cooldown bypass: %d calls", calls.Load())
	}
	if s.count("notification_delivery_attempts") != 2 {
		t.Fatal("deferred work created attempts")
	}
	if s.row("notifications", "log")["status"] != model.NotificationDelivered {
		t.Fatal("other channel blocked")
	}
	for _, id := range []string{"queued", "retry"} {
		row := s.row("notifications", id)
		want := 0.0
		if id == "retry" {
			want = 1
		}
		if numField(row, "retry_count") != want || row["claimed_by"] != nil {
			t.Fatalf("claim/budget not preserved: %v", row)
		}
		at, err := time.Parse(time.RFC3339Nano, row["next_retry_at"].(string))
		if err != nil || !at.After(time.Now()) {
			t.Fatal("no future queue time", row)
		}
	}
	// Another cycle must not reclaim a deferred first delivery.
	if _, err := two.ProcessNotificationDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("deferred delivery reclaimed")
	}
	s.gateMu.Lock()
	s.until = map[string]time.Time{}
	s.gateMu.Unlock()
	for _, id := range []string{"queued", "retry"} {
		row := s.row("notifications", id)
		row["next_retry_at"] = "2020-01-01T00:00:00Z"
		s.seed("notifications", row)
	}
	if _, err := two.ProcessNotificationDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := two.ProcessNotificationRetries(ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("work did not resume: %d", calls.Load())
	}
	for _, id := range []string{"queued", "retry"} {
		if s.row("notifications", id)["status"] != model.NotificationDelivered {
			t.Fatal("not delivered", id)
		}
	}
	if strings.Contains(telegramBucketKey("123:private"), "private") {
		t.Fatal("credential in bucket key")
	}
	if telegramBucketKey("first") == telegramBucketKey("second") {
		t.Fatal("bots share key")
	}
}

func TestTelegramGateFailureDoesNotSpendAttempts(t *testing.T) {
	s := &gateStore{memStore: newMemStore(), fail: true}
	e := deliveryEngine(s.memStore)
	e.store = s
	e.deliveryCfg.TelegramToken = "fake"
	e.deliveryCfg.HTTPClient = &http.Client{Transport: diagnosticTransport(func(*http.Request) (*http.Response, error) {
		t.Error("provider called while gate unavailable")
		return nil, errors.New("unexpected")
	})}
	s.seed("notifications", makeNotification("queued", model.NotificationDeliveryScheduled, "telegram", "chat", map[string]any{}))
	if _, err := e.ProcessNotificationDeliveries(context.Background()); err != nil {
		t.Fatal(err)
	}
	row := s.row("notifications", "queued")
	if row["status"] != model.NotificationDeliveryScheduled || numField(row, "retry_count") != 0 || s.count("notification_delivery_attempts") != 0 {
		t.Fatal(row)
	}
}

func TestTelegramRateConfiguration(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int
	}{{"", 0}, {"0", 0}, {"20", 20}, {"1000", 1000}, {"-1", 1}, {"1001", 1}, {"NaN", 1}} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Setenv("NXS_ANOMALY_TELEGRAM_RATE_PER_SECOND", tc.raw)
			if got := DeliveryConfigFromEnv().TelegramRatePerSecond; got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
}
