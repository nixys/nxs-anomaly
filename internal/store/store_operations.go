package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

type OperationsStore interface {
	ReviewLoss(context.Context, string, []string, impact.Review, AuditEvent) (bool, error)
	ImpactBadges(context.Context, []string, time.Time, time.Time) (map[string]Badge, error)
	ActiveServices(context.Context) ([]string, error)
	DispatchImpact(context.Context, string, bool, map[string][]map[string]any) error
	ShiftTeams(context.Context, []string, time.Time, time.Time) ([]ShiftTeam, error)
	LastHandover(context.Context, string, string, time.Time) (time.Time, error)
	ShiftGroups(context.Context, []string, time.Time, time.Time) ([]map[string]any, error)
	Handovers(context.Context, string) ([]Handover, error)
	SaveHandover(context.Context, Handover, []map[string]any, AuditEvent) (bool, error)
}

func (s *pgStore) ReviewLoss(ctx context.Context, id string, teams []string, r impact.Review, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE nxs_impact_outages SET review=$1 WHERE id=$2 AND ended_at IS NOT NULL AND config->>'team_id'=ANY($3::text[])`, r, id, teams)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

type Badge struct {
	Priority string `json:"priority"`
	Reached  bool   `json:"reached"`
	Stale    bool   `json:"stale"`
}

func (s *pgStore) ImpactBadges(ctx context.Context, ids []string, from, to time.Time) (map[string]Badge, error) {
	rows, err := s.pool.Query(ctx, `SELECT sig.group_id,
 coalesce(min(nullif(o.config->>'priority','')) FILTER (WHERE sig.ended_at IS NULL),min(nullif(o.config->>'priority','')),''),
 bool_or(sig.ended_at IS NULL AND o.threshold_reached),
 bool_or(sig.ended_at IS NULL AND (o.config->>'stale_minutes')::int>0 AND o.started_at+make_interval(mins=>(o.config->>'stale_minutes')::int)<=now()) IS TRUE
 FROM nxs_impact_signals sig JOIN nxs_impact_outages o ON o.id=sig.outage_id
 WHERE sig.group_id=ANY($1) AND sig.started_at<$3 AND (sig.ended_at IS NULL OR sig.ended_at>=$2)
 GROUP BY sig.group_id`, ids, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Badge{}
	for rows.Next() {
		var id string
		var b Badge
		if err = rows.Scan(&id, &b.Priority, &b.Reached, &b.Stale); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}
func (s *pgStore) ActiveServices(ctx context.Context) ([]string, error) {
	// Include peers so shared revenue is allocated before threshold checks.
	rows, err := s.pool.Query(ctx, `SELECT id FROM nxs_impact_services WHERE team_id IN (
 SELECT config->>'team_id' FROM nxs_impact_outages WHERE ended_at IS NULL AND (config ? 'thresholds' OR config ? 'escalations' OR config#>>'{objectives,burn_user_id}' IS NOT NULL))`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *pgStore) DispatchImpact(ctx context.Context, id string, reached bool, events map[string][]map[string]any) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var active bool
	err = tx.QueryRow(ctx, `SELECT ended_at IS NULL FROM nxs_impact_outages WHERE id=$1 FOR UPDATE`, id).Scan(&active)
	if err != nil || !active {
		return err
	}
	if reached {
		if _, err = tx.Exec(ctx, "UPDATE nxs_impact_outages SET threshold_reached=true WHERE id=$1 AND NOT threshold_reached", id); err != nil {
			return err
		}
	}
	for key, notifications := range events {
		if len(notifications) == 0 {
			continue
		}
		tag, err := tx.Exec(ctx, "INSERT INTO nxs_impact_dispatch(event_key) VALUES($1) ON CONFLICT DO NOTHING", key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		for _, n := range notifications {
			if err = s.upsertItem(ctx, tx, "notifications", n); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

type Task struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}
type Handover struct {
	ID         string     `json:"id"`
	Team       string     `json:"team_id"`
	Schedule   string     `json:"schedule_id"`
	From       time.Time  `json:"from"`
	To         time.Time  `json:"to"`
	Author     string     `json:"author"`
	Note       string     `json:"note"`
	Tasks      []Task     `json:"tasks"`
	Incoming   []string   `json:"incoming"`
	Accepted   string     `json:"accepted_by"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	Revision   int        `json:"revision"`
	Summary    string     `json:"summary"`
}

type ShiftTeam struct {
	ID           string `json:"team_id"`
	Name         string `json:"name"`
	Integrations int    `json:"integrations"`
	Alerts       int    `json:"alerts"`
	Open         int    `json:"open"`
}

// nil allows every team. The empty ID represents live integrations without an owner.
func (s *pgStore) ShiftTeams(ctx context.Context, allowed []string, from, to time.Time) ([]ShiftTeam, error) {
	rows, err := s.pool.Query(ctx, `WITH owners AS (
 SELECT id,name FROM nxs_anomaly_teams WHERE $1::text[] IS NULL OR id=ANY($1)
 UNION ALL SELECT '', '' WHERE $1::text[] IS NULL OR ''=ANY($1)
 ), sources AS (
 SELECT i.id, o.id AS owner FROM owners o JOIN nxs_anomaly_integrations i ON coalesce(i.team_id,'')=o.id
 WHERE i.deleted_at IS NULL
 ), totals AS (
 SELECT s.owner,count(*) AS alerts FROM sources s JOIN nxs_anomaly_alerts a ON a.integration_id=s.id
 WHERE a.received_at >= $2 AND a.received_at < $3 GROUP BY s.owner
 )
 SELECT o.id,o.name,count(s.id),coalesce(t.alerts,0),0
 FROM owners o LEFT JOIN sources s ON s.owner=o.id LEFT JOIN totals t ON t.owner=o.id
 GROUP BY o.id,o.name,t.alerts ORDER BY o.name,o.id`, allowed, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ShiftTeam])
}

func (s *pgStore) LastHandover(ctx context.Context, team, id string, since time.Time) (time.Time, error) {
	var t time.Time
	err := s.pool.QueryRow(ctx, "SELECT greatest(max(ends_at),$3::timestamptz) FROM nxs_handovers WHERE team_id=$1 AND schedule_id=$2", team, id, since).Scan(&t)
	return t, err
}

func (s *pgStore) ShiftGroups(ctx context.Context, teams []string, from, to time.Time) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT jsonb_build_object('team_id',coalesce(i.team_id,''),'id',g.id,'title',g.data->>'title','severity',g.severity,'created_at',g.data->>'created_at',
 'resolved_at',g.resolved_at,'acknowledged_at',g.acknowledged_at,'logs',g.data->'logs')
 FROM nxs_anomaly_alert_groups g JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 WHERE coalesce(i.team_id,'')=ANY($1::text[]) AND i.deleted_at IS NULL AND (g.resolved_at IS NULL OR g.resolved_at >= $2)
 AND (g.data->>'created_at')::timestamptz < $3 ORDER BY g.created_at,g.id`, teams, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}
func (s *pgStore) Handovers(ctx context.Context, team string) ([]Handover, error) {
	rows, err := s.pool.Query(ctx, `SELECT data FROM nxs_handovers WHERE team_id=$1 ORDER BY ends_at DESC LIMIT 100`, team)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[Handover])
}
func (s *pgStore) SaveHandover(ctx context.Context, h Handover, notices []map[string]any, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h.Revision++
	var saved int
	err = tx.QueryRow(ctx, `INSERT INTO nxs_handovers(id,team_id,schedule_id,starts_at,ends_at,data,revision) VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(id) DO UPDATE SET data=excluded.data, revision=excluded.revision
 WHERE nxs_handovers.team_id=excluded.team_id AND nxs_handovers.revision=excluded.revision-1 RETURNING revision`, h.ID, h.Team, h.Schedule, h.From, h.To, h, h.Revision).Scan(&saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, n := range notices {
		if err = s.upsertItem(ctx, tx, "notifications", n); err != nil {
			return false, err
		}
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
