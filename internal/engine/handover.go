package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) badges(ctx context.Context, groups []map[string]any, from, to time.Time) error {
	if e.impactStore == nil || len(groups) == 0 {
		return nil
	}
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, utils.StrVal(g, "id"))
	}
	b, err := e.impactStore.ImpactBadges(ctx, ids, from, to)
	if err != nil {
		return err
	}
	a := authz.FromContext(ctx)
	for i, id := range ids {
		if v, ok := b[id]; ok {
			v.Reached = v.Reached && e.AnalyticsSupported() && (a.Can(authz.ActionRespond) || a.Role == authz.RoleManager || a.Finance)
			groups[i]["business"] = v
		}
	}
	return nil
}

// Reconstruct closed and reopened episodes from the retained group timeline.
func shiftEpisodes(g map[string]any, from, to time.Time) []map[string]any {
	start, _ := utils.ParseDatetime(utils.StrVal(g, "created_at"))
	var ack, closed time.Time
	var out []map[string]any
	add := func() {
		if start.IsZero() || !start.Before(to) || (!closed.IsZero() && closed.Before(from)) {
			return
		}
		row := map[string]any{"id": g["id"], "title": g["title"], "severity": g["severity"], "started": start, "carried": start.Before(from)}
		if !ack.IsZero() && ack.Before(to) {
			row["ack"] = ack
		}
		if !closed.IsZero() && closed.Before(to) {
			row["closed"] = closed
		}
		out = append(out, row)
	}
	for _, raw := range anyList(g["logs"]) {
		l, _ := raw.(map[string]any)
		at, _ := utils.ParseDatetime(utils.StrVal(l, "created_at"))
		if at.IsZero() {
			continue
		}
		switch utils.StrVal(l, "type") {
		case "acknowledged":
			if ack.IsZero() {
				ack = at
			}
		case "resolved":
			if closed.IsZero() {
				closed = at
			}
		case "unresolved":
			if !closed.IsZero() {
				add()
			}
			start, ack, closed = at, time.Time{}, time.Time{}
		}
	}
	if ack.IsZero() {
		ack, _ = utils.ParseDatetime(utils.StrVal(g, "acknowledged_at"))
	}
	if end, _ := utils.ParseDatetime(utils.StrVal(g, "resolved_at")); !end.IsZero() {
		closed = end
	}
	add()
	return out
}

func (e *Engine) shiftReport(ctx context.Context, h store.Handover) (map[string]any, error) {
	return e.scopedShiftReport(ctx, h, []string{h.Team})
}

func (e *Engine) scopedShiftReport(ctx context.Context, h store.Handover, allowed []string) (map[string]any, error) {
	teams, err := e.impactStore.ShiftTeams(ctx, allowed, h.From, h.To)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(teams))
	owners := make(map[string]*store.ShiftTeam, len(teams))
	var count, integrations int
	for i, t := range teams {
		ids = append(ids, t.ID)
		owners[t.ID] = &teams[i]
		count += t.Alerts
		integrations += t.Integrations
	}
	groups, err := e.impactStore.ShiftGroups(ctx, ids, h.From, h.To)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	var carried, closed, noAck, critical, ackSeconds, resolveSeconds int
	for _, g := range groups {
		owner := owners[utils.StrVal(g, "team_id")]
		for _, r := range shiftEpisodes(g, h.From, h.To) {
			r["team_id"], r["team_name"] = owner.ID, owner.Name
			if r["carried"] == true {
				carried++
			}
			if r["severity"] == "critical" {
				critical++
			}
			start := r["started"].(time.Time)
			if at, ok := r["ack"].(time.Time); ok {
				ackSeconds += max(0, int(at.Sub(start).Seconds()))
			} else {
				noAck++
			}
			if end, ok := r["closed"].(time.Time); ok {
				closed++
				resolveSeconds += max(0, int(end.Sub(start).Seconds()))
			} else {
				owner.Open++
			}
			rows = append(rows, r)
		}
	}
	if err = e.badges(ctx, rows, h.From, h.To); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("%s – %s UTC · %d alerts · %d incidents · %d carried in · %d new · %d closed · %d open · %d critical · %d without ACK", h.From.UTC().Format("2006-01-02 15:04"), h.To.UTC().Format("2006-01-02 15:04"), count, len(rows), carried, len(rows)-carried, closed, len(rows)-closed, critical, noAck)
	report := map[string]any{"integrations": integrations, "alerts": count, "rows": rows, "summary": summary, "from": h.From, "to": h.To, "carried": carried, "closed": closed, "critical": critical, "no_ack": noAck, "ack_seconds": ackSeconds / max(1, len(rows)-noAck), "resolve_seconds": resolveSeconds / max(1, closed)}
	if allowed == nil && authz.FromContext(ctx).Can(authz.ActionAdmin) {
		report["overview"] = teams
	}
	return report, nil
}

