package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Operation struct {
	ID    string         `json:"id"`
	Actor string         `json:"actor"`
	At    time.Time      `json:"at"`
	Data  map[string]any `json:"data"`
}

type ResponseOperationsStore interface {
	RecordOperation(context.Context, string, string, Operation) (bool, error)
	Operations(context.Context, string, string, time.Time, time.Time) ([]Operation, error)
	StatusFeed(context.Context, string, string) ([]Operation, error)
	DisableOperation(context.Context, string, string, string, string) (bool, error)
}

func (s *pgStore) RecordOperation(ctx context.Context, team, kind string, v Operation) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO nxs_operations(team_id,kind,id,actor,at,data)
 SELECT $1,$2,$3,$4,$5,$6::jsonb WHERE $2<>'post' OR EXISTS(
 SELECT 1 FROM nxs_operations WHERE team_id=$1 AND kind='page' AND id=$6::jsonb->>'page' AND NOT data?'disabled_by')
 ON CONFLICT DO NOTHING`, team, kind, v.ID, v.Actor, v.At, v.Data)
	return tag.RowsAffected() == 1, err
}
func (s *pgStore) DisableOperation(ctx context.Context, team, kind, id, actor string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE nxs_operations SET data=data||jsonb_build_object('disabled_by',$4::text,'disabled_at',now()) WHERE team_id=$1 AND kind=$2 AND id=$3 AND NOT data?'disabled_by'`, team, kind, id, actor)
	return tag.RowsAffected() == 1, err
}
func (s *pgStore) Operations(ctx context.Context, team, kind string, from, to time.Time) ([]Operation, error) {
	return readOperations(ctx, s.pool, team, kind, from, to)
}
func readOperations(ctx context.Context, db costReader, team, kind string, from, to time.Time) ([]Operation, error) {
	rows, err := db.Query(ctx, `SELECT id,actor,at,data FROM nxs_operations WHERE team_id=$1 AND kind=$2 AND at>=$3 AND at<$4 AND NOT data?'disabled_by' ORDER BY at DESC,id LIMIT 200`, team, kind, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Operation])
}

// StatusFeed projects only publishable fields. A private page is a revocable
// capability, not a way to resolve team, contract or incident identifiers.
func (s *pgStore) StatusFeed(ctx context.Context, id, component string) ([]Operation, error) {
	rows, err := s.pool.Query(ctx, `WITH page AS (SELECT * FROM nxs_operations WHERE kind='page' AND id=$1 AND NOT data?'disabled_by')
 SELECT ''::text,''::text,at,jsonb_build_object('title',data->>'title') FROM page
 UNION ALL
 (SELECT p.id,''::text,p.at,jsonb_build_object('component',p.data->>'component','state',p.data->>'state','message',p.data->>'message')
 FROM nxs_operations p JOIN page ON p.team_id=page.team_id AND p.data->>'page'=page.id
 WHERE p.kind='post' AND ($2='' OR p.data->>'component'=$2) ORDER BY p.at DESC,p.id LIMIT 100)`, id, component)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Operation])
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("page unavailable")
	}
	return out, nil
}
