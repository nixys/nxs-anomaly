package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrStatusLogin = errors.New("status login required")

type StatusReader struct {
	Email     string
	Component *string
}
type StatusMail struct {
	Page, Email, Post, Body string
	Attempt                 int
}

type statusStore interface {
	SetReaders(context.Context, string, string, string, []string) (bool, error)
	RequestCode(context.Context, string, string, string) (bool, error)
	VerifyCode(context.Context, string, string, string, string) (bool, error)
	ChangeSubscription(context.Context, string, string, string, string) (bool, error)
	NextStatusMail(context.Context) (StatusMail, error)
	FinishStatusMail(context.Context, StatusMail, bool) error
}

// Serialize challenges and ACL changes on the page, including across replicas.
func (s *pgStore) RequestCode(ctx context.Context, page, email, hash string) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	err = tx.QueryRow(ctx, `SELECT id FROM nxs_operations WHERE kind IN ('page','restricted_page') AND id=$1 AND NOT data?'disabled_by'
 AND (NOT data?'readers' OR (data->'readers')?$2) FOR UPDATE`, page, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM nxs_status_readers WHERE page=$1 AND component IS NULL AND requested<now()-interval '1 day' AND coalesce(expires,now())<=now()`, page)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO nxs_status_readers(page,email,challenge)
 SELECT $1,$2,$3 WHERE (SELECT count(*) FROM nxs_status_readers WHERE page=$1 AND requested>now()-interval '1 hour')<100
 ON CONFLICT(page,email) DO UPDATE SET challenge=$3,requested=now() WHERE nxs_status_readers.requested<now()-interval '1 minute'`, page, email, hash)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, tx.Commit(ctx)
}

func (s *pgStore) VerifyCode(ctx context.Context, page, email, challenge, token string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE nxs_status_readers r SET challenge=NULL,session_hash=$4,expires=now()+interval '24 hours'
 WHERE page=$1 AND email=$2 AND challenge=$3 AND requested>now()-interval '10 minutes'
 AND EXISTS(SELECT 1 FROM nxs_operations WHERE kind IN ('page','restricted_page') AND id=r.page AND NOT data?'disabled_by' AND (NOT data?'readers' OR (data->'readers')?r.email))`, page, email, challenge, token)
	return tag.RowsAffected() == 1, err
}

func (s *pgStore) ChangeSubscription(ctx context.Context, page, token, action, component string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `WITH changed AS (
 UPDATE nxs_status_readers SET component=CASE $3::text WHEN 'unsubscribe' THEN NULL WHEN 'subscribe' THEN $4 ELSE component END,
 session_hash=CASE WHEN $3='logout' THEN NULL ELSE session_hash END
 WHERE page=$1 AND session_hash=$2 AND expires>now() RETURNING page,email,component
 ), cleared AS (DELETE FROM nxs_status_mail m USING changed c WHERE m.page=c.page AND m.email=c.email AND $3<>'logout')
 SELECT 1 FROM changed`, page, token, action, component)
	return tag.RowsAffected() == 1, err
}

func (s *pgStore) SetReaders(ctx context.Context, team, page, actor string, emails []string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `WITH changed AS (
 UPDATE nxs_operations SET kind='restricted_page',data=data||jsonb_build_object('readers',$4::text[],'access_by',$3::text,'access_at',now())
 WHERE team_id=$1 AND kind IN ('page','restricted_page') AND id=$2 AND NOT data?'disabled_by' RETURNING id
 ), revoked AS (DELETE FROM nxs_status_readers r USING changed c WHERE r.page=c.id AND NOT r.email=ANY($4))
 SELECT id FROM changed`, team, page, actor, emails)
	return tag.RowsAffected() == 1, err
}

func (s *pgStore) NextStatusMail(ctx context.Context) (StatusMail, error) {
	var m StatusMail
	err := s.pool.QueryRow(ctx, `WITH candidate AS (
 SELECT m.page,m.email,m.post,concat_ws(E'\n',p.data->>'title',v.data->>'component',v.data->>'state',v.data->>'message') body
 FROM nxs_status_mail m JOIN nxs_status_readers r USING(page,email)
 JOIN nxs_operations p ON p.kind IN ('page','restricted_page') AND p.id=m.page
 JOIN nxs_operations v ON v.team_id=p.team_id AND v.kind='post' AND v.id=m.post AND v.data->>'page'=p.id
 WHERE m.attempts<5 AND m.due<=now() AND NOT p.data?'disabled_by'
 AND (NOT p.data?'readers' OR (p.data->'readers')?r.email)
 AND (r.component='' OR r.component=v.data->>'component')
 ORDER BY m.due,v.at LIMIT 1 FOR UPDATE OF m SKIP LOCKED)
 UPDATE nxs_status_mail m SET attempts=attempts+1,due=now()+interval '2 minutes' FROM candidate c
 WHERE (m.page,m.email,m.post)=(c.page,c.email,c.post)
 RETURNING m.page,m.email,m.post,c.body,m.attempts`).Scan(&m.Page, &m.Email, &m.Post, &m.Body, &m.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusMail{}, nil
	}
	return m, err
}

func (s *pgStore) FinishStatusMail(ctx context.Context, m StatusMail, ok bool) error {
	q := `DELETE FROM nxs_status_mail WHERE page=$1 AND email=$2 AND post=$3 AND attempts=$4`
	if !ok {
		q = `UPDATE nxs_status_mail SET due=now()+$4::int*interval '1 minute' WHERE page=$1 AND email=$2 AND post=$3 AND attempts=$4`
	}
	_, err := s.pool.Exec(ctx, q, m.Page, m.Email, m.Post, m.Attempt)
	return err
}
