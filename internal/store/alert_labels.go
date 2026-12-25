package store

import (
	"context"
	"fmt"
)

type AlertLabels interface {
	AlertCounts(context.Context, map[string]any, string) ([]map[string]any, error)
}

// Group in PostgreSQL before pagination, using exactly the caller's scoped filters.
func (s *pgStore) AlertCounts(ctx context.Context, filters map[string]any, key string) ([]map[string]any, error) {
	where, args, err := buildWhere("alerts", filters)
	if err != nil {
		return nil, err
	}
	if where == "" {
		where = "TRUE"
	}
	args = append(args, key)
	q := fmt.Sprintf("SELECT jsonb_build_object('value',value,'count',n) FROM (SELECT data->'labels'->>($%d::text) AS value,count(*) n FROM nxs_anomaly_alerts WHERE %s GROUP BY 1 ORDER BY 2 DESC,1 LIMIT 100) grouped", len(args), where)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanRows(rows)
}
