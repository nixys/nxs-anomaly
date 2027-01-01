package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestRedminePostgresWorkers(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	ctx := t.Context()
	newWorker := func() *Engine {
		db, err := store.NewPostgreSQLStore(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		e := New(db)
		e.deliveryCfg.HTTPClient = testClient()
		return e
	}
	w := []*Engine{newWorker(), newWorker()}
	for _, tc := range []struct {
		name, want string
		code       int
	}{
		{"normal", "created", 201}, {"lost", "created", 0}, {"missing", "unknown", 201}, {"denied", "forbidden", 403}, {"invalid", "invalid", 422}, {"busy", "unavailable", 429}, {"ambiguous", "unknown", 500}, {"restart", "created", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			var marker string
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/rm/issues.json" || r.Header.Get("X-Redmine-API-Key") != "key" {
					t.Error("wrong request")
				}
				if r.Method == "GET" {
					if tc.name == "lost" || tc.name == "restart" {
						_, _ = fmt.Fprintf(rw, `{"total_count":1,"issues":[{"id":91,"project":{"id":12},"description":"x\n%s\n"}]}`, marker)
					}
					return
				}
				posts.Add(1)
				if tc.code == 0 {
					panic(http.ErrAbortHandler)
				}
				rw.WriteHeader(tc.code)
				if tc.name == "normal" {
					_, _ = rw.Write([]byte(`{"issue":{"id":91}}`))
				} else {
					_, _ = rw.Write([]byte("private"))
				}
			}))
			defer srv.Close()
			group := fmt.Sprintf("qa-%d", time.Now().UnixNano())
			p := map[string]any{"url": srv.URL + "/rm/", "project": "12", "episode_id": "e", "alert_group_id": group, "initiator": "bob"}
			marker = issueMarker(group, "e", redmineDestination(p))
			p["marker"] = marker
			if tc.name == "restart" {
				_, err := w[0].redmine.ClaimRedmine(ctx, store.RedmineDispatch{Marker: marker, Group: group, Episode: "e", Base: srv.URL + "/rm", Project: "12"})
				if err != nil {
					t.Fatal(err)
				}
			}
			var wg sync.WaitGroup
			for i := range 12 {
				wg.Go(func() {
					_, msg, _ := w[i%2].dispatchRedmine(ctx, p, "key")
					if strings.Contains(msg, "private") {
						t.Error("leaked provider error")
					}
				})
			}
			wg.Wait()
			_, _, _ = w[1].dispatchRedmine(ctx, p, "key")
			d, err := w[0].redmine.ReadRedmine(ctx, marker)
			want := int32(1)
			if tc.name == "restart" {
				want = 0
			}
			if posts.Load() != want || err != nil || d.Status != tc.want || tc.want == "created" && d.ID != 91 {
				t.Fatalf("posts=%d result=%+v err=%v", posts.Load(), d, err)
			}
			if d.ID == 91 {
				_, link := (boundMessage{dispatch: d}).issueStatus()
				if link != srv.URL+"/rm/issues/91" {
					t.Error(link)
				}
			}
		})
	}
	message := time.Now().UnixMicro()
	o := telegramShiftOptions{ledger: w[0].redmine, issue: "ntf", episode: "ep", destination: "dest", recipient: "usr"}
	o.telegramReceipt(ctx, "g")([]byte(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d,"chat":{"id":42,"type":"private"}}}`, message)))
	for _, c := range []struct {
		chat, token string
		id          int64
		ok          bool
	}{{"42", "ntf", message, true}, {"42", "other", message, false}, {"41", "ntf", message, false}, {"42", "ntf", message + 1, false}} {
		_, _, ok := w[1].TelegramCommand(context.Background(), c.chat, c.id, "issue:"+c.token)
		if ok != c.ok {
			t.Fatal(c)
		}
	}
}

func TestRedminePostgresCallbackAndChain(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	ctx := t.Context()
	newWorker := func() *Engine {
		db, err := store.NewPostgreSQLStore(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		e := New(db)
		e.deliveryCfg.HTTPClient = testClient()
		return e
	}
	workers := []*Engine{newWorker(), newWorker()}
	e := workers[0]
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("description") == "" {
				t.Error("missing marker query")
			}
			return
		}
		if r.Method != "POST" || r.Header.Get("X-Redmine-API-Key") != "test-key" {
			t.Error("wrong request")
		}
		hits.Add(1)
		_, _ = w.Write([]byte(`{"issue":{"id":17}}`))
	}))
	defer srv.Close()
	legacy := makeNotification(utils.MakeID("old"), model.NotificationRetrying, "issue", srv.URL, map[string]any{"url": srv.URL, "tracker_type": "redmine"})
	if got := e.deliverNotificationViaAdapter(ctx, legacy); got.ProviderStatus != "redmine_reconciliation" || hits.Load() != 0 {
		t.Fatalf("legacy retry was not stopped: %v", got)
	}
	name := utils.MakeID("qa")
	team, err := e.CreateTeam(ctx, map[string]any{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	id := utils.StrVal(team, "id")
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_TEAM_ID", id)
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_PROJECT", "42")
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_URL", srv.URL)
	t.Setenv("NXS_ANOMALY_REDMINE_OPS_TOKEN", "test-key")
	svc := map[string]any{"name": "ops", "criticality": "P2", "redmine_profile": "OPS", "runbook_url_template": "https://git.example/{project}/{alertname}"}
	i, err := e.CreateIntegration(ctx, map[string]any{"name": name, "team_id": id, "technical_service": svc})
	if err != nil {
		t.Fatal(err)
	}
	key := utils.StrVal(i, "key")
	send := func(status string) model.AlertGroup {
		result, err := e.IngestAlert(ctx, key, map[string]any{"title": "Disk", "status": status, "labels": map[string]any{"alertname": "Disk", "project": "Infra"}})
		if err != nil {
			t.Fatal(err)
		}
		return model.WrapAlertGroup(result["group"].(map[string]any))
	}
	g := send("firing")
	step := manualRedmine(svc, id)
	dest := redmineDestination(step)
	if g.Raw()["runbook_url"] != "https://git.example/Infra/Disk" || g.Raw()["redmine_action"] != dest {
		t.Fatal("snapshot missing")
	}
	tap := func(n int) error {
		user := fmt.Sprintf("usr_%d", n)
		principal := authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, ID: user, TeamScoped: true, TeamIDs: []string{id}}
		actor := authz.NewContext(ctx, principal)
		worker := workers[n]
		c, cmd, ok := worker.TelegramCommand(actor, name, int64(1+n), "issue:"+user)
		if !ok {
			return fmt.Errorf("unbound")
		}
		_, err := worker.PostChatopsDirectCommand(c, map[string]any{"command": cmd})
		return err
	}
	// Slack, Mattermost and MAX must share the same reservation as Telegram
	// and the escalation chain, even for simultaneous button taps.
	target := ButtonTarget(g.ID(), g.EpisodeID()) + "~" + dest
	e.deliveryCfg.PublicURL = "https://nxs.example"
	e.deliveryCfg.MattermostActionSecret = "test"
	p := notificationPayload(g, nil, "alert")
	for _, platform := range []string{"slack", "mattermost", "max"} {
		card := e.webhookCard(platform, "disk", p)
		expected := target
		if platform == "max" {
			card = maxPayload("user", "disk", g.ID(), g.EpisodeID(), p)
			expected = "issue~" + dest + ":" + g.ID() + ":" + g.EpisodeID() + ":user"
		}
		raw := utils.JSONDumps(card)
		if !strings.Contains(raw, expected) || !strings.Contains(raw, "📋 Create issue") || !strings.Contains(raw, runbooksLabel) {
			t.Fatal(raw)
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		c, cmd, ok := e.ChatButton(scopedCtx(authz.RoleResponder, id), "issue", target)
		if !ok {
			t.Error("issue callback rejected")
			return
		}
		if _, err := e.PostChatopsDirectCommand(c, map[string]any{"command": cmd}); err != nil {
			t.Error(err)
		}
	})
	for n := range 2 {
		user := fmt.Sprintf("usr_%d", n)
		err = e.redmine.BindTelegram(ctx, store.TelegramAction{Chat: name, Message: int64(n + 1), Action: user, Recipient: user, Group: g.ID(), Episode: g.EpisodeID(), Destination: dest})
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			if err := tap(n); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := tap(0); err != nil {
		t.Fatal(err)
	}
	rows, err := e.store.ListItemsIn(ctx, "notifications", "alert_group_id", []any{g.ID()})
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	for _, row := range rows {
		if row["channel"] == "issue" {
			requests = append(requests, model.WrapNotification(row).Payload())
		}
	}
	if len(requests) != 1 {
		t.Fatalf("queued %d tickets", len(requests))
	}
	st := store.NewState()
	step["url"] = srv.URL + "/"
	e.executeCreateIssue(st, g, step, utils.ToISO(utils.UTCNow()))
	for _, n := range st.Notifications {
		requests = append(requests, n.(model.Notification).Payload())
	}
	if len(requests) != 2 || requests[0]["marker"] != requests[1]["marker"] {
		t.Fatal("different operation")
	}
	for n, p := range requests {
		wg.Go(func() { _, _, _ = workers[n].dispatchRedmine(ctx, p, os.Getenv(utils.StrVal(p, "token_env"))) })
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("POST count %d", hits.Load())
	}
	if err := tap(1); err != nil {
		t.Fatal(err)
	}
	send("resolved")
	send("firing")
	if err := tap(0); err == nil {
		t.Fatal("old message accepted")
	}
}
