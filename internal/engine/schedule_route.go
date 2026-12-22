package engine

import (
	"context"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type scheduleRoute struct {
	primary, outside string
	rule             *restriction
	zone             *time.Location
}

func outsideScheduleID(step map[string]any) string {
	window, _ := step["time_window"].(map[string]any)
	return utils.StrVal(window, "outside_schedule_id")
}

func parseScheduleRoute(step map[string]any) (scheduleRoute, error) {
	r := scheduleRoute{primary: utils.StrVal(step, "schedule_id"), outside: outsideScheduleID(step)}
	if step["time_window"] == nil {
		return r, nil
	}
	raw, _ := step["time_window"].(map[string]any)
	if r.primary == "" || r.outside == "" || r.primary == r.outside {
		return r, errValidation("time_window requires two different schedules")
	}
	zone := utils.StrVal(raw, "timezone")
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		return r, errValidation("time_window requires an IANA timezone")
	}
	rule, err := parseRestriction(raw)
	if err != nil {
		return r, errValidation(err.Error())
	}
	if rule == nil {
		return r, errValidation("time_window requires start and end")
	}
	r.rule, r.zone = rule, loc
	return r, nil
}

func (r scheduleRoute) at(at time.Time) string {
	if r.rule == nil || r.rule.allows(at, r.zone) {
		return r.primary
	}
	return r.outside
}

// Evaluate at step execution, including after WAIT and on every REPEAT.
func stepScheduleID(step map[string]any, at time.Time) string {
	route, err := parseScheduleRoute(step)
	if err != nil {
		return ""
	}
	return route.at(at)
}

// Restrict actual gaps to the union of the intervals using this schedule.
// Start at the exact gap boundary, then check every possible wall-clock
// minute transition, including repeated or skipped hours during DST.
func routedGaps(id string, gaps []scheduleSegment, routes []scheduleRoute) []scheduleSegment {
	if len(routes) == 0 || slices.ContainsFunc(routes, func(r scheduleRoute) bool { return r.rule == nil }) {
		return gaps
	}
	var result []scheduleSegment
	for _, gap := range gaps {
		for at := gap.Start; at.Before(gap.End); {
			end := at.Truncate(time.Minute).Add(time.Minute)
			if end.After(gap.End) {
				end = gap.End
			}
			if slices.ContainsFunc(routes, func(r scheduleRoute) bool { return r.at(at) == id }) {
				if n := len(result); n > 0 && result[n-1].End.Equal(at) {
					result[n-1].End = end
				} else {
					result = append(result, scheduleSegment{Start: at, End: end})
				}
			}
			at = end
		}
	}
	return result
}

func (e *Engine) setScheduleRoute(ctx context.Context, step, input map[string]any) error {
	route, err := parseScheduleRoute(input)
	if err != nil {
		return err
	}
	primary, err := e.GetItem(ctx, "schedules", route.primary)
	if err != nil {
		return err
	}
	outside, err := e.GetItem(ctx, "schedules", route.outside)
	if err != nil {
		return err
	}
	if utils.StrVal(primary, "team_id") != utils.StrVal(outside, "team_id") && !authz.FromContext(ctx).Can(authz.ActionAdmin) {
		return errForbidden("only administrators can route between teams")
	}
	if !utils.BoolVal(step, "allow_uncovered", false) {
		now := utils.UTCNow()
		for _, sched := range []map[string]any{primary, outside} {
			known, err := e.scheduleRoster(ctx, sched)
			if err != nil {
				return err
			}
			id := utils.StrVal(sched, "id")
			gaps := scheduleGaps(sched, now, now.Add(coverageCheckWindow), known)
			if relevant := routedGaps(id, gaps, []scheduleRoute{route}); len(relevant) > 0 {
				return errValidation("schedule " + id + " has a coverage gap at " + utils.ToISO(relevant[0].Start) + "; fix it or set allow_uncovered=true")
			}
		}
	}
	step["time_window"] = map[string]any{
		"timezone": route.zone.String(), "days": toAnySlice(route.rule.days),
		"start": formatClockMinute(route.rule.startMinute), "end": formatClockMinute(route.rule.endMinute),
		"outside_schedule_id": route.outside,
	}
	return nil
}
