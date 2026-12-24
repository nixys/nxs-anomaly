package store

import (
	"testing"

	"github.com/nixys/nxs-anomaly/internal/impact"
)

func TestImpactSignalEpisodeLinks(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := t.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	svc := impact.Service{ID: "test-episodes", Enabled: true, Rules: []impact.Rule{{Integration: "src", Percent: 100}}}
	if _, err = tx.Exec(ctx, `INSERT INTO nxs_impact_services(id,team_id,config) VALUES ($1,'team',$2)`, svc.ID, svc); err != nil {
		t.Fatal(err)
	}
	firing := func(episode string) ImpactChange {
		return ImpactChange{Key: "same-source", Alert: map[string]any{"episode_id": episode, "alert_group_id": "g", "received_at": "2026-01-05T12:00:00Z"}}
	}
	events := []ImpactChange{firing("first"), firing("first"), firing("second")}
	if err = recordServiceChanges(ctx, tx, svc, "src", events); err != nil {
		t.Fatal(err)
	}
	var signals, links, episodes int
	err = tx.QueryRow(ctx, `SELECT count(DISTINCT s.id),count(l.signal_id),count(DISTINCT l.episode_id)
 FROM nxs_impact_outages o JOIN nxs_impact_signals s ON s.outage_id=o.id
 LEFT JOIN nxs_impact_signal_episodes l ON l.signal_id=s.id
 WHERE o.service_id=$1`, svc.ID).Scan(&signals, &links, &episodes)
	if err != nil || signals != 1 || links != 2 || episodes != 2 {
		t.Fatal(err, signals, links, episodes)
	}
}
