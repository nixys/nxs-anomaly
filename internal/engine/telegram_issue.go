package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type manualTap struct {
	initiator string
	service   map[string]any
	binding   store.TelegramAction
}

type telegramActionKey struct{}

type boundMessage struct {
	store.TelegramAction
	dispatch store.RedmineDispatch
	tapped   bool
}

func (e *Engine) telegramIssueToken(n model.Notification) string {
	p := n.Payload()
	if e.redmine == nil || utils.StrVal(p, "redmine_action") == "" || utils.StrVal(p, "episode_id") == "" || utils.StrVal(p, "status") == model.StatusResolved {
		return ""
	}
	return n.ID()
}

// Bind only to Telegram's actual receipt, including the numeric chat for aliases.
func (o telegramShiftOptions) telegramReceipt(ctx context.Context, group string) func([]byte) {
	return func(raw []byte) {
		if o.ledger == nil || o.episode == "" || group == "" {
			return
		}
		var r struct {
			OK     bool
			Result struct {
				Message int64 `json:"message_id"`
				Chat    struct {
					ID   int64
					Type string
				}
			}
		}
		if json.Unmarshal(raw, &r) != nil || !r.OK || r.Result.Message <= 0 || r.Result.Chat.ID == 0 {
			slog.Warn("telegram_action_receipt_missing")
			return
		}
		a := store.TelegramAction{Chat: strconv.FormatInt(r.Result.Chat.ID, 10), Message: r.Result.Message, Action: o.issue, Group: group, Episode: o.episode, Destination: o.destination}
		if r.Result.Chat.Type == "private" {
			a.Recipient = o.recipient
		}
		if err := o.ledger.BindTelegram(ctx, a); err != nil {
			slog.Warn("telegram_action_binding_failed")
		}
		savePost(ctx, o.posts, store.ChatPost{Group: group, Episode: o.episode, Platform: "telegram", Room: a.Chat, Message: strconv.FormatInt(a.Message, 10), Body: o.original, Recipient: a.Recipient, Action: a.Action}, o.status, o.destination)
	}
}

// Callback data alone is never authorization. Read the receipt before the
// ChatOps transaction and recheck the episode under its group lock.
func (e *Engine) TelegramCommand(ctx context.Context, chat string, message int64, data string) (context.Context, string, bool) {
	raw, episode, _ := strings.Cut(data, "~")
	cmd, ok := ParseTelegramCallbackData(raw)
	if parts := strings.Fields(cmd); ok && len(parts) > 1 {
		switch parts[0] {
		case "bulk":
			if raw != "bulk:ack" && raw != "bulk:silence:60" {
				return ctx, "", false
			}
			ctx = context.WithValue(ctx, telegramBulkKey{}, data)
		case "ack", "resolve", "unack", "unresolve", "silence", "unsilence":
			ctx = context.WithValue(ctx, buttonEpisodeKey{}, episode)
		}
	}
	issue := strings.HasPrefix(data, "issue:")
	if e.redmine == nil || message == 0 || chat == "" {
		return ctx, cmd, ok && !issue
	}
	a, err := e.redmine.TelegramBinding(ctx, chat, message)
	if err != nil {
		return ctx, "", false
	}
	if a.Group == "" {
		return ctx, cmd, ok && !issue
	}
	if episode != "" && episode != a.Episode {
		return ctx, "", false
	}
	ctx = context.WithValue(ctx, buttonEpisodeKey{}, a.Episode)
	b := boundMessage{TelegramAction: a, tapped: issue}
	if issue {
		if a.Action == "" || data != "issue:"+a.Action {
			return ctx, "", false
		}
		cmd, ok = "issue "+a.Group, true
	}
	if a.Action != "" {
		b.dispatch, err = e.redmine.ReadRedmine(ctx, issueMarker(a.Group, a.Episode, a.Destination))
		if err != nil && issue {
			return ctx, "", false
		}
	}
	return context.WithValue(ctx, telegramActionKey{}, b), cmd, ok
}

func (d boundMessage) issueStatus() (string, string) {
	switch d.dispatch.Status {
	case "created":
		if d.dispatch.ID > 0 {
			return fmt.Sprintf("Redmine #%d", d.dispatch.ID), fmt.Sprintf("%s/issues/%d", d.dispatch.Base, d.dispatch.ID)
		}
	case "unknown":
		return "Review required", d.dispatch.Base + "/issues?status_id=*&description=" + url.QueryEscape("~"+issueMarker(d.Group, d.Episode, d.Destination))
	case "forbidden":
		return "Access denied", ""
	case "invalid":
		return "Check fields", ""
	case "unavailable":
		return "Redmine unavailable", ""
	case "sending":
		return "Creating…", ""
	}
	if d.tapped {
		return "Creating…", ""
	}
	return "Create issue", ""
}

