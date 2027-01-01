package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type chatPosts interface {
	SaveChatPost(context.Context, store.ChatPost, string) error
	ClaimChatPost(context.Context) (store.ChatPost, error)
	FinishChatPost(context.Context, store.ChatPost, bool, bool) error
}

func savePost(ctx context.Context, s chatPosts, p store.ChatPost, status, dest string) {
	if s == nil || p.Group == "" || p.Episode == "" || status == model.StatusResolved {
		return
	}
	if dest != "" {
		p.Marker = issueMarker(p.Group, p.Episode, dest)
	}
	if p.Message == "" || s.SaveChatPost(ctx, p, status) != nil {
		slog.Warn("chat_receipt_failed", "platform", p.Platform)
	}
}

// Webhooks do not return editable receipts. Only explicitly mapped targets
// use the bot API. Credentials never come from the notification or its URL.
func (e *Engine) sendBotPost(ctx context.Context, platform, target, text string, body, p map[string]any) (deliveryOutcome, bool) {
	raw := os.Getenv("NXS_ANOMALY_" + strings.ToUpper(platform) + "_BOT_ROOMS")
	if raw == "" {
		return deliveryOutcome{}, false
	}
	var rooms map[string]string
	if json.Unmarshal([]byte(raw), &rooms) != nil {
		return skipped(skipNotConfigured, "invalid bot room mapping"), true
	}
	room := rooms[target]
	if room == "" {
		return deliveryOutcome{}, false
	}
	post := store.ChatPost{Platform: platform, Room: room, Body: text, Group: utils.StrVal(p, "alert_group_id"), Episode: utils.StrVal(p, "episode_id")}
	result := e.botRequest(ctx, &post, body)
	if result.Status == "delivered" {
		savePost(ctx, e.posts, post, utils.StrVal(p, "status"), utils.StrVal(p, "redmine_action"))
	}
	return result, true
}

