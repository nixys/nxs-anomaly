package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func validMaxID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func userWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "nxs_max_account" {
		return errValidation("MAX account already linked")
	}
	return err
}

func validateMaxAccount(p map[string]any) error {
	if raw, present := p["max_id"]; present {
		v, ok := raw.(string)
		if !ok || v != "" && !validMaxID(v) {
			return errValidation("MAX account must be a positive numeric ID")
		}
	}
	return nil
}

// Never deliver a queued alert after the account has been unlinked.
func (e *Engine) deliverMax(ctx context.Context, userID, target, text string, p map[string]any) deliveryOutcome {
	if userID == "" || !validMaxID(target) {
		return skipped(skipNotConfigured, "MAX account required")
	}
	user, err := e.store.GetItem(ctx, "users", userID)
	if err != nil {
		return failed("max_lookup", "MAX account lookup failed", 0, "")
	}
	if utils.StrVal(user, "max_id") != target {
		return skipped(skipNotConfigured, "MAX account changed")
	}
	group := utils.StrVal(p, "alert_group_id")
	if utils.StrVal(p, "status") == "resolved" {
		group = ""
	}
	return sendMax(ctx, e.deliveryCfg.clientFor("max"), e.deliveryCfg.MaxToken, target, userID, text, group, utils.StrVal(p, "episode_id"), maxOptions{p, e.posts})
}

type maxOptions struct {
	payload map[string]any
	db      chatPosts
}

func sendMax(ctx context.Context, client *http.Client, token, target, userID, text, group, episode string, opts maxOptions) deliveryOutcome {
	if token == "" || !validMaxID(target) {
		return skipped(skipNotConfigured, "MAX bot token and account required")
	}
	payload := maxPayload(userID, text, group, episode, opts.payload)
	raw, err := json.Marshal(payload)
	if err != nil {
		return failed("max", "invalid MAX message", 0, "")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://platform-api2.max.ru/messages?user_id="+target, bytes.NewReader(raw))
	if err != nil {
		return failed("max", "invalid MAX request", 0, "")
	}
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safe.Do(req)
	if err != nil {
		return failed("max", "MAX request failed", 0, "")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 2 && group != "" {
		var receipt struct {
			Message struct{ Body struct{ Mid string } }
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&receipt)
		savePost(ctx, opts.db, store.ChatPost{Platform: "max", Group: group, Episode: episode, Message: receipt.Message.Body.Mid, Room: target, Body: text, Recipient: userID}, utils.StrVal(opts.payload, "status"), utils.StrVal(opts.payload, "redmine_action"))
	}
	return httpOutcome("max", resp.StatusCode, "", "", resp.Header.Get("Retry-After"))
}

func maxPayload(userID, text, group, episode string, p map[string]any) map[string]any {
	payload := map[string]any{"text": text}
	if group != "" && episode != "" {
		button := func(action, label string) map[string]string {
			return map[string]string{"type": "callback", "text": label, "payload": action + ":" + group + ":" + episode + ":" + userID}
		}
		rows := [][]map[string]string{{button("ack", "✅ ACK"), button("resolve", "🟢 Resolve")}, {button("silence", "🔕 Silence 30 min"), button("unsilence", "🔔 Resume")}}
		if p != nil {
			if utils.StrVal(p, "status") == "acknowledged" {
				rows[0][0] = button("unack", "↩️ Undo acknowledge")
			}
			var extra []map[string]string
			if dest := utils.StrVal(p, "redmine_action"); dest != "" {
				extra = append(extra, button("issue~"+dest, "📋 Create issue"))
			}
			if url := utils.StrVal(p, "runbook_url"); url != "" {
				extra = append(extra, map[string]string{"type": "link", "text": runbooksLabel, "url": url})
			}
			if len(extra) > 0 {
				rows = append(rows, extra)
			}
		}
		payload["attachments"] = []any{map[string]any{"type": "inline_keyboard", "payload": map[string]any{"buttons": rows}}}
	}
	return payload
}