func (e *Engine) Handover(ctx context.Context, p map[string]any, write bool) (map[string]any, error) {
	a := authz.FromContext(ctx)
	team := utils.StrVal(p, "team_id")
	scope := utils.StrVal(p, "scope")
	if e.impactStore == nil || a.Mobile || a.Kind != authz.KindUser || !a.Can(authz.ActionRead) {
		return nil, errForbidden("user session required")
	}
	prior := []store.Handover{}
	var allowed []string
	if scope != "" && (write || team != "") {
		return nil, errValidation("scope is for aggregate reads only")
	}
	switch scope {
	case "":
		if team == "" || !a.MayAccessTeam(team) {
			return nil, errForbidden("team session required")
		}
		if _, err := e.GetItem(ctx, "teams", team); err != nil {
			return nil, err
		}
		var err error
		prior, err = e.impactStore.Handovers(ctx, team)
		if err != nil {
			return nil, err
		}
		allowed = []string{team}
	case "unassigned":
		if !a.MayAccessTeam("") {
			return nil, errForbiddenTeam("integrations")
		}
		allowed = []string{""}
	case "all":
		if a.LeadOnly {
			allowed = append([]string{}, a.LeadTeamIDs...)
		} else if a.TeamScoped {
			allowed = append([]string{""}, a.TeamIDs...)
		}
	default:
		return nil, errValidation("invalid handover scope")
	}
	if !write {
		h := store.Handover{Team: team}
		h.From, _ = time.Parse(time.RFC3339, utils.StrVal(p, "from"))
		h.To, _ = time.Parse(time.RFC3339, utils.StrVal(p, "to"))
		if !validShift(h) {
			return nil, errValidation("invalid shift interval")
		}
		report, err := e.scopedShiftReport(ctx, h, allowed)
		if err != nil {
			return nil, err
		}
		if reader, ok := e.impactStore.(interface {
			ShiftLoad(context.Context, string, time.Time, time.Time) ([]store.ShiftLoad, error)
		}); ok && team != "" {
			report["load"], err = reader.ShiftLoad(ctx, team, h.From, h.To)
			if err != nil {
				return nil, err
			}
		}
		report["history"] = prior
		report["advanced"] = e.AnalyticsSupported()
		return report, nil
	}
	if !a.Can(authz.ActionRespond) {
		return nil, errForbidden("responder required")
	}
	raw, _ := json.Marshal(p)
	var h store.Handover
	if json.Unmarshal(raw, &h) != nil || len(h.Note) > 5000 || len(h.Tasks) > 100 {
		return nil, errValidation("invalid handover")
	}
	for _, task := range h.Tasks {
		if task.Text == "" || len(task.Text) > 500 {
			return nil, errValidation("invalid task")
		}
	}
	if h.ID == "" {
		if !validShift(h) {
			return nil, errValidation("invalid shift interval")
		}
		h.ID = utils.MakeID("handover")
		h.Author = a.ID
		h.Team = team
		h.Schedule = ""
		if h.Tasks == nil {
			h.Tasks = []store.Task{}
		}
		h.Incoming = []string{}
		h.Accepted = ""
		h.AcceptedAt = nil
		h.Revision = 0
		r, err := e.shiftReport(ctx, h)
		if err != nil {
			return nil, err
		}
		h.Summary = r["summary"].(string)
	} else {
		i := slices.IndexFunc(prior, func(v store.Handover) bool { return v.ID == h.ID })
		if i < 0 || prior[i].Revision != h.Revision {
			return nil, errValidation("refresh handover")
		}
		old := prior[i]
		if utils.BoolVal(p, "accept", false) {
			if !e.AnalyticsSupported() || old.Accepted != "" || old.Author == a.ID || (len(old.Incoming) > 0 && !slices.Contains(old.Incoming, a.ID)) {
				return nil, errForbidden("incoming responder required")
			}
			now := utils.UTCNow()
			old.Accepted = a.ID
			old.AcceptedAt = &now
		} else {
			if old.Accepted != "" && old.Accepted != a.ID && !a.Can(authz.ActionAdmin) {
				return nil, errForbidden("already accepted")
			}
			old.Note = h.Note
			old.Tasks = h.Tasks
		}
		h = old
	}
	ok, err := e.impactStore.SaveHandover(ctx, h, nil, e.buildAuditEvent(ctx, AuditUpdate, "handover", h.ID, map[string]any{"team_id": team, "accepted_by": h.Accepted}))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errValidation("refresh handover")
	}
	return map[string]any{"id": h.ID}, nil
}
func validShift(h store.Handover) bool {
	return !h.From.IsZero() && h.To.After(h.From) && h.To.Sub(h.From) <= 366*24*time.Hour
}
