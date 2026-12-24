package engine

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func (e *Engine) readReviews(ctx context.Context, rows []store.Incident, rev int) (map[string]any, error) {
	db, ok := e.incidents.(store.IncidentReviewStore)
	if !ok || rev < 0 || rev > 0 && len(rows) != 1 {
		return nil, errValidation("select a single incident revision")
	}
	ids := make([]string, len(rows))
	for i, c := range rows {
		ids[i] = c.ID
	}
	reviews, err := db.Reviews(ctx, rows, rev)
	if err != nil {
		return nil, err
	}
	reminders, err := db.DueReminders(ctx, ids, authz.FromContext(ctx).ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": rows, "reviews": reviews, "reminders": reminders}, nil
}

func reviewTransition(status, action string) string {
	switch action {
	case "review_draft":
		return "draft"
	case "review_submit":
		if status == "draft" {
			return "submitted"
		}
	case "review_sign":
		if status == "submitted" {
			return "reviewed"
		}
	case "review_approve":
		if status == "reviewed" {
			return "approved"
		}
	case "review_skip":
		if status == "" || status == "draft" {
			return "skipped"
		}
	case "review_task":
		if status == "draft" || status == "approved" {
			return status
		}
	}
	return ""
}

func (e *Engine) changeReview(ctx context.Context, c store.Incident, members []string, p map[string]any) (map[string]any, error) {
	db, ok := e.incidents.(store.IncidentReviewStore)
	if !ok {
		return nil, errValidation("review storage unavailable")
	}
	rows, err := db.Reviews(ctx, []store.Incident{c}, 0)
	if err != nil {
		return nil, err
	}
	r := store.IncidentReview{Incident: c.ID, Tasks: []store.ReviewTask{}, Timeline: []store.ReviewEntry{}}
	if len(rows) > 0 {
		r = rows[0]
	}
	if p["review_revision"] == nil || utils.IntVal(p, "review_revision") != r.Revision || utils.IntVal(p, "revision") != c.Revision {
		return nil, &conflictError{"refresh incident review"}
	}
	actor := authz.FromContext(ctx)
	lead := actor.Role == authz.RoleAdmin || actor.LeadsTeam(c.Team)
	writer := lead || actor.ID == c.Coordinator && slices.Contains(members, actor.ID)
	field := func(k string) string { return strings.TrimSpace(utils.StrVal(p, k)) }
	action := field("action")
	next := reviewTransition(r.Status, action)
	if next == "" {
		return nil, errValidation("invalid review transition")
	}
	for _, key := range []string{"cause", "impact", "response", "notes", "reason", "evidence", "link", "task_title"} {
		if len(field(key)) > 4000 {
			return nil, errValidation("review text too long")
		}
	}
	now := utils.UTCNow()
	switch action {
	case "review_draft":
		if !writer {
			return nil, errForbidden("coordinator required")
		}
		r.Author, r.Reviewer, r.Reason = actor.ID, "", ""
		for key, dst := range map[string]*string{"cause": &r.Cause, "impact": &r.Impact, "response": &r.Response, "notes": &r.Notes} {
			if _, present := p[key]; present {
				*dst = field(key)
			}
		}
		r.Timeline, err = db.ReviewTimeline(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range c.Events {
			if event.Action == "comment" {
				continue
			}
			r.Timeline = append(r.Timeline, store.ReviewEntry{At: event.At, Source: c.ID, Action: event.Action, Actor: event.Actor})
		}
		for _, ep := range c.Episodes {
			for _, kind := range []string{"signal", "acknowledged"} {
				if !slices.ContainsFunc(r.Timeline, func(x store.ReviewEntry) bool { return x.Episode == ep.Episode && x.Action == kind }) {
					r.Timeline = append(r.Timeline, store.ReviewEntry{At: now, Source: ep.Group, Episode: ep.Episode, Action: "missing_" + kind})
				}
			}
		}
		slices.SortStableFunc(r.Timeline, func(x, y store.ReviewEntry) int {
			return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Source, y.Source))
		})
	case "review_submit":
		if !writer {
			return nil, errForbidden("coordinator required")
		}
		if r.Cause == "" || r.Impact == "" || r.Response == "" {
			return nil, errValidation("cause, impact and response required")
		}
	case "review_sign":
		if actor.ID == r.Author || !lead && !slices.Contains(members, actor.ID) {
			return nil, errForbidden("independent reviewer required")
		}
		r.Reviewer = actor.ID
	case "review_approve", "review_skip":
		if !lead {
			return nil, errForbidden("team lead required")
		}
		if action == "review_skip" {
			if field("reason") == "" {
				return nil, errValidation("skip reason required")
			}
			r.Reason = field("reason")
		}
	case "review_task":
		if err := editReviewTask(&r, p, actor.ID, writer, members, now); err != nil {
			return nil, err
		}
	}
	r.Status, r.Editor, r.Action, r.At = next, actor.ID, action, now
	r.Revision++
	audit := e.buildAuditEvent(ctx, AuditUpdate, "incident_review", c.ID, map[string]any{"revision": r.Revision, "action": action, "team_id": c.Team})
	saved, err := db.SaveReview(ctx, c, r, audit)
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, &conflictError{"refresh incident review"}
	}
	return map[string]any{"review": r}, nil
}

func editReviewTask(r *store.IncidentReview, p map[string]any, actor string, writer bool, members []string, now time.Time) error {
	field := func(k string) string { return strings.TrimSpace(utils.StrVal(p, k)) }
	id := field("task_id")
	if id == "" {
		if !writer || len(r.Tasks) >= 100 {
			return errForbidden("cannot add task")
		}
		r.Tasks = append(r.Tasks, store.ReviewTask{ID: utils.MakeID("task"), Status: "open"})
		id = r.Tasks[len(r.Tasks)-1].ID
	}
	i := slices.IndexFunc(r.Tasks, func(t store.ReviewTask) bool { return t.ID == id })
	if i < 0 {
		return errValidation("unknown task")
	}
	t := &r.Tasks[i]
	switch field("task_action") {
	case "assign":
		if !writer || t.Status != "open" {
			return errForbidden("coordinator required for open task")
		}
		due, err := time.Parse(time.RFC3339, field("due"))
		by, err2 := time.Parse(time.RFC3339, field("assign_by"))
		if err != nil || err2 != nil || due.Before(by) || field("task_title") == "" || field("link") == "" || !slices.Contains(members, field("owner")) {
			return errValidation("title, team member, link and absolute deadlines required")
		}
		if t.Owner != field("owner") {
			t.Assigned = now
		}
		t.Owner, t.Title, t.Link, t.Due, t.AssignBy = field("owner"), field("task_title"), field("link"), due.UTC(), by.UTC()
	case "complete":
		if !writer && (actor != t.Owner || !slices.Contains(members, actor)) {
			return errForbidden("task owner required")
		}
		if t.Status != "open" || t.Owner == "" || field("evidence") == "" {
			return errValidation("completion evidence required")
		}
		t.Status, t.Evidence = "done", field("evidence")
	case "reopen":
		if !writer || t.Status != "done" {
			return errForbidden("coordinator required for completed task")
		}
		t.Status, t.Evidence = "open", ""
	default:
		return errValidation("unknown task operation")
	}
	return nil
}
