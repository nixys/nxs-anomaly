package tests

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/engine"
)

func TestMaxCallbacks(t *testing.T) {
	t.Setenv("NXS_ANOMALY_MAX_WEBHOOK_SECRET", "test-key")
	t.Setenv("NXS_ANOMALY_MAX_BOT_TOKEN", "")
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	hs, e, st := liveIngestServer(t, ctx)
	user, err := e.CreateUser(ctx, map[string]any{"name": "Max user", "role": "responder", "max_id": "10001", "notification_targets": []any{"max", "log"}})
	if err != nil {
		t.Fatal(err)
	}
	uid := user["id"].(string)
	if _, err = e.CreateUser(ctx, map[string]any{"name": "duplicate", "max_id": "10001"}); !errors.Is(err, engine.ErrValidation) {
		t.Errorf("duplicate account: %v", err)
	}
	if _, err = e.CreateUser(ctx, map[string]any{"name": "invalid", "max_id": "abc"}); err == nil {
		t.Fatal("invalid id")
	}
	second, err := e.CreateUser(ctx, map[string]any{"name": "other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.UpdateUser(ctx, second["id"].(string), map[string]any{"max_id": "10001"}); !errors.Is(err, engine.ErrValidation) {
		t.Errorf("duplicate update: %v", err)
	}
	key := liveIntegration(t, e, "Max", []any{map[string]any{"kind": "WAIT", "delay_minutes": 10}, map[string]any{"kind": "RESOLVE"}})
	g := fire(t, hs, key, "Down")["group"].(map[string]any)
	id := g["id"].(string)
	ep := g["episode_id"].(string)
	send := func(action, cb, secret string, account int, want int) {
		t.Helper()
		v := map[string]any{"update_type": "message_callback", "callback": map[string]any{"callback_id": id + "-" + cb, "user": map[string]any{"user_id": account}, "payload": action + ":" + id + ":" + ep + ":" + uid}}
		raw, _ := json.Marshal(v)
		req, _ := http.NewRequest("POST", hs.URL+"/integrations/v1/chatops/max", strings.NewReader(string(raw)))
		req.Header.Set("X-Max-Bot-Api-Secret", secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s got %d want %d", action, res.StatusCode, want)
		}
	}
	status := func(want string) {
		t.Helper()
		row, err := st.GetItem(ctx, "alert_groups", id)
		if err != nil || row["status"] != want {
			t.Fatal(row["status"], want, err)
		}
	}
	send("ack", "1", "wrong", 10001, 403)
	send("ack", "1", "test-key", 10002, 403)
	send("ack", "1", "test-key", 10001, 200)
	status("acknowledged")
	send("silence", "2", "test-key", 10001, 200)
	status("silenced")
	send("unsilence", "3", "test-key", 10001, 200)
	status("open")
	send("silence", "2", "test-key", 10001, 200)
	status("open")
	if _, err = e.UpdateUser(ctx, uid, map[string]any{"role": "viewer"}); err != nil {
		t.Fatal(err)
	}
	send("resolve", "4", "test-key", 10001, 403)
	status("open")
	if _, err = e.UpdateUser(ctx, uid, map[string]any{"role": "responder"}); err != nil {
		t.Fatal(err)
	}
	send("resolve", "5", "test-key", 10001, 200)
	status("resolved")
	ep = "wrong"
	send("ack", "6", "test-key", 10001, 403)
	if _, err = e.UpdateUser(ctx, uid, map[string]any{"max_id": ""}); err != nil {
		t.Fatal(err)
	}
	send("resolve", "7", "test-key", 10001, 403)
	events, err := st.ListCollection(ctx, "chatops_messages")
	if err != nil || len(events) != 4 {
		t.Fatal(len(events), err)
	}
}

func TestMaxMessageDoesNotLoop(t *testing.T) {
	t.Setenv("NXS_ANOMALY_MAX_WEBHOOK_SECRET", "test-key")
	hs, _, st := liveIngestServer(t, t.Context())
	for _, raw := range []string{`{"update_type":"message_created","message":{"body":{"text":"ack grp_1"}}}`, `{"update_type":"message_callback","callback":{"user":{"is_bot":true}}}`} {
		req, _ := http.NewRequest("POST", hs.URL+"/integrations/v1/chatops/max", strings.NewReader(raw))
		req.Header.Set("X-Max-Bot-Api-Secret", "test-key")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.StatusCode)
		}
	}
	if events, err := st.ListCollection(t.Context(), "chatops_messages"); err != nil || len(events) != 0 {
		t.Fatal(err, events)
	}
}
