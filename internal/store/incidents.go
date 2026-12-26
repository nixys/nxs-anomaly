package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/authz"
)

type IncidentEpisode struct {
	Priority    string `json:"priority,omitempty"`
	Suggestion  string `json:"suggest_category,omitempty"`
	Team        string `json:"team_id,omitempty"`
	Group       string `json:"group_id"`
	Episode     string `json:"episode_id"`
	Integration string `json:"integration_id"`
	Service     string `json:"service"`
}
type IncidentEvent struct {
	Pair    *IncidentPair `json:"pair,omitempty"`
	Version string        `json:"pair_version,omitempty"`
	Anchor  string        `json:"anchor_episode,omitempty"`
	At      time.Time     `json:"at"`
	Actor   string        `json:"actor"`
	Action  string        `json:"action"`
	Detail  string        `json:"detail,omitempty"`
	Related string        `json:"related_id,omitempty"`
}
type Incident struct {
	Service string         `json:"service,omitempty"`
	Steps   []ResponseStep `json:"runbook_steps,omitempty"`
	Invited []string       `json:"invited,omitempty"`
	// Keep the full access boundary after a split because past comments and
	// related incident IDs may refer to teams no longer present in Episodes.
	RequiredTeams []string          `json:"required_teams,omitempty"`
	ID            string            `json:"id"`
	Team          string            `json:"team_id"`
	Revision      int               `json:"revision"`
	Title         string            `json:"title"`
	Status        string            `json:"status"`
	Coordinator   string            `json:"coordinator,omitempty"`
	Participants  []string          `json:"participants"`
	Episodes      []IncidentEpisode `json:"episodes"`
	Events        []IncidentEvent   `json:"events"`
}
type ResponseStep struct {
	RuleID      string `json:"rule_id,omitempty"`
	Rule        string `json:"rule,omitempty"`
	Position    int    `json:"position,omitempty"`
	When        string `json:"when,omitempty"`
	Outcome     string `json:"outcome,omitempty"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Text        string `json:"text"`
	Owner       string `json:"owner,omitempty"`
	CompletedBy string `json:"completed_by,omitempty"`
}
type IncidentStore interface {
	IncidentPairs(context.Context, string, IncidentEpisode) ([]IncidentPair, error)
	Incidents(context.Context, string, string, int) ([]Incident, error)
	SaveIncident(context.Context, Incident, *Incident, []IncidentEpisode, AuditEvent) (bool, error)
}

func (s *pgStore) Incidents(ctx context.Context, team, id string, offset int) ([]Incident, error) {
	a := authz.FromContext(ctx)
	allowed := a.TeamIDs
	if a.LeadOnly {
		allowed = a.LeadTeamIDs
	}
	rows, err := s.pool.Query(ctx, `SELECT data FROM nxs_incidents WHERE team_id=$1 AND ($2='' OR id=$2)
 AND ($4 OR NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text(data->'required_teams') AS r(team)
 WHERE NOT (r.team=ANY(COALESCE($5::text[],ARRAY[]::text[])))))
 ORDER BY updated_at DESC,id LIMIT 50 OFFSET $3`, team, id, offset, !a.TeamScoped && !a.LeadOnly, allowed)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[Incident])
}

// The case revision and partial unique index arbitrate edits and competing
// claims, including two operators attaching the same episode simultaneously.
func (s *pgStore) SaveIncident(ctx context.Context, c Incident, split *Incident, links []IncidentEpisode, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	at := c.Events[len(c.Events)-1].At
	save := func(v Incident) error {
		if v.Revision == 1 {
			_, err := tx.Exec(ctx, `INSERT INTO nxs_incidents(id,team_id,revision,updated_at,data) VALUES ($1,$2,1,$3,$4)`, v.ID, v.Team, at, v)
			return err
		}
		var id string
		return tx.QueryRow(ctx, `UPDATE nxs_incidents SET revision=$3,updated_at=$4,data=$5
 WHERE id=$1 AND team_id=$2 AND revision=$3-1 RETURNING id`, v.ID, v.Team, v.Revision, at, v).Scan(&id)
	}
	if err = save(c); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	target := c.ID
	if split != nil {
		if err = save(*split); err != nil {
			return false, err
		}
		target = split.ID
	}
	for _, ref := range links {
		if split != nil {
			tag, err := tx.Exec(ctx, `UPDATE nxs_incident_episodes SET unlinked_at=$4 WHERE incident_id=$1 AND group_id=$2 AND episode_id=$3 AND unlinked_at IS NULL`, c.ID, ref.Group, ref.Episode, at)
			if err != nil || tag.RowsAffected() != 1 {
				return false, err
			}
		} else {
			var ok bool
			err = tx.QueryRow(ctx, `SELECT true FROM nxs_anomaly_alert_groups g
 JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 WHERE g.id=$1 AND g.data->>'episode_id'=$2 AND i.id=$3 AND i.team_id=$4 AND i.deleted_at IS NULL FOR SHARE OF g,i`, ref.Group, ref.Episode, ref.Integration, ref.Team).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO nxs_incident_episodes(incident_id,group_id,episode_id,linked_at)
 VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, target, ref.Group, ref.Episode, at)
		if err != nil || tag.RowsAffected() != 1 {
			return false, err
		}
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
