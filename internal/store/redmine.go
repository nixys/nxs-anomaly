package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type TelegramAction struct {
	Chat, Action, Group, Episode, Destination, Recipient string
	Message                                              int64
}

type RedmineDispatch struct {
	Marker, Group, Episode, Base, Project, Initiator, Status string
	ID                                                       int64
}

func (s *pgStore) BindTelegram(ctx context.Context, a TelegramAction) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO nxs_telegram_actions(chat,message,action,group_id,episode,destination,recipient)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, a.Chat, a.Message, a.Action, a.Group, a.Episode, a.Destination, a.Recipient)
	return err
}

func (s *pgStore) TelegramBinding(ctx context.Context, chat string, message int64) (a TelegramAction, err error) {
	a.Chat, a.Message = chat, message
	err = s.pool.QueryRow(ctx, `SELECT action,group_id,episode,destination,recipient FROM nxs_telegram_actions WHERE chat=$1 AND message=$2`, chat, message).Scan(&a.Action, &a.Group, &a.Episode, &a.Destination, &a.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

func (s *pgStore) ClaimRedmine(ctx context.Context, d RedmineDispatch) (bool, error) {
	r, err := s.pool.Exec(ctx, `INSERT INTO nxs_redmine_dispatch(marker,group_id,episode,base_url,project,initiator)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(marker) DO NOTHING`, d.Marker, d.Group, d.Episode, d.Base, d.Project, d.Initiator)
	return r.RowsAffected() == 1, err
}

func (s *pgStore) ReadRedmine(ctx context.Context, marker string) (d RedmineDispatch, err error) {
	// A policy refusal or a DNS failure can finish the notification before
	// the worker reaches the POST reservation. Show that result on repeat taps.
	err = s.pool.QueryRow(ctx, `
 SELECT base_url,project,state,issue_id FROM (
 SELECT 1 AS priority,base_url,project,
        CASE WHEN status='sending' AND updated < now()-interval '2 minutes'
             THEN 'unknown' ELSE status END AS state,issue_id
 FROM nxs_redmine_dispatch WHERE marker=$1
 UNION ALL
 SELECT 2,'','',CASE WHEN status IN ('failed','skipped') THEN 'unavailable'
                     ELSE 'sending' END,0
 FROM nxs_anomaly_notifications WHERE idempotency_key=$1 AND channel='issue'
 ) AS operation ORDER BY priority LIMIT 1`, marker).Scan(&d.Base, &d.Project, &d.Status, &d.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

func (s *pgStore) FinishRedmine(ctx context.Context, marker, status string, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE nxs_redmine_dispatch SET status=$2,issue_id=$3,updated=now() WHERE marker=$1 AND issue_id=0`, marker, status, id)
	return err
}

func (s *pgStore) TelegramReceipt(ctx context.Context, action string) (a TelegramAction, err error) {
	a.Action = action
	err = s.pool.QueryRow(ctx, `SELECT chat,message,group_id,episode,destination,recipient FROM nxs_telegram_actions WHERE action=$1 AND action<>'' ORDER BY created DESC LIMIT 1`, action).Scan(&a.Chat, &a.Message, &a.Group, &a.Episode, &a.Destination, &a.Recipient)
	return
}
