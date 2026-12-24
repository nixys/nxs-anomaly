package engine

import (
	"context"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func setCoordinatorRole(dst, input map[string]any) error {
	v, ok := input["coordinator_role"]
	if !ok || v == "" {
		return nil
	}
	role, ok := v.(string)
	if !ok || !dutyRoleName.MatchString(role) {
		return errValidation("invalid coordinator_role")
	}
	dst["coordinator_role"] = role
	return nil
}

// Rules select a duty, never a user supplied by the incoming event.
// Multiple active people require an explicit choice, independent of map order.
func coordinatorSuggestion(state *store.State, integration, route map[string]any, at time.Time) map[string]any {
	team := utils.StrVal(integration, "team_id")
	if team == "" {
		return nil
	}
	service, _ := integration["technical_service"].(map[string]any)
	role, source := "coordinator", "team"
	if r := utils.StrVal(service, "coordinator_role"); r != "" {
		role, source = r, "service"
	}
	if r := utils.StrVal(route, "coordinator_role"); r != "" {
		role, source = r, "route"
	}
	out := map[string]any{"source": source, "duty_role": role}
	members := anyToStringSlice(state.Teams[team]["member_ids"])
	var selected string
	for _, sched := range state.Schedules {
		if utils.StrVal(sched, "team_id") != team || dutyRole(sched) != role {
			continue
		}
		for _, id := range getScheduleUserIDsAt(sched, at) {
			if state.Users[id] == nil || !slices.Contains(members, id) {
				continue
			}
			if selected != "" && selected != id {
				out["warning"] = "ambiguous"
				return out
			}
			selected = id
		}
	}
	if selected == "" {
		out["warning"] = "gap"
	} else {
		out["user_id"] = selected
	}
	return out
}

// AssignCoordinator persists a decision for this episode only. Calling it with
// an empty user requests the configured duty, without guessing across gaps.
func (e *Engine) AssignCoordinator(ctx context.Context, id, episode, user string) (map[string]any, error) {
	if err := e.authorizeGroupAction(ctx, id); err != nil {
		return nil, err
	}
	actor := authz.FromContext(ctx)
	group, err := e.store.GetItem(ctx, "alert_groups", id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, errNotFound("group not found")
	}
	integrationID := utils.StrVal(group, "integration_id")
	integration, err := e.GetItem(ctx, "integrations", integrationID)
	if err != nil {
		return nil, err
	}
	team := utils.StrVal(integration, "team_id")
	if team == "" {
		return nil, errValidation("assign a team first")
	}
	loads := append(loadGroups(id), loadItems("integrations", integrationID)...)
	loads = append(loads, loadItems("teams", team)...)
	if user != "" {
		loads = append(loads, loadItems("users", user)...)
	} else {
		loads = append(loads, store.LoadSpec{Collection: "schedules", Filters: map[string]any{"team_id": team}}, store.LoadSpec{Collection: "users"})
	}
	returnValue, err := e.store.UpdateCollectionsFiltered(ctx, loads, []string{"alert_groups"}, func(state *store.State) (any, error) {
		g, err := getGroupOrError(state, id)
		if err != nil {
			return nil, err
		}
		integ := state.Integrations[integrationID]
		if g.IntegrationID() != integrationID || utils.StrVal(integ, "team_id") != team || !actor.MayAccessTeam(team) {
			return nil, errForbiddenTeam("integrations")
		}
		if episode == "" || g.EpisodeID() != episode || g.IsResolved() {
			return nil, errValidation("refresh the active episode")
		}
		decision := map[string]any{"source": "manual", "user_id": user}
		if user != "" {
			if state.Users[user] == nil || !slices.Contains(anyToStringSlice(state.Teams[team]["member_ids"]), user) {
				return nil, errValidation("choose a member of this team")
			}
		} else {
			var route map[string]any
			for _, r := range asMaps(integ["routes"]) {
				if utils.StrVal(r, "id") == g.RouteID() {
					route = r
					break
				}
			}
			decision = coordinatorSuggestion(state, integ, route, utils.UTCNow())
			if decision["warning"] != nil {
				return nil, errValidation("coordinator: " + utils.StrVal(decision, "warning"))
			}
		}
		decision["episode_id"] = episode
		g.SetUpdatedAt(utils.ToISO(utils.UTCNow()))
		g.SetCoordinator(decision)
		g.AppendLogBy(actor, "coordinator_assigned", "Coordinator assigned", decision)
		e.auditIn(state, ctx, AuditUpdate, "alert_group", id, decision)
		return g.Raw(), nil
	}, advisoryLock["acknowledge_group"])
	if err != nil {
		return nil, err
	}
	return returnValue.(map[string]any), nil
}
