package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

const candidateSQL = `SELECT data FROM nxs_incidents
 WHERE team_id=$1 AND data->>'status' IN ('draft','declared','mitigated')
 AND NOT(data ? 'required_teams') AND data->'episodes' @> jsonb_build_array(jsonb_build_object('integration_id',$2::text))
 ORDER BY id LIMIT 2`

func (s *pgStore) IncidentCandidates(ctx context.Context, team, integration string) ([]Incident, error) {
	rows, err := s.pool.Query(ctx, candidateSQL, team, integration)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[Incident])
}

type IncidentJobStore interface {
	IncidentCandidates(context.Context, string, string) ([]Incident, error)
	RunIncidentJob(context.Context, time.Time) (bool, error)
}

// A claim is the row lock itself. A crash before commit releases the claim
// together with the draft, its membership, the decision and the audit row.
func (s *pgStore) RunIncidentJob(ctx context.Context, now time.Time) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var key, g, ep, team, version string
	err = tx.QueryRow(ctx, `SELECT action_key,group_id,episode_id,team_id,rule_version FROM nxs_incident_jobs
 WHERE outcome IS NULL AND due_at<=$1 ORDER BY due_at,action_key LIMIT 1 FOR UPDATE SKIP LOCKED`, now).Scan(&key, &g, &ep, &team, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var integration, service, coordinator, priority string
	var rule map[string]any
	err = tx.QueryRow(ctx, `SELECT i.id,coalesce(i.data#>>'{technical_service,criticality}',''),i.data#>>'{technical_service,name}',i.data#>'{technical_service,incident_rule}',CASE WHEN g.data#>>'{coordinator,episode_id}'=$2 AND EXISTS (
 SELECT 1 FROM nxs_anomaly_teams t WHERE t.id=$4 AND (t.data->'member_ids') ? (g.data#>>'{coordinator,user_id}')
 ) THEN g.data#>>'{coordinator,user_id}' ELSE '' END
 FROM nxs_anomaly_alert_groups g JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 WHERE g.id=$1 AND g.status='open' AND g.data->>'episode_id'=$2 AND g.data#>>'{incident_job,key}'=$3
 AND i.team_id=$4 AND i.deleted_at IS NULL AND i.data#>>'{technical_service,incident_rule,version}'=$5
 FOR SHARE OF g,i`, g, ep, key, team, version).Scan(&integration, &priority, &service, &rule, &coordinator)
	outcome, id := "cancelled", ""
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err == nil {
		outcome, id, err = applyIncidentRule(ctx, tx, team, service, coordinator, version, rule, IncidentEpisode{Priority: priority, Team: team, Group: g, Episode: ep, Integration: integration, Suggestion: utils.StrVal(rule, "suggest_category"), Service: service}, now)
		if err != nil {
			return false, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE nxs_incident_jobs SET finished_at=$2,outcome=$3,incident_id=NULLIF($4,'') WHERE action_key=$1`, key, now, outcome, id); err != nil {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, AuditEvent{ID: utils.MakeID("aud"), ActorKind: "system", ActorName: "worker", Action: "incident_rule", EntityType: "episode", EntityID: ep, Data: map[string]any{"team_id": team, "version": version, "outcome": outcome, "incident_id": id}}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func applyIncidentRule(ctx context.Context, tx pgx.Tx, team, service, coordinator, version string, rule map[string]any, ref IncidentEpisode, now time.Time) (string, string, error) {
	// Serialize candidate selection with other automated claims for the service.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "incident:"+ref.Integration); err != nil {
		return "", "", err
	}
	var c Incident
	if utils.BoolVal(rule, "attach_if_unique", false) {
		rows, err := tx.Query(ctx, candidateSQL+" FOR UPDATE", team, ref.Integration)
		if err != nil {
			return "", "", err
		}
		options, err := pgx.CollectRows(rows, pgx.RowTo[Incident])
		if err != nil {
			return "", "", err
		}
		if len(options) > 1 {
			return "manual_choice", "", nil
		}
		if len(options) == 1 {
			c = options[0]
		}
	}
	if utils.StrVal(rule, "mode") == "preview" {
		if c.ID != "" {
			return "preview_attach", c.ID, nil
		}
		return "preview_draft", "", nil
	}
	action := "attach"
	if c.ID == "" {
		action = "create"
		c = Incident{ID: utils.MakeID("inc"), Team: team, Title: service, Status: "draft", Coordinator: coordinator, Participants: []string{}}
	}
	c.Revision++
	c.Episodes = append(c.Episodes, ref)
	c.Events = append(c.Events, IncidentEvent{Actor: "system", At: now, Action: action, Detail: version})
	if requested, _ := utils.CoerceStringList(rule["invite_user_ids"]); len(requested) > 0 {
		var members []string
		err := tx.QueryRow(ctx, `SELECT COALESCE(data->'member_ids','[]'::jsonb) FROM nxs_anomaly_teams WHERE id=$1 FOR SHARE`, team).Scan(&members)
		if err != nil {
			return "", "", err
		}
		for _, u := range requested {
			if slices.Contains(members, u) && !slices.Contains(c.Participants, u) && !slices.Contains(c.Invited, u) {
				c.Invited = append(c.Invited, u)
				c.Events = append(c.Events, IncidentEvent{Actor: "system", At: now, Action: "invite", Detail: u})
			}
		}
	}
	// Reserve membership first, so a concurrent manual action wins without a spare draft.
	if _, err := tx.Exec(ctx, "SAVEPOINT incident_change"); err != nil {
		return "", "", err
	}
	if action == "create" && utils.StrVal(rule, "declare_for_team_id") == team {
		c.Status = "declared"
		c.Events = append(c.Events, IncidentEvent{Actor: "system", At: now, Action: "declare", Detail: version})
	}
	if action == "create" {
		if err := applyAutomaticSteps(ctx, tx, &c, now); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO nxs_incidents(id,team_id,revision,updated_at,data) VALUES ($1,$2,1,$3,$4)`, c.ID, team, now, c); err != nil {
			return "", "", err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_incident_episodes(incident_id,group_id,episode_id,linked_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, c.ID, ref.Group, ref.Episode, now)
	if err != nil {
		return "", "", err
	}
	if tag.RowsAffected() == 0 {
		_, err = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT incident_change")
		return "already_attached", "", err
	}
	if action == "create" {
		return c.Status, c.ID, nil
	}
	_, err = tx.Exec(ctx, `UPDATE nxs_incidents SET updated_at=$2,revision=$3,data=$4 WHERE id=$1`, c.ID, now, c.Revision, c)
	return "attached", c.ID, err
}
