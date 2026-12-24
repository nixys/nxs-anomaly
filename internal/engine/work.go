package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) EpisodeWork(ctx context.Context, p map[string]any, write bool) (map[string]any, error) {
	_, catalog, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	team, currency := utils.StrVal(p, "team_id"), utils.StrVal(p, "currency")
	if e.work == nil || team == "" || !slices.ContainsFunc(catalog.Teams, func(t store.ImpactOption) bool { return t.ID == team }) {
		return nil, errForbiddenTeam("episode work")
	}
	if !impact.ValidCurrency(currency) {
		return nil, errValidation("invalid currency")
	}
	if !write {
		from, err := time.Parse(time.RFC3339, utils.StrVal(p, "from"))
		if err != nil {
			return nil, errValidation("invalid start")
		}
		to, err := time.Parse(time.RFC3339, utils.StrVal(p, "to"))
		if err != nil || !to.After(from) || to.Sub(from) > 366*24*time.Hour {
			return nil, errValidation("invalid work report interval")
		}
		entries, err := e.work.WorkEntries(ctx, team, currency, from, to)
		if err != nil {
			return nil, err
		}
		rows, err := impact.AllocateWork(entries, from, to)
		if err != nil {
			return nil, errValidation(err.Error())
		}
		ids := make([]string, 0, len(rows))
		for id := range rows {
			ids = append(ids, id)
		}
		facts, err := e.work.WorkEpisodes(ctx, team, from, to, ids)
		if err != nil {
			return nil, err
		}
		episodes := map[string]string{}
		for id, v := range facts {
			episodes[id] = v.Group
		}
		for _, entry := range entries {
			v := facts[entry.Episode]
			v.Service, v.Rule, v.Integration, v.Group = entry.Service, entry.Rule, entry.Integration, entry.Group
			facts[entry.Episode] = v
			episodes[entry.Episode] = entry.Group
		}
		var total int64
		for _, row := range rows {
			total += row.Labor + row.Channel
		}
		return map[string]any{"quality": facts, "episodes": episodes, "rows": rows, "entries": entries, "total": total, "currency": currency}, nil
	}
	actor := authz.FromContext(ctx)
	if !actor.Finance && actor.Role != authz.RoleManager && actor.Role != authz.RoleAdmin {
		return nil, errForbidden("manager required")
	}
	if p["estimate"] == true {
		return e.estimateWork(ctx, p)
	}
	raw, err := json.Marshal(p)
	var w impact.WorkEntry
	if err != nil || json.Unmarshal(raw, &w) != nil || !w.Valid() || w.Group == "" || strings.TrimSpace(w.ID) == "" || len(w.ID) > 128 || w.Revision < 0 || w.Revision >= 2147483647 || strings.TrimSpace(w.Source) == "" || len(w.Source) > 240 || w.Start.After(utils.UTCNow()) || w.End.After(utils.UTCNow()) || w.End.Sub(w.Start) > 366*24*time.Hour {
		return nil, errValidation("invalid work entry")
	}
	if w.User != "" {
		if p["hourly"] == nil {
			return nil, errValidation("hourly required")
		}
		owner, err := e.GetItem(ctx, "teams", w.Team)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(anyToStringSlice(owner["member_ids"]), w.User) {
			return nil, errValidation("team member required")
		}
	} else if p["channel"] == nil {
		return nil, errValidation("channel required")
	}
	audit := e.buildAuditEvent(ctx, AuditUpdate, "episode_work", w.ID, map[string]any{"team_id": team, "revision": w.Revision + 1})
	ok, err := e.work.SaveWork(ctx, w, audit)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errValidation("check episode, revision and overlapping rates")
	}
	return map[string]any{"id": w.ID, "revision": w.Revision + 1}, nil
}
