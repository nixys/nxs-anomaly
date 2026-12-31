package engine

import (
	"context"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/storetest"
	"strings"
	"testing"
	"time"
)

func TestCallTicket(t *testing.T) {
	t.Setenv("NXS_ANOMALY_DTMF_SECRET", strings.Repeat("a", 32))
	s := storetest.New()
	e := &Engine{store: s}
	n := model.NewNotification("g", "int", "usr", "call", "123", "page", "2026-01-01T00:00:00Z", "key")
	n.SetAnalyticsContext("ep", "t")
	s.Seed("notifications", n.Raw())
	ticket := callTicket(n, time.Now())
	ctx := context.Background()
	if got, ok := e.CallRecipient(ctx, ticket); !ok || got.UserID() != "usr" {
		t.Fatal("valid ticket rejected")
	}
	for _, bad := range []string{"", ticket + "x", callTicket(n, time.Now().Add(-2*time.Minute))} {
		if _, ok := e.CallRecipient(ctx, bad); ok {
			t.Fatal("invalid ticket accepted")
		}
	}
	s.Seed("alert_groups", map[string]any{"id": "g", "status": "open", "episode_id": "ep", "integration_id": "int"})
	if _, err := e.AcknowledgeCall(ctx, n, ticket); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AcknowledgeCall(ctx, n, ticket); err == nil {
		t.Fatal("duplicate ACK")
	}
}

func TestCallTicketDoesNotAuthorizeLaterEpisode(t *testing.T) {
	t.Setenv("NXS_ANOMALY_DTMF_SECRET", strings.Repeat("a", 32))
	s := storetest.New()
	e := &Engine{store: s}
	n := model.NewNotification("g", "int", "usr", "call", "123", "page", "2026-01-01T00:00:00Z", "key")
	n.SetAnalyticsContext("old", "t")
	s.Seed("notifications", n.Raw())
	s.Seed("alert_groups", map[string]any{"id": "g", "status": "open", "episode_id": "new", "integration_id": "int"})
	if _, err := e.AcknowledgeCall(context.Background(), n, callTicket(n, time.Now())); err == nil {
		t.Fatal("stale ticket accepted")
	}
}
