package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Evidence is the last operator-reviewed proposal. Never persist raw labels.
type CorrelationEvidence struct {
	Score    int      `json:"score"`
	Seconds  int      `json:"seconds"`
	Basis    []string `json:"basis"`
	Upstream string   `json:"upstream,omitempty"`
}

type CorrelationDecision struct {
	From, To string
	Revision int
	Status   string
	Evidence CorrelationEvidence
}

func (s *pgStore) CorrelationDecisions(ctx context.Context, team string, ids []string) ([]CorrelationDecision, error) {
	rows, err := s.pool.Query(ctx, `SELECT first_id,second_id,revision,decision,evidence FROM nxs_incident_correlations
 WHERE team_id=$1 AND first_id=ANY($2) AND second_id=ANY($2)`, team, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CorrelationDecision])
}

func (s *pgStore) SaveCorrelation(ctx context.Context, team string, d CorrelationDecision, left, right IncidentSignal, audit AuditEvent) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The engine orders the endpoints by incident ID. Lock both in that order.
	for _, point := range []IncidentSignal{left, right} {
		var valid bool
		err = tx.QueryRow(ctx, `SELECT true FROM nxs_incidents i
 JOIN nxs_incident_episodes e ON e.incident_id=i.id AND e.unlinked_at IS NULL
 JOIN nxs_anomaly_alert_groups g ON g.id=e.group_id AND g.data->>'episode_id'=e.episode_id
 JOIN nxs_anomaly_integrations src ON src.id=g.integration_id AND src.team_id=i.team_id AND src.deleted_at IS NULL
 WHERE i.team_id=$1 AND i.id=$2 AND i.revision=$3 AND i.data->>'status'<>'closed'
 AND e.group_id=$4 AND e.episode_id=$5 FOR SHARE OF i,g,src`, team, point.Incident, point.Revision, point.Group, point.Episode).Scan(&valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_incident_correlations(team_id,first_id,second_id,revision,decision,evidence)
 VALUES($1,$2,$3,1,$4,$5)
 ON CONFLICT(team_id,first_id,second_id) DO UPDATE SET revision=nxs_incident_correlations.revision+1,
 decision=excluded.decision,evidence=excluded.evidence WHERE nxs_incident_correlations.revision=$6`, team, d.From, d.To, d.Status, d.Evidence, d.Revision)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if err = insertAuditEventExec(ctx, tx, audit); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