func (e *Engine) botRequest(ctx context.Context, p *store.ChatPost, body map[string]any) deliveryOutcome {
	method, endpoint, token := http.MethodPost, "", ""
	editing := p.Message != ""
	switch p.Platform {
	case "slack":
		token = os.Getenv("NXS_ANOMALY_SLACK_BOT_TOKEN")
		endpoint = "https://slack.com/api/chat.postMessage"
		body["channel"] = p.Room
		if editing {
			endpoint = "https://slack.com/api/chat.update"
			body["ts"] = p.Message
			if body["blocks"] == nil {
				body["blocks"] = []any{}
			}
		}
	case "mattermost":
		token = os.Getenv("NXS_ANOMALY_MATTERMOST_BOT_TOKEN")
		endpoint = e.deliveryCfg.mattermostPostsURL
		if endpoint == "" {
			return skipped(skipNotConfigured, "Mattermost HTTPS URL required")
		}
		attachments := body["attachments"]
		if attachments == nil {
			attachments = []any{}
		}
		body = map[string]any{"channel_id": p.Room, "message": body["text"], "props": map[string]any{"attachments": attachments}}
		if editing {
			method = http.MethodPut
			endpoint += "/" + url.PathEscape(p.Message)
			body["id"] = p.Message
		}
	case "max":
		token = e.deliveryCfg.MaxToken
		method = http.MethodPut
		endpoint = "https://platform-api2.max.ru/messages?message_id=" + url.QueryEscape(p.Message)
	case "telegram":
		token = e.deliveryCfg.TelegramToken
		endpoint = "https://api.telegram.org/bot" + token + "/editMessageText"
	default:
		return skipped(skipNotConfigured, "unknown platform")
	}
	if token == "" {
		return skipped(skipNotConfigured, "bot token required")
	}
	if result, refused := e.deliveryCfg.Channels.checkOutboundPolicy(p.Platform, endpoint); refused {
		return result
	}
	if p.Platform == "mattermost" && checkWebhookURL(ctx, endpoint, e.deliveryCfg.ssrfGuardFor(p.Platform)) != nil {
		return skipped(skipBlockedDestination, "blocked Mattermost URL")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	raw, err := json.Marshal(body)
	if err != nil {
		return failed("chat", "invalid message", 0, "")
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(raw))
	if err != nil {
		return skipped(skipNotConfigured, "invalid bot endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	switch p.Platform {
	case "max":
		req.Header.Set("Authorization", token)
	case "slack", "mattermost":
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := *e.deliveryCfg.clientFor(p.Platform)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return failed(p.Platform, "bot request failed", 0, "")
	}
	defer func() { _ = resp.Body.Close() }()
	var reply struct {
		OK, Success         bool
		ID, TS, Description string
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&reply)
	if p.Platform == "telegram" && resp.StatusCode == 400 && strings.Contains(reply.Description, "message is not modified") {
		return delivered(p.Platform, 200, "")
	}
	if resp.StatusCode/100 != 2 {
		return httpOutcome(p.Platform, resp.StatusCode, "", "", resp.Header.Get("Retry-After"))
	}
	accepted := reply.OK
	switch p.Platform {
	case "max":
		accepted = reply.Success
	case "mattermost":
		accepted = reply.ID != ""
	case "slack":
		accepted = reply.OK && (editing || reply.TS != "")
	}
	if err != nil || !accepted {
		return failed(p.Platform, "invalid bot response or provider refusal", resp.StatusCode, "")
	}
	if !editing {
		p.Message = reply.ID
		if p.Platform == "slack" {
			p.Message = reply.TS
		}
	}
	return delivered(p.Platform, resp.StatusCode, "")
}

func (e *Engine) syncChatPosts(ctx context.Context) {
	db := e.posts
	if db == nil {
		return
	}
	var jobs []store.ChatPost
	limit := max(1, min(8, e.deliveryCfg.DeliveryConcurrency))
	for range limit {
		p, err := db.ClaimChatPost(ctx)
		if err != nil {
			slog.Warn("chat_claim_failed")
			break
		}
		if p.ID == 0 {
			break
		}
		jobs = append(jobs, p)
	}
	runBounded(jobs, limit, func(p store.ChatPost) (bool, bool) {
		success, expired := e.updateChatPost(ctx, p)
		if !success {
			slog.Warn("chat_edit_failed", "platform", p.Platform, "attempt", p.Attempts)
		}
		if db.FinishChatPost(ctx, p, success, expired) != nil {
			slog.Warn("chat_edit_commit_failed")
		}
		return success, true
	})
}

func (e *Engine) updateChatPost(ctx context.Context, p store.ChatPost) (bool, bool) {
	raw, err := e.store.GetItem(ctx, "alert_groups", p.Group)
	if err != nil || raw == nil {
		return false, false
	}
	g := model.WrapAlertGroup(raw)
	expired := g.EpisodeID() != p.Episode
	status := g.Status()
	if expired {
		status = "superseded"
	}
	text := "• " + strings.ToUpper(status)
	payload := map[string]any{"alert_group_id": p.Group, "episode_id": p.Episode, "status": status}
	if !expired {
		g.CopyEpisodeLinks(payload)
	} else {
		payload["alert_group_id"] = ""
	}
	var issueTitle, issueURL string
	if !expired && p.Marker != "" && e.redmine != nil {
		d, err := e.redmine.ReadRedmine(ctx, p.Marker)
		if err != nil {
			return false, false
		}
		if d.Status != "" {
			a := boundMessage{TelegramAction: store.TelegramAction{Group: p.Group, Episode: p.Episode, Destination: utils.StrVal(payload, "redmine_action")}, dispatch: d}
			issueTitle, issueURL = a.issueStatus()
			text += "\n📋 " + issueTitle
			if issueURL != "" && p.Platform != "telegram" {
				text += " " + issueURL
				delete(payload, "redmine_action")
			}
			issueTitle = "📋 " + issueTitle
		}
	}
	text += "\n\n" + p.Body
	var body map[string]any
	switch p.Platform {
	case "telegram":
		if p.Recipient != "" {
			user, err := e.store.GetItem(ctx, "users", p.Recipient)
			if err != nil {
				return false, false
			}
			if utils.StrVal(user, "telegram_id") != p.Room {
				return true, true
			}
		}
		id, err := strconv.ParseInt(p.Message, 10, 64)
		if err != nil {
			return false, false
		}
		opts := telegramShiftOptions{status: status, episode: p.Episode, issue: p.Action, issueTitle: issueTitle, issueURL: issueURL, runbook: utils.StrVal(payload, "runbook_url"), dashboard: utils.StrVal(payload, "dashboard_url"), panel: utils.StrVal(payload, "panel_url"), acknowledged: g.IsAcknowledged()}
		body = telegramMessageWithActions(p.Room, text, p.Group, opts, e.PublicURL())
		body["message_id"] = id
		if expired || g.IsResolved() {
			var rows []any
			if !expired {
				rows = append(rows, TelegramUndoRow("unresolve", ButtonTarget(p.Group, p.Episode)))
			}
			if rows == nil {
				rows = []any{}
			}
			body["reply_markup"] = map[string]any{"inline_keyboard": rows}
		}
	case "max":
		user, err := e.store.GetItem(ctx, "users", p.Recipient)
		if err != nil {
			return false, false
		}
		if utils.StrVal(user, "max_id") != p.Room {
			return true, true
		}
		group := p.Group
		if expired || g.IsResolved() {
			group = ""
		}
		body = maxPayload(p.Recipient, utils.TruncateRunes(text, 4096), group, p.Episode, payload)
		body["notify"] = false
		if group == "" {
			body["attachments"] = []any{}
		}
	default:
		body = e.webhookCard(p.Platform, text, payload)
	}
	return e.botRequest(ctx, &p, body).Status == "delivered", expired
}
