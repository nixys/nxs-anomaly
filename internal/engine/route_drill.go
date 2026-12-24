package engine

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

// Drills are pure previews. Validate the entire plan, including steps after a
// simulated stop, before allowing any portion of it to be returned.
func drillTrace(plan []RouteEvent, raw any, start time.Time) ([]RouteEvent, error) {
	args, ok := raw.(map[string]any)
	if !ok || args["confirm"] != true {
		return nil, errValidation("confirm the training run explicitly")
	}
	allowed := map[string]bool{}
	for _, id := range strings.Split(os.Getenv("ROUTE_DRILL_USER_IDS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			allowed[id] = true
		}
	}
	if len(allowed) == 0 {
		return nil, errValidation("training is disabled")
	}
	contacted := map[string]time.Time{}
	for _, ev := range plan {
		if ev.Code == StepTriggerWebhook || ev.Code == StepCreateIssue || ev.Code == "unknown_user" || (ev.User != "" && !allowed[ev.User]) {
			return nil, errValidation("training plan contains a forbidden action or recipient")
		}
		if ev.Code == "channel_selected" || ev.Code == "policy_fallback" {
			at := mustParseTime(ev.At)
			if prev, ok := contacted[ev.User]; !ok || at.Before(prev) {
				contacted[ev.User] = at
			}
		}
	}
	parse := func(key string) (time.Time, error) {
		if _, ok := args[key]; !ok {
			return time.Time{}, nil
		}
		at, err := time.Parse(time.RFC3339, utils.StrVal(args, key))
		if err != nil || at.Before(start) {
			return time.Time{}, errValidation("invalid training timestamp: " + key)
		}
		return at.UTC(), nil
	}
	stop, err := parse("stop_at")
	if err != nil {
		return nil, err
	}
	var acks []RouteEvent
	var first, last time.Time
	coordinator := utils.StrVal(args, "coordinator")
	executor := utils.StrVal(args, "executor")
	if coordinator == executor || !allowed[coordinator] || !allowed[executor] {
		return nil, errValidation("choose two different training users")
	}
	for _, role := range []string{"coordinator", "executor"} {
		id := utils.StrVal(args, role)
		ack, err := parse(role + "_ack_at")
		if err != nil {
			return nil, err
		}
		if ack.IsZero() || (!stop.IsZero() && !ack.Before(stop)) {
			continue
		}
		if sent, ok := contacted[id]; !ok || ack.Before(sent) {
			return nil, errValidation("training ACK before notification")
		}
		if first.IsZero() || ack.Before(first) {
			first = ack
		}
		if ack.After(last) {
			last = ack
		}
		acks = append(acks, RouteEvent{At: utils.ToISO(ack), Code: "training_ack", Role: role, User: id})
	}
	var out []RouteEvent
	if len(acks) == 2 {
		stop = last
		out = append(out, RouteEvent{At: utils.ToISO(last), Code: "training_all_ready"})
	} else if !stop.IsZero() {
		out = append(out, RouteEvent{At: utils.ToISO(stop), Code: "training_stopped"})
	}
	if !first.IsZero() {
		out = append(out, RouteEvent{At: utils.ToISO(first), Code: "training_first_ack"})
	}
	out = append(out, acks...)
	for _, ev := range plan {
		if stop.IsZero() || mustParseTime(ev.At).Before(stop) || (len(acks) == 2 && mustParseTime(ev.At).Equal(stop)) {
			out = append(out, ev)
		}
	}
	if len(out) > maxTraceEvents {
		return nil, errValidation("training exceeds 4096 events")
	}
	slices.SortStableFunc(out, func(a, b RouteEvent) int { return mustParseTime(a.At).Compare(mustParseTime(b.At)) })
	return out, nil
}
