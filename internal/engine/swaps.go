package engine

import (
	"context"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

// Swap keeps the request and its resulting override on the same locked row.
func (e *Engine) Swap(ctx context.Context, p map[string]any) (any, error) {
	a := authz.FromContext(ctx)
	team, id := utils.StrVal(p, "team_id"), utils.StrVal(p, "schedule_id")
	if team == "" || id == "" || a.Kind != authz.KindUser || a.Mobile || !a.MayAccessTeam(team) || !a.Can(authz.ActionRespond) {
		return nil, errForbidden("team responder required")
	}
	loads := append(loadItems("schedules", id), loadItems("teams", team)...)
	return e.store.UpdateCollectionsFiltered(ctx, loads, []string{"schedules"}, func(st *store.State) (any, error) {
		s := st.Schedules[id]
		members := anyToStringSlice(st.Teams[team]["member_ids"])
		if s == nil || utils.StrVal(s, "team_id") != team || !slices.Contains(members, a.ID) {
			return nil, errForbidden("schedule membership required")
		}
		action := utils.StrVal(p, "action")
		now := utils.UTCNow()
		reqs := anyList(s["swap_requests"])
		var req map[string]any
		if action == "request" {
			req = map[string]any{"id": utils.MakeID("swap"), "requester": a.ID, "recipient": utils.StrVal(p, "recipient"), "start_at": utils.StrVal(p, "start_at"), "until": utils.StrVal(p, "until"), "status": "pending", "created_at": utils.ToISO(now)}
		} else {
			for _, raw := range reqs {
				r, _ := raw.(map[string]any)
				if utils.StrVal(r, "id") == utils.StrVal(p, "id") {
					req = r
					break
				}
			}
			if req == nil || req["status"] != "pending" {
				return nil, errValidation("request is no longer pending")
			}
		}
		requester, recipient := utils.StrVal(req, "requester"), utils.StrVal(req, "recipient")
		if action != "request" && ((action == "cancel" && requester != a.ID) || (action != "cancel" && recipient != a.ID)) {
			return nil, errForbidden("wrong responder")
		}
		start, err1 := time.Parse(time.RFC3339, utils.StrVal(req, "start_at"))
		end, err2 := time.Parse(time.RFC3339, utils.StrVal(req, "until"))
		switch action {
		case "request", "accept":
			if err1 != nil || err2 != nil || !end.After(start) || !start.After(now) || end.Sub(start) > 31*24*time.Hour || start.After(now.AddDate(1, 0, 0)) || recipient == requester || !slices.Contains(members, recipient) || !slices.Contains(members, requester) {
				return nil, errValidation("invalid shift or recipient")
			}
			for _, seg := range scheduleTimeline(s, start, end) {
				if !slices.Equal(seg.UserIDs, []string{requester}) {
					return nil, errValidation("requester must cover the whole shift alone")
				}
			}
			if action == "accept" {
				ov := appendScheduleOverride(ctx, s, recipient, start, end, "swap "+utils.StrVal(req, "id"), utils.ToISO(now))
				req["status"] = "accepted"
				req["override_id"] = ov["id"]
			} else {
				reqs = slices.DeleteFunc(reqs, func(v any) bool {
					r, _ := v.(map[string]any)
					t, _ := time.Parse(time.RFC3339, utils.StrVal(r, "until"))
					return t.Before(now.AddDate(0, -1, 0))
				})
				if len(reqs) >= 500 {
					return nil, errValidation("too many shift requests")
				}
				s["swap_requests"] = append(reqs, req)
			}
		case "decline":
			req["status"] = "declined"
		case "cancel":
			req["status"] = "cancelled"
		default:
			return nil, errValidation("unknown swap action")
		}
		s["updated_at"] = utils.ToISO(now)
		e.auditIn(st, ctx, AuditUpdate, "schedule", id, map[string]any{"swap": req["id"], "action": action, "recipient": recipient})
		return req, nil
	}, advisoryLock["update_schedule"])
}
