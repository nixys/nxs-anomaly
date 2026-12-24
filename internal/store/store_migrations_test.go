package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestRunMigrationsNoTransaction exercises the `-- nxs:no-transaction` migration
// path against a real database: a CREATE INDEX CONCURRENTLY migration (forbidden
// inside a transaction) is applied via runMigrationNoTx, its version is recorded,
// the index ends up valid, and a second run is an idempotent no-op.
func TestRunMigrationsNoTransaction(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NXS_ANOMALY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	st, err := NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	// Registered as a cleanup rather than deferred so it runs AFTER the cleanup
	// below. A deferred Close runs when this function returns, which is before
	// any t.Cleanup — so the cleanup found a closed pool, bailed out at Acquire
	// and dropped nothing, leaving the synthetic table, its index and two
	// test_<ts>_* rows in nxs_anomaly_schema_migrations behind. Invisible on the
	// throwaway container CI uses, permanent on a database that gets reused.
	// Cleanups run LIFO, so this one goes first to run last.
	t.Cleanup(func() { st.Close() })
	s := st.(*pgStore)

	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	ts := time.Now().UnixNano()
	normalVer := fmt.Sprintf("test_%d_a_normal", ts)
	notxVer := fmt.Sprintf("test_%d_b_notx", ts)
	tbl := fmt.Sprintf("nxs_anomaly_test_notx_%d", ts)
	idx := fmt.Sprintf("nxs_anomaly_test_notx_idx_%d", ts)

	migs := fstest.MapFS{
		"migrations/" + normalVer + ".sql": {Data: []byte(
			fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (id text);", tbl))},
		"migrations/" + notxVer + ".sql": {Data: []byte(
			fmt.Sprintf("-- nxs:no-transaction\nCREATE INDEX CONCURRENTLY IF NOT EXISTS %s ON %s (id);", idx, tbl))},
	}

	t.Cleanup(func() {
		c, err := s.pool.Acquire(ctx)
		if err != nil {
			// Reported, not swallowed: a cleanup that cannot even connect leaves
			// artefacts in a shared database, and staying quiet about it is how
			// that went unnoticed in the first place.
			t.Errorf("cleanup could not acquire a connection, artefacts left behind: %v", err)
			return
		}
		defer c.Release()
		for _, stmt := range []string{"DROP INDEX IF EXISTS " + idx, "DROP TABLE IF EXISTS " + tbl} {
			if _, err := c.Exec(ctx, stmt); err != nil {
				t.Errorf("cleanup %q: %v", stmt, err)
			}
		}
		if _, err := c.Exec(ctx,
			"DELETE FROM nxs_anomaly_schema_migrations WHERE version IN ($1,$2)", normalVer, notxVer); err != nil {
			t.Errorf("cleanup of synthetic migration rows: %v", err)
		}
	})

	if err := s.runMigrationsFS(ctx, conn.Conn(), migs); err != nil {
		t.Fatalf("runMigrationsFS: %v", err)
	}

	// Both versions recorded.
	for _, v := range []string{normalVer, notxVer} {
		var exists bool
		if err := conn.QueryRow(ctx,
			"SELECT EXISTS(SELECT 1 FROM nxs_anomaly_schema_migrations WHERE version=$1)", v).Scan(&exists); err != nil {
			t.Fatalf("check version %s: %v", v, err)
		}
		if !exists {
			t.Errorf("migration version %s was not recorded", v)
		}
	}

	// The CONCURRENTLY index exists and is valid (a failed concurrent build leaves
	// an INVALID index; this proves the no-transaction path completed it).
	var valid bool
	if err := conn.QueryRow(ctx,
		"SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid WHERE c.relname=$1", idx).Scan(&valid); err != nil {
		t.Fatalf("index %s not found: %v", idx, err)
	}
	if !valid {
		t.Errorf("index %s is not valid after no-transaction migration", idx)
	}

	// Second run is an idempotent no-op (version-exists guard skips both; no
	// duplicate-key error from re-inserting the version).
	if err := s.runMigrationsFS(ctx, conn.Conn(), migs); err != nil {
		t.Fatalf("second runMigrationsFS (idempotency): %v", err)
	}
}

func newMigrationTestStore(t *testing.T) *pgStore {
	t.Helper()
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := fmt.Sprintf("test_parallel_init_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// Session PgBouncer rejects search_path in the startup packet.
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET search_path TO "+pgx.Identifier{schema}.Sanitize())
		return err
	}
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &pgStore{pool: pool}
}

func TestParallelInitializationBuildsValidIndexes(t *testing.T) {
	s := newMigrationTestStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	const replicas = 8
	done := make(chan error, replicas)
	for range replicas {
		go func() { done <- s.initialize(ctx) }()
	}
	for range replicas {
		if err := <-done; err != nil {
			t.Errorf("initialize: %v", err)
		}
	}
	var valid int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_index
		WHERE indexrelid IN (to_regclass('nxs_anomaly_notifications_retry_count_idx'),
		                     to_regclass('nxs_anomaly_alert_groups_unresolved_due_idx'))
		  AND indisready AND indisvalid`).Scan(&valid)
	if err != nil || valid != 2 {
		t.Fatalf("valid indexes = %d, want 2, err=%v", valid, err)
	}
}

func TestInitializeRepairsInterruptedConcurrentIndex(t *testing.T) {
	s := newMigrationTestStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := s.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	const index = "nxs_anomaly_notifications_retry_count_idx"
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "DROP INDEX "+index); err != nil {
		t.Fatal(err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "LOCK TABLE nxs_anomaly_notifications IN ROW EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SET lock_timeout = '300ms'"); err != nil {
		t.Fatal(err)
	}
	ddl, err := migrationsFS.ReadFile("migrations/0044_retry_count.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(ddl)); err == nil {
		t.Fatal("expected index build to wait for the writer and time out")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	checkValid := func(want bool) {
		t.Helper()
		var valid bool
		err := conn.QueryRow(ctx, "SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass($1)", index).Scan(&valid)
		if err != nil || valid != want {
			t.Fatalf("valid=%v, want %v, err=%v", valid, want, err)
		}
	}
	checkValid(false)
	if err := s.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	checkValid(true)
}
