// Package webhooksource delivers a persisted event to the ingest endpoint.
package webhooksource

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Send retries the same bytes until accepted, a permanent error or cancellation.
// The caller owns the durable record and removes it only after success.
func Send(ctx context.Context, client *http.Client, endpoint string, event []byte) ([]byte, error) {
	var ids struct {
		Event string `json:"nxs_event_id"`
		Group string `json:"dedupe_key"`
	}
	if json.Unmarshal(event, &ids) != nil || strings.TrimSpace(ids.Event) == "" || len(ids.Event) > 256 || strings.TrimSpace(ids.Group) == "" {
		return nil, fmt.Errorf("expected a single webhook event with nxs_event_id and dedupe_key")
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for backoff := time.Second; ; backoff = min(2*backoff, time.Minute) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(event))
		if err != nil {
			return nil, fmt.Errorf("invalid webhook URL")
		}
		req.Header.Set("Content-Type", "application/json")
		delay := backoff
		resp, err := c.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusAccepted {
				return body, nil
			}
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode < 500 {
				return nil, fmt.Errorf("webhook rejected event (HTTP %d)", resp.StatusCode)
			}
			delay = max(delay, retryAfter(resp.Header.Get("Retry-After"), time.Now()))
		}
		jitter, err := rand.Int(rand.Reader, big.NewInt(int64(500*time.Millisecond)))
		if err != nil {
			return nil, fmt.Errorf("generate retry jitter: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay + time.Duration(jitter.Int64())):
		}
	}
}

func retryAfter(raw string, now time.Time) time.Duration {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseUint(raw, 10, 32); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}
