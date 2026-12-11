package server

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/store"
)

type telegramEvent struct {
	Kind      string
	BotID     string `json:"bot_id"`
	QueryID   string `json:"query_id"`
	UserID    string `json:"user_id"`
	Username  string
	ChatID    string `json:"chat_id"`
	ChatType  string `json:"chat_type"`
	MessageID int64  `json:"message_id"`
	Text      string
	Data      []byte
}

func validTelegramID(id string, signed bool) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && (n > 0 || signed && n < 0) && strconv.FormatInt(n, 10) == id
}

func (ev telegramEvent) validSender() bool {
	if !validTelegramID(ev.BotID, false) || !validTelegramID(ev.UserID, false) || ev.MessageID <= 0 {
		return false
	}
	switch ev.ChatType {
	case "private":
		return ev.ChatID == ev.UserID
	case "group", "supergroup", "channel":
		return validTelegramID(ev.ChatID, true) && strings.HasPrefix(ev.ChatID, "-")
	default:
		return false
	}
}

func (srv *Server) startTelegramListener() (*http.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /telegram/event", srv.handleTelegramEvent)
	mux.HandleFunc("GET /telegram/ready", func(w http.ResponseWriter, r *http.Request) {
		if srv.telegramAdapterAuthorized(w, r) {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	listener, err := net.Listen("tcp", ":8091") // #nosec G102 -- The adapter connects from a separate Pod via ClusterIP. Both routes require its bearer token.
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			slog.Error("telegram_listener_failed", "error", err)
		}
	}()
	return server, nil
}

func (srv *Server) telegramAdapterAuthorized(w http.ResponseWriter, r *http.Request) bool {
	secret := srv.chatopsInbound.telegramAdapterSecret
	if srv.chatopsInbound.telegramMode != "mtproto" || secret == "" || subtleCompare(r.Header.Get("Authorization"), "Bearer "+secret) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

func (srv *Server) handleTelegramEvent(w http.ResponseWriter, r *http.Request) {
	if !srv.telegramAdapterAuthorized(w, r) {
		return
	}
	body, ok := readRawBody(w, r)
	if !ok {
		return
	}
	var ev telegramEvent
	if json.Unmarshal(body, &ev) != nil || ev.BotID != srv.chatopsInbound.telegramBotID || !ev.validSender() {
		http.Error(w, "invalid Telegram event", 400)
		return
	}
	key := ev.BotID + "/"
	switch ev.Kind {
	case "callback":
		if !validTelegramID(ev.QueryID, true) {
			http.Error(w, "invalid query ID", 400)
			return
		}
		key += "callback/" + ev.QueryID
	case "message":
		key += "message/" + ev.ChatID + "/" + strconv.FormatInt(ev.MessageID, 10)
	default:
		http.Error(w, "unknown event", 400)
		return
	}
	event := &store.TelegramEvent{Key: key}
	ctx := store.WithTelegramEvent(r.Context(), event)
	slog.Info("telegram_event_received", "event", key)
	var answer string
	var action map[string]any
	if ev.Kind == "callback" {
		answer, action = srv.telegramCallbackResult(ctx, telegramCallback{id: ev.QueryID, data: string(ev.Data), fromID: ev.UserID, fromHandle: ev.Username, chatID: ev.ChatID, messageID: ev.MessageID, messageText: ev.Text, sharedChat: telegramSharedChat(ev.ChatType)})
	} else if strings.TrimSpace(ev.Text) != "" {
		out := srv.runChatopsCommand(ctx, "telegram", ev.ChatID, ev.Username, ev.UserID, strings.TrimSpace(ev.Text), telegramSharedChat(ev.ChatType))
		if out.err != nil || out.status != 200 {
			action = chatopsErrorReply("telegram", ev.ChatID, out)
		} else {
			action = chatopsReply("telegram", ev.ChatID, out.result, srv.eng.PublicURL())
		}
	}
	if event.Retryable {
		http.Error(w, "command outcome unavailable", http.StatusServiceUnavailable)
		return
	}
	if action["method"] == nil {
		action = nil
	}
	writeJSON(w, 200, map[string]any{"answer": answer, "action": action})
}