func (e *Engine) manualIssue(ctx context.Context, state *store.State, channel map[string]any, actor authz.Actor, args []string) (map[string]any, error) {
	a, ok := ctx.Value(telegramActionKey{}).(boundMessage)
	if !ok || !a.tapped || len(args) != 1 || args[0] != a.Group || actor.Kind != authz.KindUser || actor.ID == "" || a.Recipient != "" && actor.ID != a.Recipient {
		return nil, errForbidden("linked chat user required")
	}
	g, err := getGroupOrError(state, a.Group)
	if err != nil {
		return nil, err
	}
	if err := guardChatopsGroupCommand(state, channel, actor, g); err != nil {
		return nil, err
	}
	integration := state.Integrations[g.IntegrationID()]
	svc, _ := integration["technical_service"].(map[string]any)
	step := manualRedmine(svc, utils.StrVal(integration, "team_id"))
	if g.IsResolved() || a.Episode == "" || a.Episode != g.EpisodeID() || step == nil || redmineDestination(step) != a.Destination || utils.StrVal(g.Raw(), "redmine_action") != a.Destination {
		return nil, errForbidden("stale Redmine action")
	}
	if a.dispatch.Status == "" {
		step["manual"] = manualTap{actor.ID, svc, a.TelegramAction}
		e.executeCreateIssue(state, g, step, utils.ToISO(utils.UTCNow()))
	}
	text, _ := a.issueStatus()
	g.AppendLogBy(actor, "redmine_action", text, map[string]any{"episode_id": a.Episode, "marker": issueMarker(a.Group, a.Episode, a.Destination)})
	return map[string]any{"text": text, "alert_group": g.Raw()}, nil
}

func (e *Engine) TelegramActionMarkup(ctx context.Context, response map[string]any) map[string]any {
	a, ok := ctx.Value(telegramActionKey{}).(boundMessage)
	raw, _ := response["alert_group"].(map[string]any)
	if !ok || raw == nil {
		return nil
	}
	g := model.WrapAlertGroup(raw)
	if g.IsResolved() || g.EpisodeID() != a.Episode {
		return nil
	}
	title, link := a.issueStatus()
	o := telegramShiftOptions{
		status: g.Status(), episode: a.Episode, issue: a.Action,
		issueTitle: "📋 " + title, issueURL: link,
		acknowledged: g.IsAcknowledged(),
		runbook:      utils.StrVal(raw, "runbook_url"), panel: utils.StrVal(raw, "panel_url"), dashboard: utils.StrVal(raw, "dashboard_url"),
	}
	markup, _ := telegramMessageWithActions(a.Chat, "", a.Group, o, e.PublicURL())["reply_markup"].(map[string]any)
	return markup
}

// A failed Telegram edit must never turn a completed issue into a new POST.
// The next tap can always read the durable result.
func (e *Engine) refreshIssueButton(ctx context.Context, action string, p map[string]any) {
	if e.redmine == nil || e.deliveryCfg.TelegramToken == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	a, err := e.redmine.TelegramReceipt(ctx, action)
	marker := utils.StrVal(p, "marker")
	if err != nil || marker != issueMarker(a.Group, a.Episode, a.Destination) {
		return
	}
	d, err := e.redmine.ReadRedmine(ctx, marker)
	if err != nil || d.Status == "" || d.Status == "sending" {
		return
	}
	raw, err := e.store.GetItem(ctx, "alert_groups", a.Group)
	if err != nil || utils.StrVal(raw, "redmine_action") != a.Destination {
		return
	}
	ctx = context.WithValue(ctx, telegramActionKey{}, boundMessage{TelegramAction: a, dispatch: d})
	markup := e.TelegramActionMarkup(ctx, map[string]any{"alert_group": raw})
	if markup == nil {
		return
	}
	endpoint := "https://api.telegram.org/bot" + e.deliveryCfg.TelegramToken + "/editMessageReplyMarkup"
	status, _ := postWebhook(ctx, e.deliveryCfg.clientFor("telegram"), endpoint, map[string]any{"chat_id": a.Chat, "message_id": a.Message, "reply_markup": markup}, false)
	if status != "delivered" {
		slog.Warn("telegram_issue_edit_failed")
	}
}
