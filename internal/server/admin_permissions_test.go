package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
)

func TestAdministrativeControlsRejectNonAdmins(t *testing.T) {
	for _, role := range []authz.Role{authz.RoleViewer, authz.RoleResponder, authz.RoleEditor} {
		for _, endpoint := range []struct{ method, path string }{
			{http.MethodPost, "/api/v1/users"},
			{http.MethodPatch, "/api/v1/users/u1"},
			{http.MethodDelete, "/api/v1/users/u1"},
			{http.MethodPut, "/api/v1/users/u1/password"},
			{http.MethodPost, "/api/v1/users/u1/duty-on"},
			{http.MethodPost, "/api/v1/users/u1/duty-off"},
			{http.MethodPost, "/api/v1/routes/debug/key_test"},
			{http.MethodPost, "/api/v1/routes/simulate/i1"},
			{http.MethodGet, "/api/v1/audit"},
			{http.MethodGet, "/api/v1/redmine/reviews"},
			{http.MethodPost, "/api/v1/redmine/reviews/nxs-test"},
		} {
			t.Run(string(role)+endpoint.method+endpoint.path, func(t *testing.T) {
				// No store: forbidden requests must stop before reaching handlers.
				srv := &Server{cfg: Config{APIKeys: map[string]string{"test": string(role)}}, metrics: newMetrics()}
				r := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(`{}`))
				r.Header.Set("X-API-Key", "test")
				w := httptest.NewRecorder()
				srv.handleAPI(w, r)
				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"required":"admin"`) {
					t.Fatalf("got %d %s, want administrative denial", w.Code, w.Body.String())
				}
			})
		}
	}
}

func TestRouteSimulationAPI(t *testing.T) {
	srv, st := newTestServer()
	srv.cfg.APIKeys = map[string]string{"test": "admin"}
	st.Seed("integrations", map[string]any{"id": "i1", "key": "SECRET", "routes": []any{map[string]any{"id": "default", "is_default": true, "escalation_chain_id": "a"}}})
	st.Seed("escalation_chains", map[string]any{"id": "a", "steps": []any{map[string]any{"kind": "NOTIFY_USER", "user_ids": []any{"u"}}}})
	st.Seed("users", map[string]any{"id": "u", "notification_targets": []any{map[string]any{"type": "email", "target": "SECRET@example.invalid"}}})
	r := httptest.NewRequest(http.MethodPost, "/api/v1/routes/simulate/i1", strings.NewReader(`{"at":"2026-12-14T02:00:00Z","event":{},"fail_first":true}`))
	r.Header.Set("X-API-Key", "test")
	w := httptest.NewRecorder()
	srv.handleAPI(w, r)
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, "SECRET") || !strings.Contains(body, "simulated_failure") || !strings.Contains(body, `"changed":true`) {
		t.Fatal(w.Code, body)
	}
	if strings.Contains(redactPath("/api/v1/routes/debug/SECRET"), "SECRET") {
		t.Fatal("debug path exposes key")
	}
}
