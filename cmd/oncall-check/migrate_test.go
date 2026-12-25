package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestImportConversion(t *testing.T) {
	var s snapshot
	if err := json.Unmarshal([]byte(fixture(t, "night")), &s); err != nil {
		t.Fatal(err)
	}
	if _, _, err := convert(s, mapping{}); err == nil {
		t.Fatal("unmapped identity")
	}
	m := mapping{Teams: map[string]string{"ops": "ops"}, Users: map[string]string{"ops/u1": "a", "ops/u2": "b", "ops/u3": "c"}, Anchors: map[string]string{"ops/night": "2026-01-01T22:00:00+01:00"}}
	rows, _, err := convert(s, m)
	if err != nil {
		t.Fatal(err)
	}
	for instant, user := range map[string]string{"2026-10-25T02:45:00+02:00": "b", "2026-10-25T02:45:00+01:00": "a"} {
		at, _ := time.Parse(time.RFC3339, instant)
		actual := engine.ScheduleOnCallAt(rows[0].Data, at)
		if len(actual) != 1 || actual[0] != user {
			t.Fatalf("%s: %v", instant, actual)
		}
	}
}

func TestImportTransaction(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PostgreSQL required")
	}
	ctx := t.Context()
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// A private schema avoids interference with integration packages clearing their tables.
	schema := utils.MakeID("oncall")
	if _, err = pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") }()
	sep := " "
	if bytes.Contains([]byte(dsn), []byte("://")) {
		sep = "?"
		if bytes.Contains([]byte(dsn), []byte("?")) {
			sep = "&"
		}
	}
	scoped := dsn + sep + "search_path=" + schema
	t.Setenv("NXS_ANOMALY_DB_DSN", scoped)
	st, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := engine.New(st)
	members := []any{}
	m := mapping{Teams: map[string]string{}, Users: map[string]string{}, Anchors: map[string]string{"ops/night": "2026-01-01T22:00:00+01:00"}}
	for _, u := range []string{"u1", "u2", "u3"} {
		user, err := e.CreateUser(ctx, record{"name": u, "email": u + "@example.org"})
		if err != nil {
			t.Fatal(err)
		}
		m.Users["ops/"+u] = user["id"].(string)
		members = append(members, user["id"])
	}
	team, err := e.CreateTeam(ctx, record{"name": "Ops", "member_ids": members})
	if err != nil {
		t.Fatal(err)
	}
	m.Teams["ops"] = team["id"].(string)
	data, _ := json.Marshal(m)
	path := filepath.Join(t.TempDir(), "map.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Plan    string `json:"plan_id"`
		Objects []struct{ ID string }
	}
	runMode := func(mode string) error {
		var out bytes.Buffer
		if err := migrate([]string{mode, path, result.Plan}, bytes.NewBufferString(fixture(t, "night")), &out); err != nil {
			return err
		}
		return json.Unmarshal(out.Bytes(), &result)
	}
	for _, mode := range []string{"plan", "apply", "apply", "rollback", "apply"} {
		if err := runMode(mode); err != nil {
			t.Fatal(mode, err)
		}
	}
	if len(result.Objects) != 3 {
		t.Fatal(result)
	}
	if _, err = e.UpdateSchedule(ctx, result.Objects[0].ID, record{"name": "edited"}); err != nil {
		t.Fatal(err)
	}
	if err = runMode("rollback"); err == nil {
		t.Fatal("rollback must not overwrite edits")
	}
	if item, err := st.GetItem(ctx, "integrations", result.Objects[2].ID); err != nil || item == nil {
		t.Fatal("partial rollback", err)
	}
}
