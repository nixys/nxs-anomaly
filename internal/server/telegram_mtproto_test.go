package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nixys/nxs-anomaly/internal/authz"
)

func TestMTProtoCallback(t *testing.T) {
	srv, st := callbackServer(t)
	const user = "9007199254740993"
	seedTelegramUser(t, st, "large", user, string(authz.RoleResponder))
	srv.chatopsInbound.telegramMode = "mtproto"
	srv.chatopsInbound.telegramBotID = "123"
	srv.chatopsInbound.telegramAdapterSecret = "internal"
	ev := telegramEvent{Kind: "callback", BotID: "123", QueryID: "9223372036854775807", UserID: user, ChatType: "group", ChatID: "-100500", MessageID: 91, Text: "Disk", Data: []byte("ack:grp-1")}
	post := func(secret string) (int, string) {
		body, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/telegram/event", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		srv.handleTelegramEvent(w, r)
		return w.Code, w.Body.String()
	}
	if status, _ := post(callbackSecret); status != 401 {
		t.Fatal(status)
	}
	ev.ChatID = "-12345"
	if _, got := post("internal"); !strings.Contains(got, "no telegram chatops channel") {
		t.Fatal(got)
	}
	ev.ChatID = "-100500"
	status, got := post("internal")
	if status != 200 || !strings.Contains(got, "editMessageText") || !strings.Contains(got, "unack:grp-1") || !strings.Contains(got, `"message_id":91`) {
		t.Fatal(got)
	}
	if by := st.Row("alert_groups", "grp-1")["acknowledged_by"].(map[string]any); by["id"] != "large" {
		t.Fatal(by)
	}
	ev.QueryID = "1234"
	if _, got := post("internal"); !strings.Contains(got, "Already acknowledged") {
		t.Fatal(got)
	}
	ev.Data = []byte("unknown")
	if _, got := post("internal"); !strings.Contains(got, "no longer supported") {
		t.Fatal(got)
	}
}

func TestMTProtoPrivateCommandsAndNavigation(t *testing.T) {
	srv, st := alertsServer(t, 12)
	srv.chatopsInbound.telegramMode = "mtproto"
	srv.chatopsInbound.telegramBotID = "123"
	srv.chatopsInbound.telegramAdapterSecret = "adapter"
	seedTelegramUser(t, st, "bob", "4242", string(authz.RoleResponder))
	ev := telegramEvent{Kind: "message", BotID: "123", UserID: "4242", ChatID: "4242", ChatType: "private", MessageID: 20, Text: "/alerts"}
	post := func() string {
		body, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/telegram/event", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer adapter")
		w := httptest.NewRecorder()
		srv.handleTelegramEvent(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if got := post(); !strings.Contains(got, "sendMessage") || !strings.Contains(got, "inline_keyboard") {
		t.Fatal(got)
	}
	ev.Kind, ev.QueryID, ev.Data = "callback", "123", []byte("alerts:2")
	if got := post(); !strings.Contains(got, "editMessageText") {
		t.Fatal(got)
	}
	seedTelegramUser(t, st, "viewer", "777", "viewer")
	ev.UserID, ev.ChatID, ev.Data = "777", "777", []byte("ack:grp-01")
	if got := post(); strings.Contains(got, "editMessageText") || !strings.Contains(got, `"action":null`) {
		t.Fatal(got)
	}
	ev.UserID, ev.ChatID, ev.Text = "4242", "4242", ""
	if got := post(); !strings.Contains(got, "editMessageReplyMarkup") {
		t.Fatal(got)
	}
}
