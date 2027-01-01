package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

const runbooksLabel = "🔍 Runbooks"

func ButtonTarget(group, episode string) string {
	if episode == "" {
		return group
	}
	return group + "~" + episode
}

// The platform authenticates the callback. The transaction still checks the
// episode, team, actor and (for issue creation) the exact tracker destination.
func (e *Engine) ChatButton(ctx context.Context, action, target string) (context.Context, string, bool) {
	group, suffix, _ := strings.Cut(target, "~")
	episode, destination, _ := strings.Cut(suffix, "~")
	if group == "" || strings.ContainsAny(target, " \t\r\n") {
		return ctx, "", false
	}
	if action == "issue" {
		if episode == "" || destination == "" || e.redmine == nil {
			return ctx, "", false
		}
		d, err := e.redmine.ReadRedmine(ctx, issueMarker(group, episode, destination))
		if err != nil {
			return ctx, "", false
		}
		b := boundMessage{TelegramAction: store.TelegramAction{Group: group, Episode: episode, Destination: destination}, tapped: true, dispatch: d}
		return context.WithValue(ctx, telegramActionKey{}, b), "issue " + group, true
	}
	cmd, ok := ChatActionCommand(action, group)
	return context.WithValue(ctx, buttonEpisodeKey{}, episode), cmd, ok
}

type buttonEpisodeKey struct{}

func (e *Engine) webhookCard(platform, text string, p map[string]any) map[string]any {
	group, episode := utils.StrVal(p, "alert_group_id"), utils.StrVal(p, "episode_id")
	status := utils.StrVal(p, "status")
	dest := utils.StrVal(p, "redmine_action")
	if episode == "" || e.redmine == nil {
		dest = ""
	}
	return chatCard(platform, text, group, episode, status, utils.StrVal(p, "runbook_url"), dest, e.PublicURL(), e.deliveryCfg.MattermostActionSecret)
}

func chatCard(platform, text, group, episode, status, runbook, dest, publicURL, secret string) map[string]any {
	payload := map[string]any{"text": text}
	mm := platform == "mattermost"
	if group == "" || (mm && (publicURL == "" || secret == "")) {
		return payload
	}
	target := ButtonTarget(group, episode)
	var actions []any
	add := func(verb, label, value, link string) {
		if mm {
			actions = append(actions, mattermostAction(verb, label, value, publicURL, secret))
			return
		}
		button := map[string]any{"type": "button", "action_id": verb, "text": map[string]any{"type": "plain_text", "text": label}}
		if link != "" {
			button["url"] = link
		} else {
			button["value"] = value
		}
		actions = append(actions, button)
	}
	if status == model.StatusResolved {
		add("unresolve", chatGroupActions["unresolve"].label, target, "")
	} else {
		ack := "ack"
		if status == model.StatusAcknowledged {
			ack = "unack"
		}
		add(ack, chatGroupActions[ack].label, target, "")
		add("resolve", chatGroupActions["resolve"].label, target, "")
		if status == model.StatusSilenced {
			add("unsilence", "🔔 Resume", target, "")
		} else {
			for _, minutes := range silenceOptions {
				add(fmt.Sprintf("silence:%d", minutes), silenceLabel(minutes), target, "")
			}
		}
		if dest != "" {
			add("issue", "📋 Create issue", target+"~"+dest, "")
		}
		if runbook != "" {
			add("runbooks", runbooksLabel, target, runbook)
		}
	}
	link := AlertGroupURL(publicURL, group)
	if mm {
		attachment := map[string]any{"actions": actions}
		if link != "" {
			attachment["title"] = "🔗 Open in nxs-anomaly"
			attachment["title_link"] = link
		}
		payload["attachments"] = []any{attachment}
	} else {
		if link != "" {
			add("open_ui", "🔗 Open in nxs-anomaly", "", link)
		}
		payload["blocks"] = []any{map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": utils.TruncateRunes(text, 3000)}}, map[string]any{"type": "actions", "elements": actions}}
	}
	return payload
}
