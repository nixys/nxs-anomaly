package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) Quality(ctx context.Context, id string, p map[string]any, write bool) (map[string]any, error) {
	a := authz.FromContext(ctx)
	if a.Kind != authz.KindUser || a.Mobile || !a.Can(authz.ActionRead) || write && !a.Can(authz.ActionRespond) || e.quality == nil {
		return nil, errForbidden("team session required")
	}
	g, err := e.GetItem(ctx, "alert_groups", id)
	if err != nil {
		return nil, err
	}
	i, err := e.GetItem(ctx, "integrations", utils.StrVal(g, "integration_id"))
	if err != nil {
		return nil, err
	}
	team, ep := utils.StrVal(i, "team_id"), utils.StrVal(p, "episode_id")
	if team == "" || !a.MayAccessTeam(team) {
		return nil, errForbiddenTeam("episode")
	}
	if ep == "" {
		return nil, errValidation("episode required")
	}
	if !write {
		items, err := e.quality.QualityHistory(ctx, team, id, ep)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	}
	raw, err := json.Marshal(p)
	var v store.EpisodeQuality
	if err != nil || json.Unmarshal(raw, &v) != nil || v.Revision < 0 || v.Revision >= 2147483647 || !slices.Contains([]string{"action", "warning", "false_positive", "duplicate", "unknown"}, v.Category) || v.FirstUseful && v.Category != "action" && v.Category != "warning" {
		return nil, errValidation("invalid episode classification")
	}
	v.Team, v.Group, v.Episode, v.At, v.Author = team, id, ep, utils.UTCNow(), a.ID
	v.Revision++
	audit := e.buildAuditEvent(ctx, AuditUpdate, "episode_quality", ep, map[string]any{"team_id": team, "revision": v.Revision, "category": v.Category})
	ok, err := e.quality.SaveQuality(ctx, v, audit)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errValidation("refresh episode and revision")
	}
	return map[string]any{"items": []store.EpisodeQuality{v}}, nil
}
