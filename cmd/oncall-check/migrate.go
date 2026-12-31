package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type mapping struct {
	Teams   map[string]string
	Users   map[string]string
	Anchors map[string]string
}
type record = map[string]any

func migrate(args []string, input io.Reader, out io.Writer) error {
	if len(args) < 2 || !slices.Contains([]string{"plan", "apply", "rollback"}, args[0]) {
		return errors.New("usage: oncall-check plan|apply|rollback mapping.json [plan-id] < snapshot.json")
	}
	data, err := io.ReadAll(io.LimitReader(input, maxSize+1))
	if err != nil {
		return err
	}
	if run(bytes.NewReader(data), io.Discard) != 0 {
		return errors.New("blocked snapshot: run oncall-check without parameters for details")
	}
	var src snapshot
	if err = json.Unmarshal(data, &src); err != nil {
		return err
	}
	dir, err := os.OpenRoot(filepath.Dir(args[1]))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	raw, err := dir.ReadFile(filepath.Base(args[1]))
	if err != nil {
		return err
	}
	var links mapping
	if err = json.Unmarshal(raw, &links); err != nil {
		return err
	}
	id := fmt.Sprintf("%x", sha256.Sum256(append(data, raw...)))
	if args[0] != "plan" && (len(args) != 3 || args[2] != id) {
		return errors.New("confirmed plan ID required")
	}
	rows, roster, err := convert(src, links)
	if err != nil {
		return err
	}
	dsn := os.Getenv("NXS_ANOMALY_DB_DSN")
	if dsn == "" {
		return errors.New("NXS_ANOMALY_DB_DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = store.ImportOnCall(ctx, pool, src.Source, id, args[0], rows, roster); err != nil {
		return err
	}
	var objects []record
	for _, r := range rows {
		obj := record{"type": r.Collection, "id": r.Data["id"], "name": r.Data["name"]}
		switch r.Collection {
		case "integrations":
			obj["routes"] = r.Data["routes"]
		case "escalation_chains":
			obj["steps"] = r.Data["steps"]
		case "schedules":
			obj["coverage"] = engine.ImportCoverage(r.Data, utils.UTCNow())
		}
		objects = append(objects, obj)
	}
	return json.NewEncoder(out).Encode(record{"mode": args[0], "plan_id": id, "objects": objects})
}

func convert(src snapshot, m mapping) ([]store.ImportRow, map[string][]string, error) {
	var rows []store.ImportRow
	roster := map[string][]string{}
	ts := utils.ToISO(utils.UTCNow())
	for _, t := range src.Teams {
		teamID := m.Teams[t.ID]
		if teamID == "" {
			return nil, nil, fmt.Errorf("map team %s", t.ID)
		}
		id := func(prefix, k string) string {
			return fmt.Sprintf("%s_%x", prefix, sha256.Sum256([]byte(src.Source+"/"+t.ID+"/"+k)))[:len(prefix)+1+20]
		}
		add := func(kind string, r record) {
			r["import_source"] = src.Source
			r["created_at"] = ts
			r["updated_at"] = ts
			rows = append(rows, store.ImportRow{Collection: kind, Data: r})
		}
		for _, u := range t.Users {
			member := m.Users[t.ID+"/"+u.ID]
			if member == "" {
				return nil, nil, fmt.Errorf("map user %s/%s", t.ID, u.ID)
			}
			roster[teamID] = append(roster[teamID], member)
		}
		user := func(k string) string { return m.Users[t.ID+"/"+k] }
		for _, s := range t.Schedules {
			var people []any
			for _, u := range s.Users {
				people = append(people, user(u))
			}
			anchor := s.Anchor
			if anchor == "" {
				anchor = m.Anchors[t.ID+"/"+s.ID]
			}
			at, err := time.Parse(time.RFC3339, anchor)
			if err != nil || at.Year() < 1970 || at.Year() > 2100 {
				return nil, nil, fmt.Errorf("rotation anchor required for %s", s.ID)
			}
			unit := s.Unit
			if unit == "" {
				unit = "days"
			}
			if !slices.Contains([]string{"hours", "days", "weeks"}, unit) || s.Interval < 0 || s.Interval > 365 {
				return nil, nil, errors.New("unsupported handoff")
			}
			rot := record{"enabled": true, "start_at": anchor, "handoff_unit": unit, "handoff_interval": max(s.Interval, 1), "participant_ids": people}
			if s.Start != s.End {
				rot["restriction"] = record{"start": s.Start, "end": s.End}
			}
			overrides := []any{}
			for _, o := range t.Overrides {
				if o.Schedule == s.ID {
					overrides = append(overrides, record{"id": id("ovr", o.ID), "user_id": user(o.User), "start_at": o.Start, "until": o.End, "created_at": ts, "reason": "OnCall import"})
				}
			}
			add("schedules", record{"id": id("sch", s.ID), "team_id": teamID, "name": src.Source + "/" + t.ID + "/" + s.ID, "timezone": s.Zone, "enabled": true, "duty_role": "primary", "rotation": rot, "shifts": []any{}, "overrides": overrides})
		}
		for _, c := range t.Chains {
			steps := []any{}
			for i, step := range c.Steps {
				row := record{"id": id("step", step.ID), "kind": step.Kind, "position": i}
				if step.Kind == "NOTIFY_SCHEDULE" {
					row["schedule_id"] = id("sch", step.Target)
				} else {
					row["user_ids"] = []any{user(step.Target)}
				}
				steps = append(steps, row)
			}
			add("escalation_chains", record{"id": id("esc", c.ID), "name": src.Source + "/" + t.ID + "/" + c.ID, "steps": steps})
		}
		for _, v := range t.Integrations {
			routes := []any{}
			for _, r := range t.Routes {
				if r.Integration == v.ID {
					routes = append(routes, record{"id": id("route", r.ID), "match_type": "all", "name": "default", "is_default": true, "escalation_chain_id": id("esc", r.Chain)})
				}
			}
			if len(routes) != 1 {
				return nil, nil, fmt.Errorf("%s requires exactly one default route", v.ID)
			}
			var b [24]byte
			_, _ = rand.Read(b[:])
			key := "key_" + hex.EncodeToString(b[:])
			add("integrations", record{"id": id("int", v.ID), "name": src.Source + "/" + t.ID + "/" + v.ID, "team_id": teamID, "type": "webhook", "source_type": "webhook", "key": key, "routing_key": key, "routes": routes, "group_by": []any{"alertname", "service"}})
		}
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("nothing to migrate")
	}
	return rows, roster, nil
}
