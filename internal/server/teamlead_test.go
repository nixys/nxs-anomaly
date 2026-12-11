package server

import (
	"net/http"
	"strings"
	"testing"
)

// Membership in B must never bring along the edit permission assigned on A.
func TestTeamleadIsAnAssignmentOnOneTeam(t *testing.T) {
	for _, scoping := range []bool{false, true} {
		t.Run(map[bool]string{false: "global-reads", true: "scoped-reads"}[scoping], func(t *testing.T) {
			srv, st := scopedFixture(t)
			srv.cfg.TeamScoping = scoping
			seedUser(t, srv, st, "usr-lead", "lead", "viewer", testPassword)
			st.Seed("teams", map[string]any{"id": "team-a", "member_ids": []any{"usr-lead"}}, map[string]any{"id": "team-b", "member_ids": []any{"usr-lead"}})
			admin := sessionCookieFrom(t, login(t, srv, "root", testPassword))
			lead := sessionCookieFrom(t, login(t, srv, "lead", testPassword))
			check := func(cookie *http.Cookie, method, path, body string, status int) string {
				t.Helper()
				w := srv.call(method, "/api/v1/"+path, body, withCookie(cookie))
				if w.Code != status {
					t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body.String())
				}
				return w.Body.String()
			}
			check(lead, "PUT", "teams/team-a", `{"teamlead_id":"usr-lead"}`, 403)
			check(admin, "PUT", "teams/team-a", `{"teamlead_id":"usr-bob"}`, 400)
			check(admin, "PUT", "teams/team-a", `{"teamlead_id":"usr-lead"}`, 200)
			if me := check(lead, "GET", "auth/me", "", 200); !strings.Contains(me, `"teamlead_ids":["team-a"]`) || !strings.Contains(me, `"edit":false`) {
				t.Fatal(me)
			}
			check(lead, "PUT", "integrations/int-a", `{"name":"own"}`, 200)
			check(lead, "PUT", "integrations/int-b", `{"team_id":"team-a"}`, 403)
			check(lead, "PUT", "integrations/int-free", `{"team_id":"team-a"}`, 403)
			check(lead, "PUT", "integrations/int-a", `{"team_id":null}`, 403)
			check(lead, "POST", "schedules", `{"name":"own","team_id":"team-a"}`, 201)
			check(lead, "POST", "schedules", `{"name":"foreign","team_id":"team-b"}`, 403)
			check(lead, "POST", "schedules", `{"name":"global"}`, 403)
			check(lead, "POST", "alert-groups/grp-a/acknowledge", "", 200)
			check(lead, "POST", "alert-groups/grp-b/acknowledge", "", 403)
			check(lead, "POST", "alert-groups/grp-free/acknowledge", "", 403)
			check(lead, "POST", "escalation-chains", `{"name":"global"}`, 403)
			check(lead, "POST", "maintenance-windows", `{"team_id":"team-a","name":"wrong","starts_at":"2030-01-01T12:00:00Z","ends_at":"2030-01-01T13:00:00Z","integration_ids":["int-b"]}`, 403)
			check(lead, "PUT", "teams/team-b", `{"name":"foreign"}`, 403)
			check(lead, "PUT", "teams/team-a", `{"name":"own"}`, 200)
			check(lead, "PUT", "teams/team-a", `{"teamlead_id":""}`, 403)
			check(lead, "PATCH", "users/usr-lead", `{"role":"admin"}`, 403)
			check(admin, "PUT", "teams/team-a", `{"member_ids":[]}`, 200)
			check(lead, "PUT", "integrations/int-a", `{"name":"after revocation"}`, 403)
		})
	}
}
