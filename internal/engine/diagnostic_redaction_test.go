package engine

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
)

const leakedDiagnostic = `Post "https://api.telegram.org/bot12345:TEST-secret/sendMessage": context deadline exceeded`

type diagnosticTransport func(*http.Request) (*http.Response, error)

func (f diagnosticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramTransportErrorDoesNotExposeToken(t *testing.T) {
	called := false
	client := &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		called = true
		if r.URL.Path != "/bot12345:TEST-secret/sendMessage" {
			t.Fatal("redaction changed the outgoing credential")
		}
		return nil, context.DeadlineExceeded
	})}
	res := sendTelegram(context.Background(), client, "123", "test", "12345:TEST-secret", "", telegramShiftOptions{}, "")
	if !called || res.Status != deliveryFailed || !strings.Contains(res.Err, "context deadline exceeded") || strings.Contains(res.Err, "TEST-secret") {
		t.Fatalf("unexpected result: called=%v outcome=%+v", called, res)
	}
}

type diagnosticHistoryStore struct{ *memStore }

func (s diagnosticHistoryStore) QueryHistoryGroups(ctx context.Context, _ map[string]any, _, _ int) ([]map[string]any, int, error) {
	group, err := s.GetItem(ctx, "alert_groups", "g1")
	return []map[string]any{group}, 1, err
}

func TestDeliveryDiagnosticsRedactedBeforePersistence(t *testing.T) {
	for _, detail := range []string{
		leakedDiagnostic,
		`Post "https://user:TEST-secret@hooks.example/path/TEST-secret?signature=TEST-secret": timeout`,
		`Authorization: Bearer TEST-secret`,
		`{"password":"TEST-secret","token":"TEST-secret"}`,
		strings.Repeat("x", maxProviderResponse-10) + leakedDiagnostic,
	} {
		for _, outcome := range []deliveryOutcome{
			failed("telegram_sendMessage", detail, 0, detail),
			skipped("blocked_destination", detail),
		} {
			ms := newMemStore()
			e := honestyEngine(ms, DeliveryConfig{})
			n := model.WrapNotification(map[string]any{"id": "n1", "channel": "telegram"})
			e.applyOutcome(n, outcome, "2026-12-08T00:00:00Z")
			row := deliveryAttemptRow(n, 1, outcome, "", "", time.Second)
			for _, value := range []any{outcome, row, n.Raw()} {
				if strings.Contains(stringify(value), "TEST-secret") {
					t.Fatalf("credential persisted: %#v", value)
				}
			}
		}
	}
}

func TestLegacyDeliveryDiagnosticsRedactedForEveryRole(t *testing.T) {
	ms := newMemStore()
	ms.seed("notifications", map[string]any{
		"id": "n1", "alert_group_id": "g1", "last_error": leakedDiagnostic,
		"channel": "telegram", "status": "failed",
	})
	ms.seed("notification_delivery_attempts", map[string]any{
		"id": "a1", "notification_id": "n1", "error": leakedDiagnostic,
		"provider_response": leakedDiagnostic,
	})
	ms.seed("alert_groups", map[string]any{
		"id": "g1", "status": "open", "created_at": "2026-12-08T00:00:00Z",
		"logs": []any{map[string]any{"type": "delivery_failed", "message": leakedDiagnostic}},
	})
	e := &Engine{store: diagnosticHistoryStore{ms}}
	for _, role := range []authz.Role{authz.RoleViewer, authz.RoleResponder, authz.RoleEditor, authz.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			ctx := actorCtx(role)
			check := func(value any, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				s := stringify(value)
				if strings.Contains(s, "TEST-secret") || !strings.Contains(s, "context deadline exceeded") {
					t.Fatalf("unsafe or missing diagnostic: %s", s)
				}
			}
			for _, c := range []struct{ collection, id string }{{"notifications", "n1"}, {"alert_groups", "g1"}} {
				check(e.GetItem(ctx, c.collection, c.id))
				check(e.ListCollectionPage(ctx, c.collection, map[string]any{}))
			}
			check(e.GetDeliveryAttempts(ctx, "n1", map[string]any{}))
			check(e.GetHistory(ctx, map[string]any{}))
		})
	}
	for _, c := range []struct{ collection, id string }{{"notifications", "n1"}, {"notification_delivery_attempts", "a1"}, {"alert_groups", "g1"}} {
		raw, _ := ms.GetItem(context.Background(), c.collection, c.id)
		if !strings.Contains(stringify(raw), "TEST-secret") {
			t.Fatal("read mutated stored row")
		}
	}
}
