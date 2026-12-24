package engine

import (
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

// stepDecision is the read-only part of advancing a chain. Only the worker
// applies the result to the group, creates jobs and emits analytics.
type stepDecision struct {
	recipients             []string
	policy, reason         string
	gap, message           string
	schedule, source, role string
	due                    time.Time
}

func (e *Engine) decideStep(state *store.State, g model.AlertGroup, step map[string]any, at time.Time) stepDecision {
	d := stepDecision{policy: "default"}
	switch utils.StrVal(step, "kind") {
	case StepWait:
		d.due = at.Add(time.Duration(utils.IntVal(step, "delay_minutes")) * time.Minute)
	case StepRepeat:
		d.due = at.Add(time.Duration(utils.IntVal(step, "cooldown_minutes")) * time.Minute)
	case StepNotifyUser:
		d.reason = "direct user notification"
		d.policy = normalizePolicyName(utils.StrVal(step, "notify_policy"))
		d.recipients = anyToStringSlice(step["user_ids"])
	case StepNotifySchedule:
		d.reason = "on-call schedule notification"
		d.schedule = stepScheduleID(step, at)
		sched := state.Schedules[d.schedule]
		d.role = dutyRole(sched)
		if matchesDuty(step, sched) {
			d.recipients, d.source = resolveScheduleAt(sched, at)
		} else {
			d.source = "role_mismatch"
		}
		if len(d.recipients) == 0 {
			d.gap, d.message = "schedule_gap", "No active user found in current schedule window"
		}
	case StepNotifyTeam:
		d.reason = "team escalation notification"
		team := state.Teams[utils.StrVal(step, "team_id")]
		d.recipients = anyToStringSlice(team["member_ids"])
		if len(d.recipients) == 0 {
			d.gap, d.message = "team_empty", "Team escalation step has no members"
		}
	case StepNotifyEmergency:
		d.reason = "emergency escalation notification"
		d.recipients = e.emergencyUserIDs(state, g, utils.StrVal(step, "user_id"))
		if len(d.recipients) == 0 {
			d.gap, d.message = "emergency_missing", "Emergency escalation step has no configured user"
		}
	case StepNotifyDutyUsers:
		d.reason = "duty user notification"
		d.recipients = e.electDutyUsers(state, step)
		if len(d.recipients) == 0 {
			d.gap, d.message = "no_duty_users", "No on-duty users available for this escalation step"
		}
	}
	return d
}
