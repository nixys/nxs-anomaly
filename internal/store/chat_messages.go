package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type ChatPost struct {
	ID                      int64
	Group, Episode          string
	Platform, Room, Message string
	Body, Recipient         string
	Action, Marker          string
	Lease                   time.Time
	Attempts                int
}

func (s *pgStore) SaveChatPost(ctx context.Context, p ChatPost, status string) error {
	// Lock against a concurrent transition between delivery and receipt.
	_, err := s.pool.Exec(ctx, `WITH g AS (SELECT status,data FROM nxs_anomaly_alert_groups WHERE id=$1 FOR SHARE)
 INSERT INTO nxs_chat_messages(group_id,episode,platform,room,message_id,body,recipient,action,marker,due)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,CASE WHEN g.status IS DISTINCT FROM $10 OR g.data->>'episode_id' IS DISTINCT FROM $2
 OR EXISTS(SELECT 1 FROM nxs_redmine_dispatch WHERE marker=$9 AND status<>'sending') THEN now() END FROM g
 ON CONFLICT DO NOTHING`, p.Group, p.Episode, p.Platform, p.Room, p.Message, p.Body, p.Recipient, p.Action, p.Marker, status)
	return err
}

func (s *pgStore) ClaimChatPost(ctx context.Context) (p ChatPost, err error) {
	err = s.pool.QueryRow(ctx, `UPDATE nxs_chat_messages SET lease=now()+interval '30 seconds',attempts=attempts+1,due=now()+interval '30 seconds'
 WHERE id=(SELECT id FROM nxs_chat_messages WHERE due<=now() AND (lease IS NULL OR lease<=now()) ORDER BY due LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING id,group_id,episode,platform,room,message_id,body,recipient,action,marker,lease,attempts`).Scan(&p.ID, &p.Group, &p.Episode, &p.Platform, &p.Room, &p.Message, &p.Body, &p.Recipient, &p.Action, &p.Marker, &p.Lease, &p.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

func (s *pgStore) FinishChatPost(ctx context.Context, p ChatPost, success, expired bool) error {
	if expired && success {
		_, err := s.pool.Exec(ctx, `DELETE FROM nxs_chat_messages WHERE id=$1 AND lease=$2`, p.ID, p.Lease)
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE nxs_chat_messages SET lease=NULL,
 due=CASE WHEN attempts=0 THEN now() WHEN NOT $3 AND attempts<6 THEN now()+interval '10 seconds'*attempts END
 WHERE id=$1 AND lease=$2`, p.ID, p.Lease, success)
	return err
}
