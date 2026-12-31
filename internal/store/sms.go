package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

type SMSLimits struct {
	Count, BudgetKopecks, ReserveKopecks int64
}

type SMSDispatch struct {
	Route           int
	Receipt, Status string
	Created         time.Time
}

// A worker that loses the provider response must never place a second order.
// The short transaction serializes monthly reservations, not HTTP requests.
func (s *pgStore) ReserveSMS(ctx context.Context, id string, limits SMSLimits) (SMSDispatch, error) {
	var r SMSDispatch
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return r, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(72544068)"); err != nil {
		return r, err
	}
	err = tx.QueryRow(ctx, "SELECT route,receipt,status,created FROM nxs_sms_dispatch WHERE notification=$1", id).Scan(&r.Route, &r.Receipt, &r.Status, &r.Created)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	if limits.Count > 0 || limits.BudgetKopecks > 0 {
		var full bool
		if err = tx.QueryRow(ctx, `SELECT
 ($1::bigint > 0 AND count(*) >= $1) OR
 ($2::bigint > 0 AND COALESCE(sum(greatest(cost*100,$3::bigint)),0) + $3 > $2)
 FROM nxs_sms_dispatch WHERE created>=date_trunc('month',now(),'UTC')`, limits.Count, limits.BudgetKopecks, limits.ReserveKopecks).Scan(&full); err != nil {
			return r, err
		}
		if full {
			r.Status = "limit"
			return r, nil
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO nxs_sms_dispatch(notification) VALUES($1)", id); err != nil {
		return r, err
	}
	r.Status = "new"
	return r, tx.Commit(ctx)
}

func (s *pgStore) RecordSMS(ctx context.Context, id string, r SMSDispatch, cost float64) error {
	_, err := s.pool.Exec(ctx, "UPDATE nxs_sms_dispatch SET route=$2,receipt=$3,status=$4,cost=COALESCE(NULLIF($5::numeric,0),cost) WHERE notification=$1 AND status IN ('reserved','accepted')", id, r.Route, r.Receipt, r.Status, cost)
	return err
}
