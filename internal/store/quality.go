package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type EpisodeQuality struct {
	Team          string    `json:"team_id"`
	Group         string    `json:"group_id"`
	Episode       string    `json:"episode_id"`
	Revision      int       `json:"revision"`
	Author        string    `json:"author"`
	At            time.Time `json:"at"`
	Category      string    `json:"category"`
	Flapping      bool      `json:"flapping"`
	Configuration bool      `json:"configuration_error"`
	FirstUseful   bool      `json:"first_useful"`
}

type QualityStore interface {
	QualityHistory(context.Context, string, string, string) ([]EpisodeQuality, error)
	SaveQuality(context.Context, EpisodeQuality, AuditEvent) (bool, error)
}

func (s *pgStore) QualityHistory(ctx context.Context, team, group, episode string) ([]EpisodeQuality, error) {
	rows, err := s.pool.Query(ctx, `SELECT data FROM nxs_episode_quality WHERE team_id=$1 AND group_id=$2 AND episode_id=$3 ORDER BY revision DESC`, team, group, episode)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[EpisodeQuality])
}
func (s *pgStore) SaveQuality(ctx context.Context, v EpisodeQuality, a AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_episode_quality(team_id,group_id,episode_id,revision,data)
 SELECT i.team_id,g.id,$3,$4,$5 FROM nxs_anomaly_alert_groups g JOIN nxs_anomaly_integrations i ON i.id=g.integration_id
 WHERE i.team_id=$1 AND i.deleted_at IS NULL AND g.id=$2
 AND (g.data->>'episode_id'=$3 OR EXISTS (SELECT 1 FROM nxs_anomaly_alerts a WHERE a.alert_group_id=g.id AND a.data->>'episode_id'=$3))
 AND $4::integer=1+COALESCE((SELECT max(revision) FROM nxs_episode_quality WHERE team_id=$1 AND group_id=$2 AND episode_id=$3),0)
 FOR SHARE OF g,i ON CONFLICT DO NOTHING`, v.Team, v.Group, v.Episode, v.Revision, v)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, a); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// QualityFact contains no user identifiers. Night pages count one interrupted
// recipient per episode, regardless of provider attempts or delivery channels.
type QualityFact struct {
	Group       string `json:"group_id"`
	Integration string `json:"integration_id"`
	Service     string `json:"service"`
	Rule        string `json:"rule"`
	Category    string `json:"category"`
	First       bool   `json:"first_useful"`
	Night       int    `json:"night_pages"`
}
