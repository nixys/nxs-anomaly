package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type ReviewEntry struct {
	At      time.Time `json:"at"`
	Source  string    `json:"source"`
	Action  string    `json:"action"`
	Actor   string    `json:"actor"`
	Episode string    `json:"episode_id,omitempty"`
}

type ReviewTask struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Owner    string    `json:"owner"`
	Assigned time.Time `json:"assigned"`
	AssignBy time.Time `json:"assign_by"`
	Due      time.Time `json:"due"`
	Link     string    `json:"link"`
	Status   string    `json:"status"`
	Evidence string    `json:"evidence"`
}

type IncidentReview struct {
	Incident string        `json:"incident_id"`
	Revision int           `json:"revision"`
	Status   string        `json:"status"`
	Editor   string        `json:"editor"`
	Author   string        `json:"author"`
	Reviewer string        `json:"reviewer"`
	Reason   string        `json:"reason"`
	Cause    string        `json:"cause"`
	Impact   string        `json:"impact"`
	Response string        `json:"response"`
	Notes    string        `json:"notes"`
	Timeline []ReviewEntry `json:"timeline"`
	Tasks    []ReviewTask  `json:"tasks"`
	At       time.Time     `json:"at"`
	Action   string        `json:"action"`
}

type IncidentReviewStore interface {
	Reviews(context.Context, []Incident, int) ([]IncidentReview, error)
	ReviewTimeline(context.Context, string) ([]ReviewEntry, error)
	SaveReview(context.Context, Incident, IncidentReview, AuditEvent) (bool, error)
	DueReminders(context.Context, []string, string) ([]string, error)
}

// IDs are always drawn from the viewer's scoped incident page, including
// the inherited team restrictions of split incidents.
func (s *pgStore) Reviews(ctx context.Context, cases []Incident, revision int) ([]IncidentReview, error) {
	ids := make([]string, len(cases))
	versions := make([]int, len(cases))
	for i, c := range cases {
		ids[i], versions[i] = c.ID, c.Revision
	}
	// Never return a newer review written after a cross-team attachment.
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (incident_id) r.data
 FROM nxs_incident_reviews r JOIN nxs_incidents i ON i.id=r.incident_id
 JOIN unnest($1::text[],$2::integer[]) AS visible(id,revision)
 ON visible.id=i.id AND visible.revision=i.revision
 WHERE ($3=0 OR r.revision=$3) ORDER BY incident_id,r.revision DESC`, ids, versions, revision)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[IncidentReview])
}

// Project only operational facts. Never copy free text, webhook bodies,
// addresses, rates or audit payloads into a shared document.
func (s *pgStore) ReviewTimeline(ctx context.Context, id string) ([]ReviewEntry, error) {
	rows, err := s.pool.Query(ctx, `WITH links AS (SELECT * FROM nxs_incident_episodes WHERE incident_id=$1 AND unlinked_at IS NULL)
 SELECT linked_at,group_id,'linked','',episode_id FROM links
 UNION ALL SELECT min(a.received_at),l.group_id,'signal','',l.episode_id FROM links l
 JOIN nxs_anomaly_alerts a ON a.alert_group_id=l.group_id AND a.data->>'episode_id'=l.episode_id GROUP BY l.group_id,l.episode_id
 UNION ALL SELECT t.finished_at,t.id,'delivery_'||t.status,n.user_id,l.episode_id FROM links l
 JOIN nxs_anomaly_notifications n ON n.alert_group_id=l.group_id AND n.data->>'episode_id'=l.episode_id
 JOIN nxs_anomaly_notification_delivery_attempts t ON t.notification_id=n.id WHERE t.finished_at IS NOT NULL
 UNION ALL SELECT (ev->>'created_at')::timestamptz,ev->>'id',ev->>'type',coalesce(ev#>>'{actor,id}',''),l.episode_id FROM links l
 JOIN nxs_anomaly_alert_groups g ON g.id=l.group_id
 CROSS JOIN LATERAL jsonb_array_elements(NULLIF(g.data->'logs','null')) ev
 WHERE ev->>'episode_id'=l.episode_id AND ev->>'type' IN ('acknowledged','resolved','schedule_override')
 UNION ALL SELECT g.acknowledged_at,g.id,'acknowledged','',l.episode_id FROM links l
 JOIN nxs_anomaly_alert_groups g ON g.id=l.group_id AND g.data->>'episode_id'=l.episode_id WHERE g.acknowledged_at IS NOT NULL
 AND NOT EXISTS (SELECT FROM jsonb_array_elements(NULLIF(g.data->'logs','null')) ev WHERE ev->>'episode_id'=l.episode_id AND ev->>'type'='acknowledged')
 ORDER BY 1,2,3`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReviewEntry])
}

func (s *pgStore) SaveReview(ctx context.Context, c Incident, r IncidentReview, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A new cross-team attachment invalidates the reader's access decision.
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_incident_reviews(incident_id,revision,data)
 SELECT id,$3,$4 FROM nxs_incidents WHERE id=$1 AND revision=$2 FOR SHARE ON CONFLICT DO NOTHING`, c.ID, c.Revision, r.Revision, r)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

const activeReviewTasks = `WITH latest AS (SELECT DISTINCT ON (incident_id) incident_id,data FROM nxs_incident_reviews ORDER BY incident_id,revision DESC),
 active AS (SELECT l.incident_id,t->>'id' AS task_id,t->>'owner' AS owner_id,(t->>'due')::timestamptz AS due_at FROM latest l
 JOIN nxs_incidents i ON i.id=l.incident_id JOIN nxs_anomaly_teams team ON team.id=i.team_id
 CROSS JOIN LATERAL jsonb_array_elements(l.data->'tasks') t
 WHERE (team.data->'member_ids') ? (t->>'owner') AND t->>'status'='open') `

func (s *pgStore) RemindReviewTasks(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, activeReviewTasks+`INSERT INTO nxs_action_reminders (incident_id,task_id,owner_id,due_at,threshold)
 SELECT *,CASE WHEN due_at<=now() THEN 'overdue' ELSE '24h' END FROM active WHERE due_at<=now()+interval '24 hours' ON CONFLICT DO NOTHING`)
	return err
}

func (s *pgStore) DueReminders(ctx context.Context, ids []string, owner string) ([]string, error) {
	rows, err := s.pool.Query(ctx, activeReviewTasks+`SELECT DISTINCT task_id FROM active JOIN nxs_action_reminders USING (incident_id,task_id,owner_id,due_at)
 WHERE incident_id=ANY($1) AND owner_id=$2`, ids, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
