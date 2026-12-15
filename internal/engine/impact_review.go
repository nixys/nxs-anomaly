package engine

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) ReviewLoss(ctx context.Context, p map[string]any) (map[string]any, error) {
	a := authz.FromContext(ctx)
	if !a.Finance && a.Role != authz.RoleManager && a.Role != authz.RoleAdmin {
		return nil, errForbidden("manager required")
	}
	db, c, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	id := utils.StrVal(p, "outage_id")
	var review impact.Review
	data, err := json.Marshal(p)
	if err != nil || json.Unmarshal(data, &review) != nil || p["actual"] == nil || len(review.Note) > 2000 || !slices.Contains([]string{"", "internal", "provider", "maintenance", "handover", "other"}, review.Cause) {
		return nil, errValidation("invalid review")
	}
	for _, v := range []int64{review.Actual, review.Penalty, review.Recovery} {
		if v < 0 || v > 9007199254740991 {
			return nil, errValidation("invalid amount")
		}
	}
	if !e.AnalyticsSupported() && review.Penalty != 0 {
		return nil, errValidation("SLA penalties require Enterprise")
	}
	review.By = a.ID
	review.At = time.Now().UTC()
	var teams []string
	for _, t := range c.Teams {
		teams = append(teams, t.ID)
	}
	ok, err := db.ReviewLoss(ctx, id, teams, review, e.buildAuditEvent(ctx, AuditUpdate, "impact_review", id, nil))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errNotFound("closed outage required")
	}
	return map[string]any{"review": review}, nil
}
