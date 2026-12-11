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
			{http.MethodGet, "/api/v1/audit"},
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
