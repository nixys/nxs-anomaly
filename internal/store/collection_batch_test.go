package store

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestCollectionBatchRollback(t *testing.T) {
	s := newMigrationTestStore(t)
	ctx := t.Context()
	if err := s.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "ALTER TABLE nxs_anomaly_users ADD CONSTRAINT reject_bad CHECK (id <> 'bad')"); err != nil {
		t.Fatal(err)
	}
	cols := []string{"teams", "users"}
	save := func(id string) error {
		_, err := s.UpdateCollections(ctx, cols, cols, func(state *State) (any, error) {
			if state.Teams["ops"] != nil {
				t.Fatal("partial write after failed batch")
			}
			state.Teams["ops"] = map[string]any{"id": "ops", "name": "Ops"}
			state.Users[id] = map[string]any{"id": id, "username": id, "priority": 1}
			return nil, nil
		}, 123456)
		return err
	}
	var pg *pgconn.PgError
	if err := save("bad"); !errors.As(err, &pg) || pg.ConstraintName != "reject_bad" {
		t.Fatalf("expected second statement to fail: %v", err)
	}
	if err := save("ok"); err != nil {
		t.Fatal(err)
	}
	_, err := s.UpdateCollections(ctx, cols, nil, func(state *State) (any, error) {
		if state.Teams["ops"]["name"] != "Ops" || state.Users["ok"]["username"] != "ok" || state.Users["bad"] != nil {
			t.Fatal("incorrect batch contents")
		}
		return nil, nil
	}, 123456)
	if err != nil {
		t.Fatal(err)
	}
}
