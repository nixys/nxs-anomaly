package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ImportRow is a new configuration object. Existing identities are references,
// never modified by the importer.
type ImportRow struct {
	Collection string
	Data       map[string]any
}

func ImportOnCall(ctx context.Context, pool *pgxpool.Pool, source, digest, mode string, rows []ImportRow, members map[string][]string) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('oncall-import'),hashtext($1))", source); err != nil {
			return err
		}
		var previous string
		err := tx.QueryRow(ctx, "SELECT id FROM nxs_operations WHERE team_id=$1 AND kind='import' FOR UPDATE", source).Scan(&previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if previous != "" && previous != digest {
			return errors.New("source has a different active import")
		}
		if mode == "rollback" && previous == "" {
			return errors.New("no active import")
		}
		if mode != "rollback" {
			for team, users := range members {
				var roster []string
				if err := tx.QueryRow(ctx, "SELECT data->'member_ids' FROM nxs_anomaly_teams WHERE id=$1 FOR SHARE", team).Scan(&roster); err != nil {
					return fmt.Errorf("team %s: %w", team, err)
				}
				for _, id := range users {
					var exists bool
					if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM nxs_anomaly_users WHERE id=$1 AND coalesce(nullif(data->>'email',''),nullif(data->>'telegram_id',''),nullif(data->>'phone','')) IS NOT NULL)", id).Scan(&exists); err != nil {
						return err
					}
					if !exists || !slices.Contains(roster, id) {
						return fmt.Errorf("missing member or contact for %s of %s", id, team)
					}
				}
			}
		}
		if mode == "rollback" {
			rows = slices.Clone(rows)
			slices.Reverse(rows)
		}
		for _, r := range rows {
			if r.Data["grafana_targets"] != nil || r.Data["grafana"] != nil || r.Data["grafana_catalog"] != nil {
				return errors.New("configure dashboard links through the integration API after OnCall import")
			}
			if !slices.Contains([]string{"schedules", "integrations", "escalation_chains"}, r.Collection) {
				return errors.New("unexpected collection")
			}
			table := EntityTables[r.Collection]
			id := r.Data["id"]
			var same bool
			if previous != "" {
				err = tx.QueryRow(ctx, "SELECT encode(sha256(convert_to(t.data::text,'UTF8')),'hex')=o.data->'objects'->>($1::text) FROM "+table+" t,nxs_operations o WHERE t.id=$1 AND o.team_id=$2 AND o.kind='import' FOR UPDATE OF t", id, source).Scan(&same)
				if err != nil || !same {
					return fmt.Errorf("drift on %v, no changes applied", id)
				}
				if mode == "rollback" {
					var referenced bool
					err = tx.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM nxs_anomaly_integrations WHERE data->>'import_source' IS DISTINCT FROM $2 AND strpos(data::text,$1)>0
 UNION ALL SELECT 1 FROM nxs_anomaly_escalation_chains WHERE data->>'import_source' IS DISTINCT FROM $2 AND strpos(data::text,$1)>0
 UNION ALL SELECT 1 FROM nxs_anomaly_alert_groups WHERE integration_id=$1 OR data->>'escalation_chain_id'=$1
 UNION ALL SELECT 1 FROM nxs_anomaly_alerts WHERE integration_id=$1)`, id, source).Scan(&referenced)
					if err != nil {
						return err
					}
					if referenced {
						return fmt.Errorf("object %v already in use", id)
					}
					if _, err = tx.Exec(ctx, "DELETE FROM "+table+" WHERE id=$1", id); err != nil {
						return err
					}
				}
				continue
			}
			err = tx.QueryRow(ctx, "SELECT true FROM "+table+" WHERE id=$1 FOR UPDATE", id).Scan(&same)
			if !errors.Is(err, pgx.ErrNoRows) {
				if err != nil {
					return err
				}
				return fmt.Errorf("existing object %v", id)
			}
			if mode == "apply" {
				q, args, err := buildUpsertQuery(r.Collection, r.Data)
				if err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, q, args...); err != nil {
					return err
				}
			}
		}
		if mode == "apply" && previous == "" {
			objects := map[string]any{}
			for _, r := range rows {
				var stamp string
				id := r.Data["id"].(string)
				if err := tx.QueryRow(ctx, "SELECT encode(sha256(convert_to(data::text,'UTF8')),'hex') FROM "+EntityTables[r.Collection]+" WHERE id=$1", id).Scan(&stamp); err != nil {
					return err
				}
				objects[id] = stamp
			}
			_, err = tx.Exec(ctx, "INSERT INTO nxs_operations(team_id,kind,id,actor,at,data) VALUES($1,'import',$2,current_user,$3,$4)", source, digest, time.Now(), map[string]any{"objects": objects})
			return err
		}
		if mode == "rollback" {
			_, err = tx.Exec(ctx, "DELETE FROM nxs_operations WHERE team_id=$1 AND kind='import'", source)
			return err
		}
		return nil
	})
}
