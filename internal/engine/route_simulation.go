package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type RouteEvent struct {
	At       string `json:"at"`
	Due      string `json:"due,omitempty"`
	Code     string `json:"code"`
	Step     int    `json:"step,omitempty"`
	User     string `json:"user_id,omitempty"`
	Channel  string `json:"channel,omitempty"`
	Schedule string `json:"schedule_id,omitempty"`
	Role     string `json:"role,omitempty"`
}

type RouteSample struct {
	At        string       `json:"at"`
	Current   []RouteEvent `json:"current"`
	Candidate []RouteEvent `json:"candidate,omitempty"`
	Changed   bool         `json:"changed"`
}
type RouteSimulation struct {
	Versions    map[string]string `json:"versions"`
	RouteReason string            `json:"route_reason"`
	RouteID     string            `json:"route_id"`
	ChainID     string            `json:"chain_id"`
	Samples     []RouteSample     `json:"samples"`
}

const maxTraceEvents = 4096

func routeCollections() []string {
	return []string{"integrations", "escalation_chains", "schedules", "teams", "users", "maintenance_windows"}
}

// SimulateRoute accepts only saved chains. The caller cannot inject templates,
// addresses, or arbitrary actions. The snapshot is read once for both sides.
func (e *Engine) SimulateRoute(ctx context.Context, id string, input map[string]any) (*RouteSimulation, error) {
	actor := authz.FromContext(ctx)
	if !actor.Can(authz.ActionAdmin) || actor.TeamScoped {
		return nil, errForbiddenTeam("integrations")
	}
	if v, exists := input["fail_first"]; exists {
		if _, ok := v.(bool); !ok {
			return nil, errValidation("fail_first must be a boolean")
		}
	}
	for _, key := range []string{"status", "candidate_chain_id"} {
		if v, exists := input[key]; exists {
			if _, ok := v.(string); !ok {
				return nil, errValidation(key + " must be a string")
			}
		}
	}
	times, err := simulationTimes(input)
	if err != nil {
		return nil, err
	}
	payload, ok := input["event"].(map[string]any)
	if !ok {
		return nil, errValidation("event must be an object")
	}
	state, err := e.store.ReadCollections(ctx, routeCollections())
	if err != nil {
		return nil, err
	}
	integration := state.Integrations[id]
	if integration == nil || softDeleted(integration) {
		return nil, errNotFound("integration not found")
	}
	route, err := selectRoute(integration, payload)
	if err != nil {
		return nil, errValidation("missing default route")
	}
	chainID := utils.StrVal(route, "escalation_chain_id")
	candidate := utils.StrVal(input, "candidate_chain_id")
	if _, drill := input["training"]; drill && (candidate != "" || input["until"] != nil || utils.BoolVal(input, "fail_first", false)) {
		return nil, errValidation("training requires one plan at a single time")
	}
	if candidate != "" {
		chain := state.EscalationChains[candidate]
		if chain == nil || softDeleted(chain) || utils.StrVal(chain, "team_id") != utils.StrVal(integration, "team_id") {
			return nil, errValidation("candidate must be a saved chain in this team")
		}
	}
	versions := map[string]string{}
	for name, data := range map[string]any{
		"service": integration["technical_service"], "rules": []any{integration["routes"], integration["pipeline"], state.EscalationChains[chainID], state.EscalationChains[candidate]},
		"teams": state.Teams, "calendar": []any{state.Schedules, state.MaintenanceWindows},
		"policies": []any{integration["notification_policy"], integration["legacy_pool"], state.Users},
	} {
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		versions[name] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	result := &RouteSimulation{Versions: versions, RouteID: utils.StrVal(route, "id"), ChainID: chainID}
	result.RouteReason = "route_matched"
	if utils.BoolVal(route, "is_default", false) {
		result.RouteReason = "default_route"
	}
	payload = utils.CloneMap(payload)
	dropped, err := e.applyAlertPipeline(integration, payload)
	if err != nil {
		return nil, err
	}
	status := utils.StrVal(input, "status")
	if status == "" {
		status = model.StatusOpen
		labels, _ := utils.CoerceLabelMap(payload["labels"])
		if resolvedStatuses[strings.ToLower(strDefault(utils.StrVal(payload, "status"), labels["status"]))] {
			status = model.StatusResolved
		}
	}
	switch status {
	case model.StatusOpen, model.StatusSilenced, model.StatusAcknowledged, model.StatusResolved:
	default:
		return nil, errValidation("unsupported group status")
	}
	channels := requestedAlertChannels(payload)
	budget := maxTraceEvents
	for _, at := range times {
		sample := RouteSample{At: utils.ToISO(at)}
		simulate := func(chain string, fail bool) ([]RouteEvent, error) {
			if dropped {
				return []RouteEvent{{At: sample.At, Code: "dropped_by_pipeline"}}, nil
			}
			group := model.WrapAlertGroup(map[string]any{"integration_id": id, "escalation_chain_id": chain, "status": status})
			group.SetNotificationChannels(channels)
			events, err := e.traceChain(state, group, at, fail, budget)
			budget -= len(events)
			return events, err
		}
		sample.Current, err = simulate(chainID, false)
		if err != nil {
			return nil, err
		}
		if raw, ok := input["training"]; ok {
			sample.Current, err = drillTrace(sample.Current, raw, at)
			if err != nil {
				return nil, err
			}
		}
		if candidate != "" || utils.BoolVal(input, "fail_first", false) {
			sample.Candidate, err = simulate(strDefault(candidate, chainID), utils.BoolVal(input, "fail_first", false))
			if err != nil {
				return nil, err
			}
			sample.Changed = !slices.Equal(sample.Current, sample.Candidate)
		}
		result.Samples = append(result.Samples, sample)
	}
	return result, nil
}

func simulationTimes(input map[string]any) ([]time.Time, error) {
	start, err := time.Parse(time.RFC3339, utils.StrVal(input, "at"))
	if err != nil {
		return nil, errValidation("at must be RFC3339")
	}
	start = start.UTC().Truncate(time.Second)
	if _, ok := input["until"]; !ok {
		return []time.Time{start}, nil
	}
	end, err := time.Parse(time.RFC3339, utils.StrVal(input, "until"))
	if err != nil || !end.After(start) || end.Sub(start) > 24*time.Hour {
		return nil, errValidation("until must be after at and within 24 hours")
	}
	var times []time.Time
	for at := start; at.Before(end); at = at.Add(time.Minute) {
		times = append(times, at)
	}
	return times, nil
}

// traceChain walks a local cursor. Never invoke worker actions, even on a copy
// of State: adapters may perform I/O outside that copy.
func (e *Engine) traceChain(state *store.State, g model.AlertGroup, at time.Time, failFirst bool, budget int) ([]RouteEvent, error) {
	stop := func(code string) ([]RouteEvent, error) { return []RouteEvent{{At: utils.ToISO(at), Code: code}}, nil }
	if budget <= 0 {
		return nil, errValidation("simulation exceeds 4096 events; shorten the interval")
	}
	if g.Status() != model.StatusOpen {
		return stop(g.Status())
	}
	if activeMaintenance(state.MaintenanceWindows, g.IntegrationID(), at) != nil {
		return stop("maintenance")
	}
	chain := state.EscalationChains[g.EscalationChainID()]
	steps, _ := chain["steps"].([]any)
	if len(steps) == 0 {
		return stop("missing_chain")
	}
	var events []RouteEvent
	repeats := g.RepeatCount()
	for i := g.CurrentStep(); i < len(steps); i++ {
		if i < 0 || len(events) >= budget {
			return nil, errValidation("invalid repeat or simulation exceeds 4096 events")
		}
		step, _ := steps[i].(map[string]any)
		d := e.decideStep(state, g, step, at)
		kind := utils.StrVal(step, "kind")
		ev := RouteEvent{At: utils.ToISO(at), Step: i + 1, Code: kind, Schedule: d.schedule, Role: d.role}
		if !d.due.IsZero() {
			ev.Due = utils.ToISO(d.due)
		}
		if d.gap != "" {
			ev.Code = d.gap
		}
		if d.source != "" && d.source != sourceNone {
			ev.Code = d.source
		}
		events = append(events, ev)
		switch kind {
		case StepResolve:
			return events, nil
		case StepWait:
			at = d.due
		case StepRepeat:
			repeats++
			if repeats > maxInt(utils.IntVal(step, "max_repeat_count"), 1) {
				events[len(events)-1].Code = "escalation_repeat_exhausted"
				events[len(events)-1].Due = ""
				return events, nil
			}
			at = d.due
			i = utils.IntVal(step, "from_position") - 1
		}
		for _, uid := range d.recipients {
			user := state.Users[uid]
			ev.User = uid
			ev.At = utils.ToISO(at)
			ev.Channel = ""
			if user == nil {
				ev.Code = "unknown_user"
				events = append(events, ev)
			} else {
				policy := userPolicySteps(user, d.policy)
				personal := len(policy) > 0
				if !personal {
					targets, missing := notificationTargets(state, g, user)
					for _, channel := range missing {
						ev.Code = "channel_no_target"
						ev.Channel = channel
						events = append(events, ev)
					}
					for _, target := range targets {
						policy = append(policy, policyStep{Channel: utils.StrVal(target, "type"), Target: utils.StrVal(target, "target")})
					}
				}
				when := at
				for j, p := range policy {
					ev.At = utils.ToISO(when)
					ev.Channel = p.Channel
					ev.Code = "channel_selected"
					if j > 0 && personal {
						ev.Code = "policy_fallback"
					}
					if _, ok := resolveChannelTarget(user, p.Channel, p.Target); !ok {
						ev.Code = "policy_step_no_target"
					} else if failFirst {
						ev.Code = "simulated_failure"
						failFirst = false
					}
					events = append(events, ev)
					when = when.Add(time.Duration(p.WaitMinutes) * time.Minute)
				}
			}
			if len(events) > budget {
				return nil, errValidation("simulation exceeds 4096 events; shorten the interval")
			}
		}
	}
	return events, nil
}
