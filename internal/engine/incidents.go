package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

const pairVersion = "pair-v1"

func pairDecision(c store.Incident, episode string) *store.IncidentEvent {
	for i := len(c.Events) - 1; i >= 0; i-- {
		ev := &c.Events[i]
		if ev.Pair != nil && ev.Pair.Episode == episode && ev.Anchor == c.Episodes[0].Episode {
			return ev
		}
	}
	return nil
}

func (e *Engine) incidentPairs(ctx context.Context, c store.Incident) ([]store.IncidentPair, error) {
	if len(c.Episodes) == 0 || c.Status == "closed" || c.Episodes[0].Team != c.Team {
		return []store.IncidentPair{}, nil
	}
	pairs, err := e.incidents.IncidentPairs(ctx, c.Team, c.Episodes[0])
	return slices.DeleteFunc(pairs, func(p store.IncidentPair) bool { return pairDecision(c, p.Episode) != nil }), err
}

func (e *Engine) Incidents(ctx context.Context, p map[string]any, write bool) (map[string]any, error) {
	a := authz.FromContext(ctx)
	team, id := utils.StrVal(p, "team_id"), utils.StrVal(p, "id")
	if e.incidents == nil || team == "" || a.Kind != authz.KindUser || a.Mobile || !a.MayAccessTeam(team) || !a.Can(authz.ActionRead) || write && !a.Can(authz.ActionRespond) {
		return nil, errForbidden("team session required")
	}
	owner, err := e.GetItem(ctx, "teams", team)
	if err != nil {
		return nil, err
	}
	if (!write && utils.StrVal(p, "map") == "true") || (write && strings.HasPrefix(utils.StrVal(p, "action"), "correlation_")) {
		return e.serviceMap(ctx, team, p, write)
	}
	if !write {
		rows, err := e.incidents.Incidents(ctx, team, id, max(0, utils.IntVal(p, "offset")))
		if err != nil {
			return nil, err
		}
		if utils.StrVal(p, "pairs") == "true" {
			if id == "" || len(rows) != 1 {
				return nil, errNotFound("incident not found")
			}
			pairs, err := e.incidentPairs(ctx, rows[0])
			if err != nil {
				return nil, err
			}
			return map[string]any{"items": rows, "pairs": pairs, "pair_version": pairVersion}, nil
		}
		if utils.StrVal(p, "reviews") == "true" {
			return e.readReviews(ctx, rows, utils.IntVal(p, "review_revision"))
		}
		return map[string]any{"items": rows}, nil
	}
	action := utils.StrVal(p, "action")
	title := strings.TrimSpace(utils.StrVal(p, "title"))
	content := strings.TrimSpace(utils.StrVal(p, "comment"))
	if len(title) > 240 || len(content) > 4000 {
		return nil, errValidation("incident text too long")
	}
	c := store.Incident{Team: team, Participants: []string{}, Episodes: []store.IncidentEpisode{}, Status: "draft"}
	if action == "create" {
		if id != "" || title == "" {
			return nil, errValidation("new incident title required")
		}
		c.ID, c.Title = utils.MakeID("inc"), title
	} else {
		if id == "" {
			return nil, errValidation("incident id required")
		}
		rows, err := e.incidents.Incidents(ctx, team, id, 0)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, errNotFound("incident not found")
		}
		c = rows[0]
		if strings.HasPrefix(action, "review_") {
			return e.changeReview(ctx, c, anyToStringSlice(owner["member_ids"]), p)
		}
		if action == "pair_accept" && len(c.Episodes) > 0 && utils.StrVal(p, "pair_version") == pairVersion {
			prev := pairDecision(c, utils.StrVal(p, "episode_id"))
			if prev != nil && prev.Action == action && prev.Pair.Group == utils.StrVal(p, "group_id") && slices.ContainsFunc(c.Episodes, func(r store.IncidentEpisode) bool { return r.Episode == prev.Pair.Episode }) {
				return map[string]any{"incident": c}, nil
			}
		}
		if c.Revision != utils.IntVal(p, "revision") || (c.Status == "closed" && action != "step_done" && action != "step_retry") {
			return nil, errValidation("refresh active incident")
		}
	}
	event := store.IncidentEvent{At: utils.UTCNow(), Actor: a.ID, Action: action}
	var links []store.IncidentEpisode
	var child *store.Incident
	if action == "pair_accept" || action == "pair_reject" || action == "pair_undo" {
		if utils.StrVal(p, "pair_version") != pairVersion || len(c.Episodes) == 0 {
			return nil, errValidation("refresh proposal")
		}
		event.Version, event.Anchor = pairVersion, c.Episodes[0].Episode
		ep, group := utils.StrVal(p, "episode_id"), utils.StrVal(p, "group_id")
		if action != "pair_accept" && content == "" {
			return nil, errValidation("decision reason required")
		}
		if action == "pair_undo" {
			prev := pairDecision(c, ep)
			if prev == nil || prev.Action != "pair_accept" || prev.Pair.Group != group {
				return nil, errValidation("unknown acceptance")
			}
			event.Pair = prev.Pair
			p = map[string]any{"episodes": []any{ep}}
			action, title = "split", prev.Pair.Service
		} else {
			pairs, err := e.incidentPairs(ctx, c)
			if err != nil {
				return nil, err
			}
			for _, pair := range pairs {
				if pair.Group == group && pair.Episode == ep {
					event.Pair = &pair
					break
				}
			}
			if event.Pair == nil {
				return nil, errValidation("refresh proposal")
			}
			if action == "pair_accept" {
				if event.Pair.Basis == "conflict" || event.Pair.Basis == "independent" {
					return nil, errValidation("counterexample")
				}
				action = "attach"
			}
		}
	}
	switch action {
	case "pair_reject":
	case "step_done", "step_retry":
		if !enterpriseOps {
			return nil, errForbidden("enterprise required")
		}
		idx := slices.IndexFunc(c.Steps, func(s store.ResponseStep) bool { return s.ID == utils.StrVal(p, "step_id") })
		if idx < 0 || c.Steps[idx].CompletedBy != "" {
			return nil, errValidation("open step required")
		}
		step := &c.Steps[idx]
		if action == "step_retry" {
			target := utils.StrVal(p, "coordinator")
			if target == "" {
				target = step.Text
			}
			if step.Kind != "assign" || step.Outcome != "failed" || !slices.Contains(anyToStringSlice(owner["member_ids"]), target) {
				return nil, errValidation("failed assignment and team member required")
			}
			c.Coordinator, step.Owner, step.Outcome = target, target, "retried"
		} else if step.Outcome != "" {
			return nil, errValidation("pending step required")
		}
		step.CompletedBy = a.ID
		event.Detail = c.Steps[idx].ID
	case "create", "attach":
		if action == "create" && utils.StrVal(p, "dashboard") != "" {
			dashboard, err := safeDashboard(utils.StrVal(p, "dashboard"))
			if err != nil {
				return nil, err
			}
			c.Service = strings.TrimSpace(utils.StrVal(p, "service"))
			if c.Service == "" || len(c.Service) > 128 {
				return nil, errValidation("service required")
			}
			event.Detail = dashboard
			break
		}
		group, ep := utils.StrVal(p, "group_id"), utils.StrVal(p, "episode_id")
		if group == "" || ep == "" {
			return nil, errValidation("group and episode required")
		}
		g, err := e.GetItem(ctx, "alert_groups", group)
		if err != nil {
			return nil, err
		}
		if ep != utils.StrVal(g, "episode_id") {
			return nil, errValidation("stale episode")
		}
		integration := utils.StrVal(g, "integration_id")
		i, err := e.GetItem(ctx, "integrations", integration)
		if err != nil {
			return nil, err
		}
		sourceTeam := utils.StrVal(i, "team_id")
		if sourceTeam == "" || event.Pair != nil && sourceTeam != team || !a.MayAccessTeam(sourceTeam) || sourceTeam != team && (action != "attach" || p["cross_team"] != true) {
			return nil, errForbiddenTeam("integrations")
		}
		svc, _ := i["technical_service"].(map[string]any)
		if sourceTeam != team && !slices.Contains(c.RequiredTeams, sourceTeam) {
			c.RequiredTeams = append(c.RequiredTeams, sourceTeam)
		}
		ref := store.IncidentEpisode{Priority: utils.StrVal(svc, "criticality"), Team: sourceTeam, Group: group, Episode: ep, Integration: integration, Service: strDefault(utils.StrVal(svc, "name"), utils.StrVal(i, "name"))}
		links = []store.IncidentEpisode{ref}
		c.Episodes = append(c.Episodes, ref)
		event.Detail = ep
		if action == "create" {
			decision, _ := g["coordinator"].(map[string]any)
			if utils.StrVal(decision, "episode_id") == ep && slices.Contains(anyToStringSlice(owner["member_ids"]), utils.StrVal(decision, "user_id")) {
				c.Coordinator = utils.StrVal(decision, "user_id")
			}
		}
	case "declare", "mitigate", "restore", "close":
		next := map[string]map[string]string{
			"draft":     {"declare": "declared", "close": "closed"},
			"declared":  {"mitigate": "mitigated", "restore": "restored"},
			"mitigated": {"restore": "restored"},
			"restored":  {"close": "closed"},
		}[c.Status][action]
		if next == "" {
			return nil, errValidation("invalid incident transition")
		}
		c.Status = next
	case "comment":
		if content == "" {
			return nil, errValidation("comment required")
		}
		event.Detail = content
	case "assign", "join":
		user := utils.StrVal(p, "user_id")
		if user == "" || !slices.Contains(anyToStringSlice(owner["member_ids"]), user) {
			return nil, errValidation("team member required")
		}
		if action == "assign" {
			c.Coordinator = user
		}
		c.Invited = slices.DeleteFunc(c.Invited, func(id string) bool { return id == user })
		if !slices.Contains(c.Participants, user) {
			c.Participants = append(c.Participants, user)
		}
		event.Detail = user
	case "preview_split", "split":
		ids, err := utils.CoerceStringList(p["episodes"])
		if err != nil || len(ids) == 0 || len(ids) >= len(c.Episodes) {
			return nil, errValidation("select a proper subset of episodes")
		}
		kept := []store.IncidentEpisode{}
		for _, ref := range c.Episodes {
			if slices.Contains(ids, ref.Episode) {
				links = append(links, ref)
			} else {
				kept = append(kept, ref)
			}
		}
		if len(links) != len(ids) {
			return nil, errValidation("unknown or repeated episode")
		}
		if action == "preview_split" {
			return map[string]any{"moving": links, "remaining": kept, "revision": c.Revision}, nil
		}
		if title == "" {
			return nil, errValidation("new incident title required")
		}
		event.Related = utils.MakeID("inc")
		c.Episodes = kept
		child = &store.Incident{RequiredTeams: slices.Clone(c.RequiredTeams), ID: event.Related, Team: team, Title: title, Revision: 1, Status: "draft", Episodes: links, Participants: []string{}, Events: []store.IncidentEvent{{At: event.At, Actor: a.ID, Action: "split_from", Related: c.ID}}}
	default:
		return nil, errValidation("unknown incident action")
	}
	if event.Pair != nil {
		event.Detail = content
	}
	if err := e.applyRunbooks(ctx, &c, event, anyToStringSlice(owner["member_ids"])); err != nil {
		return nil, err
	}
	c.Events = append(c.Events, event)
	c.Revision++
	audit := e.buildAuditEvent(ctx, AuditUpdate, "incident", c.ID, map[string]any{"action": event.Action, "revision": c.Revision, "related_id": event.Related})
	ok, err := e.incidents.SaveIncident(ctx, c, child, links, audit)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errValidation("refresh incident and episode links")
	}
	return map[string]any{"incident": c, "child": child}, nil
}
