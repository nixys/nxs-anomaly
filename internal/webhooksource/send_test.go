package webhooksource

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const event = `{"nxs_event_id":"evt-1","dedupe_key":"group","status":"firing"}`

func TestRetryAfterPreservesEvent(t *testing.T) {
	var attempts int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != event || r.Header.Get("Content-Type") != "application/json" {
			t.Error("event changed")
		}
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(202)
		_, _ = io.WriteString(w, `{"result":"duplicate"}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	start := time.Now()
	body, err := Send(ctx, srv.Client(), srv.URL, []byte(event))
	srv.Close()
	if err != nil || attempts != 2 || time.Since(start) < 2*time.Second || string(body) != `{"result":"duplicate"}` {
		t.Fatalf("attempts=%d err=%v response=%s", attempts, err, body)
	}
}

func TestPermanentFailureAndCancellation(t *testing.T) {
	for _, code := range []int{302, 400, 401, 429, 503} {
		ctx, cancel := context.WithCancel(t.Context())
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/other")
			w.WriteHeader(code)
			if code == 429 || code == 503 {
				cancel()
			}
		}))
		_, err := Send(ctx, srv.Client(), srv.URL, []byte(event))
		srv.Close()
		cancel()
		if err == nil {
			t.Errorf("accepted HTTP %d", code)
		}
	}
}

func TestRetryAfterDateAndInvalidEvents(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	if retryAfter(now.Add(20*time.Second).Format(http.TimeFormat), now) != 20*time.Second {
		t.Fatal("HTTP date ignored")
	}
	for _, s := range []string{"{}", `{"dedupe_key":"x"}`, `{"nxs_event_id":"a"}`} {
		if _, err := Send(t.Context(), http.DefaultClient, "https://invalid.invalid", []byte(s)); err == nil {
			t.Error("accepted invalid event")
		}
	}
}
