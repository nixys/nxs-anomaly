package server

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type maxUpdate struct {
	Type     string `json:"update_type"`
	Callback struct {
		ID      string `json:"callback_id"`
		Payload string `json:"payload"`
		User    struct {
			ID  int64 `json:"user_id"`
			Bot bool  `json:"is_bot"`
		} `json:"user"`
	} `json:"callback"`
}

// Only our personal buttons can issue commands. No command text is parsed
// from room messages and no service-principal fallback is allowed.
func (srv *Server) handleMax(w http.ResponseWriter, r *http.Request) {
	if !srv.allowChatopsInbound(w, r, "max") {
		return
	}
	secret := os.Getenv("NXS_ANOMALY_MAX_WEBHOOK_SECRET")
	if secret == "" || !hmac.Equal([]byte(secret), []byte(r.Header.Get("X-Max-Bot-Api-Secret"))) {
		w.WriteHeader(403)
		return
	}
	raw, ok := readRawBody(w, r)
	if !ok {
		return
	}
	var v maxUpdate
	if json.Unmarshal(raw, &v) != nil {
		w.WriteHeader(400)
		return
	}
	cb := v.Callback
	if v.Type != "message_callback" || cb.User.Bot {
		w.WriteHeader(200)
		return
	}
	parts := strings.Split(cb.Payload, ":")
	if len(parts) != 4 || strings.Join(strings.Fields(cb.Payload), "") != cb.Payload || len(cb.Payload) > 256 || cb.ID == "" || len(cb.ID) > 256 || cb.User.ID <= 0 || parts[1] == "" || parts[2] == "" || parts[3] == "" {
		w.WriteHeader(400)
		return
	}
	verb, destination, _ := strings.Cut(parts[0], "~")
	command := verb + " " + parts[1]
	switch verb {
	case "issue", "ack", "unack", "resolve", "unsilence":
	case "silence":
		command += " 30"
	default:
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	user, err := srv.store.GetItem(ctx, "users", parts[3])
	if err != nil {
		w.WriteHeader(503)
		return
	}
	role := authz.ParseRole(utils.StrVal(user, "role"))
	if !role.Valid() || utils.StrVal(user, "max_id") != strconv.FormatInt(cb.User.ID, 10) {
		w.WriteHeader(403)
		return
	}
	principal := userActor(user, role)
	if srv.applyTeamScope(ctx, &principal) != nil {
		w.WriteHeader(503)
		return
	}
	if !principal.Can(authz.ActionRespond) && len(principal.LeadTeamIDs) == 0 {
		w.WriteHeader(403)
		return
	}
	// The existing command journal commits the event and state change together.
	event := &store.TelegramEvent{Key: "max:" + cb.ID}
	ctx = store.WithTelegramEvent(authz.NewContext(ctx, principal), event)
	if verb == "issue" {
		ctx, command, ok = srv.eng.ChatButton(ctx, verb, engine.ButtonTarget(parts[1], parts[2])+"~"+destination)
		if !ok {
			w.WriteHeader(403)
			return
		}
	}
	_, err = srv.eng.PostChatopsDirectCommand(ctx, map[string]any{"actor": principal.DisplayName, "command": command, "expected_episode": parts[2]})
	if err != nil {
		if errors.Is(err, engine.ErrForbidden) || errors.Is(err, engine.ErrNotFound) {
			w.WriteHeader(403)
		} else if errors.Is(err, engine.ErrValidation) {
			w.WriteHeader(400)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	if token := os.Getenv("NXS_ANOMALY_MAX_BOT_TOKEN"); token != "" && !event.Replayed {
		answerMax(ctx, cb.ID, token)
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func answerMax(ctx context.Context, id, token string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://platform-api2.max.ru/answers?callback_id="+url.QueryEscape(id), strings.NewReader(`{"notification":"OK"}`))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if res, err := client.Do(req); err == nil {
		_ = res.Body.Close()
	}
}
