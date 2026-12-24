package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

type TopologyStore interface {
	Topology(context.Context, []string, time.Time, time.Time) ([]impact.ServiceVersion, error)
}

func (s *pgStore) Topology(ctx context.Context, ids []string, from, to time.Time) ([]impact.ServiceVersion, error) {
	rows, err := s.pool.Query(ctx, `WITH versions AS (
 (SELECT DISTINCT ON (service_id) * FROM nxs_impact_topology WHERE service_id=ANY($1) AND recorded_at<=$2
 ORDER BY service_id,recorded_at DESC,revision DESC)
 UNION ALL SELECT * FROM nxs_impact_topology WHERE service_id=ANY($1) AND recorded_at>$2 AND recorded_at<$3
 ) SELECT service_id,team_id,name,customer,recorded_at,enabled,parents FROM versions ORDER BY recorded_at,revision`, ids, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[impact.ServiceVersion])
}
