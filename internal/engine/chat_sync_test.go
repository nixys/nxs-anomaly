package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestBotEpisodeGuard(t *testing.T) {
	ms := chatopsFixture("ops", "ops")
	ms.seed("alert_groups", map[string]any{"id": "grp-1", "integration_id": "int-1", "episode_id": "current", "status": "open"})
	e := New(ms)
	ctx := scopedCtx(authz.RoleResponder, "ops")
	for _, target := range []string{"grp-1", "grp-1~old", "grp-1~current"} {
		for _, telegram := range []bool{false, true} {
			var c context.Context
			var cmd string
			var ok bool
			if telegram {
				c, cmd, ok = e.TelegramCommand(ctx, "1", 42, "ack:"+target)
			} else {
				c, cmd, ok = e.ChatButton(ctx, "ack", target)
			}
			if !ok {
				t.Fatal(target)
			}
			_, err := postCommand(t, e, c, cmd)
			if target == "grp-1~current" && err != nil || target != "grp-1~current" && !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s: %v", target, err)
			}
		}
	}
}

func TestChatPostEdits(t *testing.T) {
	t.Setenv("NXS_ANOMALY_MATTERMOST_URL", "https://mm.example")
	ms := chatopsFixture("ops", "ops")
	ms.seed("users", map[string]any{"id": "u", "max_id": "17"})
	ms.seed("alert_groups", map[string]any{"id": "grp-1", "episode_id": "current", "status": "acknowledged", "runbook_url": "https://git.example/ops"})
	e := New(ms)
	e.deliveryCfg.TelegramToken = "token"
	e.deliveryCfg.MaxToken = "token"
	e.deliveryCfg.PublicURL = "https://nxs.example"
	e.deliveryCfg.MattermostActionSecret = "test"
	t.Setenv("NXS_ANOMALY_SLACK_BOT_TOKEN", "slack")
	t.Setenv("NXS_ANOMALY_MATTERMOST_BOT_TOKEN", "mm")
	for _, platform := range []string{"telegram", "max", "slack", "mattermost"} {
		for _, episode := range []string{"current", "old"} {
			called := false
			e.deliveryCfg.HTTPClient = &http.Client{Transport: maxTransport(func(req *http.Request) (*http.Response, error) {
				called = true
				b, _ := io.ReadAll(req.Body)
				got := string(b)
				if episode == "current" {
					if !strings.Contains(got, "ACKNOWLEDGED") || !strings.Contains(got, runbooksLabel) || !strings.Contains(got, "unack") || !strings.Contains(got, "current") {
						t.Errorf("%s: %s", platform, got)
					}
				} else if strings.Contains(got, "unack") || strings.Contains(got, "https://git.example") || !strings.Contains(got, "SUPERSEDED") {
					t.Error(got)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"success":true,"id":"123"}`))}, nil
			})}
			p := store.ChatPost{Group: "grp-1", Episode: episode, Room: "17", Message: "123", Platform: platform, Body: "disk"}
			if platform == "max" {
				p.Recipient = "u"
			}
			ok, expired := e.updateChatPost(t.Context(), p)
			if !called || !ok || expired != (episode == "old") {
				t.Fatal(platform, episode)
			}
		}
	}
}

func TestChatPostPostgres(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	ctx := t.Context()
	db, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e := New(db)
	s := e.posts
	diagnostics, err := e.ReadinessDiagnostics(adminCtx())
	if err != nil || diagnostics["attempts_available"] != true || diagnostics["replication"] == nil {
		t.Fatalf("missing diagnostics: %v", err)
	}
	integration, err := e.CreateIntegration(ctx, map[string]any{"name": utils.MakeID("posts")})
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.IngestAlert(ctx, utils.StrVal(integration, "key"), map[string]any{"title": "test"})
	if err != nil {
		t.Fatal(err)
	}
	g := model.WrapAlertGroup(result["group"].(map[string]any))
	p := store.ChatPost{Group: g.ID(), Episode: g.EpisodeID(), Platform: "slack", Room: g.ID(), Message: "msg"}
	if err = s.SaveChatPost(ctx, p, g.Status()); err != nil {
		t.Fatal(err)
	}
	actor := authz.NewContext(ctx, authz.Actor{Kind: authz.KindUser, Role: authz.RoleResponder, ID: "user"})
	tap := func(verb string) {
		c, cmd, ok := e.ChatButton(actor, verb, ButtonTarget(g.ID(), g.EpisodeID()))
		if !ok {
			t.Fatal(verb)
		}
		if _, err = e.PostChatopsDirectCommand(c, map[string]any{"command": cmd}); err != nil {
			t.Fatal(err)
		}
	}
	tap("ack")
	first, err := s.ClaimChatPost(ctx)
	if err != nil || first.Group != g.ID() {
		t.Fatalf("%+v %v", first, err)
	}
	tap("resolve")
	second, err := s.ClaimChatPost(ctx)
	if err != nil || second.ID != 0 {
		t.Fatal("overlapping edit", err)
	}
	if err = s.FinishChatPost(ctx, first, true, false); err != nil {
		t.Fatal(err)
	}
	second, err = s.ClaimChatPost(ctx)
	if err != nil || first.ID != second.ID {
		t.Fatal("lost update", err)
	}
	if err = s.FinishChatPost(ctx, second, true, false); err != nil {
		t.Fatal(err)
	}
}

func TestChatPostBotResponses(t *testing.T) {
	e := New(newMemStore())
	t.Setenv("NXS_ANOMALY_SLACK_BOT_TOKEN", "secret")
	t.Setenv("NXS_ANOMALY_SLACK_BOT_ROOMS", `{"test":"room"}`)
	for _, raw := range []string{`{"ok":false}`, `{"ok":true,"ts":"123.45"}`} {
		e.deliveryCfg.HTTPClient = &http.Client{Transport: maxTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/api/chat.postMessage" || req.Header.Get("Authorization") != "Bearer secret" {
				t.Fatal(req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
		})}
		result, mapped := e.sendBotPost(t.Context(), "slack", "test", "test", map[string]any{"text": "test"}, nil)
		if !mapped || (result.Status == "delivered") != strings.Contains(raw, "true") {
			t.Fatal(result)
		}
	}
}

func TestMattermostBotDestination(t *testing.T) {
	t.Setenv("NXS_ANOMALY_MATTERMOST_BOT_TOKEN", "mm")
	post := store.ChatPost{Platform: "mattermost", Message: "123"}
	for _, base := range []string{"http://mm.example", "https:///path", "https://mm.example@other.example", "https://mm.example?q=x", "https://mm.example#fragment", "https://127.0.0.1"} {
		t.Setenv("NXS_ANOMALY_MATTERMOST_URL", base)
		e := New(newMemStore())
		e.deliveryCfg.HTTPClient = &http.Client{Transport: maxTransport(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected request to %s", req.URL)
			return nil, nil
		})}

		e.deliveryCfg.BlockPrivateWebhooks = base == "https://127.0.0.1"
		if got := e.botRequest(t.Context(), &post, nil); got.Status != deliverySkipped {
			t.Errorf("%s: %+v", base, got)
		}
	}

	t.Setenv("NXS_ANOMALY_MATTERMOST_URL", "https://mm.example/team/")
	e := New(newMemStore())
	e.deliveryCfg.BlockPrivateWebhooks = false
	calls := 0
	e.deliveryCfg.HTTPClient = &http.Client{Transport: maxTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://mm.example/team/api/v4/posts/123" {
			t.Fatalf("unexpected request to %s", req.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.example"}}, Body: http.NoBody}, nil
	})}
	if got := e.botRequest(t.Context(), &post, nil); calls != 1 || got.Status == "delivered" {
		t.Fatalf("calls=%d result=%+v", calls, got)
	}
}
