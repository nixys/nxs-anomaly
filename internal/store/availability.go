package store

import (
	"context"
	"time"

	"github.com/nixys/nxs-anomaly/internal/impact"
)

type AvailabilityStore interface {
	ServiceSLI(context.Context, impact.Service, time.Time, time.Time) (impact.Availability, error)
}

// Availability uses a full service cohort, including maintenance in periods
// without an outage. Group filters and shared revenue never change an SLI.
func (s *pgStore) ServiceSLI(ctx context.Context, svc impact.Service, from, to time.Time) (impact.Availability, error) {
	rows, err := s.pool.Query(ctx, `SELECT sig.started_at,sig.ended_at,sig.percent
 FROM nxs_impact_signals sig JOIN nxs_impact_outages o ON sig.outage_id=o.id
 WHERE o.service_id=$1 AND o.config->>'team_id'=$2 AND sig.started_at<$4 AND (sig.ended_at IS NULL OR sig.ended_at>$3)`, svc.ID, svc.Team, from, to)
	if err != nil {
		return impact.Availability{}, err
	}
	defer rows.Close()
	var spans []impact.Span
	for rows.Next() {
		var span impact.Span
		var end *time.Time
		if err = rows.Scan(&span.Start, &end, &span.Percent); err != nil {
			return impact.Availability{}, err
		}
		if end != nil {
			span.End = *end
		}
		spans = append(spans, span)
	}
	if err = rows.Err(); err != nil {
		return impact.Availability{}, err
	}
	sources := map[string]bool{}
	for _, r := range svc.Rules {
		sources[r.Integration] = true
	}
	var windows []impact.Span
	if svc.Policy.Pause {
		windows, err = s.impactWindows(ctx, sources, from, to)
		if err != nil {
			return impact.Availability{}, err
		}
	}
	return svc.Policy.Availability(from, to, spans, windows), nil
}
