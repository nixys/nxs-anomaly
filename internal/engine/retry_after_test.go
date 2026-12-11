package engine

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
)

func TestTelegramOutcomePreservesProviderDiagnosticsAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		code         int
		body         string
		wait         time.Duration
	}{
		{"body", "", 429, `{"ok":false,"parameters":{"retry_after":120}}`, 120 * time.Second},
		{"header", "180", 429, `{"ok":false,"parameters":{"retry_after":120}}`, 180 * time.Second},
		{"server error", "", 503, `{"ok":false}`, 0},
		{"accepted", "", 200, `{"ok":true}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.code, Header: http.Header{"Retry-After": []string{tc.header}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			e := honestyEngine(newMemStore(), DeliveryConfig{HTTPClient: client, TelegramToken: "123:fake", MaxRetries: 3, RetryDelays: []int{1}})
			res := e.sendTelegramOutcome(context.Background(), "chat", "hello", "g1", telegramShiftOptions{})
			if res.Code != tc.code || res.RetryAfter != tc.wait || res.Response != tc.body || res.ProviderStatus != "telegram_sendMessage" {
				t.Fatalf("lost Telegram outcome: %+v", res)
			}
			n := model.WrapNotification(map[string]any{"id": "n1", "channel": "telegram"})
			e.applyOutcome(n, res, "2026-12-08T00:00:00Z")
			if tc.code == 200 {
				if n.Status() != model.NotificationDelivered {
					t.Fatal(n.Raw())
				}
			} else {
				wait := tc.wait
				if wait == 0 {
					wait = time.Minute
				}
				want := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC).Add(wait)
				got, err := time.Parse(time.RFC3339, n.Raw()["next_retry_at"].(string))
				if err != nil || !got.Equal(want) {
					t.Fatalf("retry at %v, want %v: %v", got, want, err)
				}
			}
		})
	}
}

// A provider that answers 429 named a time. Retrying before it is a request
// guaranteed to be refused, and it arrives precisely during the burst that
// caused the limit — so ignoring it turns a rate limit into a queue of refusals.

func TestHTTPOutcomeReadsRetryAfterHeader(t *testing.T) {
	res := httpOutcome("http_post", 429, "", "", "30")

	if res.Status != deliveryFailed {
		t.Fatalf("status = %q, want failed", res.Status)
	}
	if res.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter = %s, want 30s", res.RetryAfter)
	}
}

// Telegram answers 429 with the wait inside the body and does not always send
// the header, so the body is read when the header says nothing.
func TestHTTPOutcomeReadsTelegramRetryAfterBody(t *testing.T) {
	body := `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":12}}`

	res := httpOutcome("http_post", 429, body, "", "")

	if res.RetryAfter != 12*time.Second {
		t.Errorf("RetryAfter = %s, want 12s from the body", res.RetryAfter)
	}
}

// The header is what a proxy in between would also honour, so it wins.
func TestRetryAfterHeaderWinsOverBody(t *testing.T) {
	body := `{"parameters":{"retry_after":12}}`

	if got := parseRetryAfter("30", body); got != 30*time.Second {
		t.Errorf("RetryAfter = %s, want the header's 30s", got)
	}
}

func TestRetryAfterIsCapped(t *testing.T) {
	if got := parseRetryAfter("99999", ""); got != maxRetryAfter {
		t.Errorf("RetryAfter = %s, want it capped at %s", got, maxRetryAfter)
	}
	if got := parseRetryAfter("9223372036854775807", ""); got != maxRetryAfter {
		t.Fatalf("overflowing header: %v", got)
	}
	if got := parseRetryAfter("", `{"parameters":{"retry_after":9223372036854775807}}`); got != maxRetryAfter {
		t.Fatalf("overflowing body: %v", got)
	}
}

func TestRetryAfterIgnoresNonsense(t *testing.T) {
	for _, header := range []string{"", "soon", "-5", "0"} {
		if got := parseRetryAfter(header, "not json"); got != 0 {
			t.Errorf("parseRetryAfter(%q) = %s, want 0 so the configured backoff applies", header, got)
		}
	}
}

// Anything other than 429 keeps the configured backoff: a 500 with a stray
// Retry-After is not a rate limit, and treating it as one would let a broken
// provider dictate this service's schedule.
func TestRetryAfterOnlyAppliesTo429(t *testing.T) {
	res := httpOutcome("http_post", 503, "", "", "30")

	if res.RetryAfter != 0 {
		t.Errorf("RetryAfter = %s on a 503, want the ordinary backoff", res.RetryAfter)
	}
}
