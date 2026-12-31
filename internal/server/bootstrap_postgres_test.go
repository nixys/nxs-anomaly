package server

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

func TestBootstrapAdminConcurrentPostgres(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PostgreSQL required")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := utils.MakeID("bootstrap")
	if _, err = db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	sep := " "
	if strings.Contains(dsn, "://") {
		sep = "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn+sep+"search_path="+schema)
	st, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := engine.New(st)
	// Force all contenders down the creation path, after the initial empty lookup.
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			login := "FirstAdmin"
			if i%2 == 1 {
				login = "firstadmin"
			}
			u, err := eng.CreateBootstrapAdmin(ctx, login, "sentinel")
			if err != nil {
				t.Error(err)
			} else if u != nil {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("created %d admins", winners.Load())
	}
	user, err := st.FindUserByLogin(ctx, "FIRSTADMIN")
	if err != nil || user == nil {
		t.Fatal(err)
	}
	hash, ok, err := st.GetUserPasswordHash(ctx, user["id"].(string))
	if err != nil || !ok || hash != "sentinel" {
		t.Fatal("missing initial credential", err)
	}
	// A failure between the two inserts must leave the login available for retry.
	if _, err = db.Exec(ctx, "ALTER TABLE "+schema+".nxs_anomaly_user_credentials ADD CONSTRAINT force_failure CHECK (password_hash <> 'invalid')"); err != nil {
		t.Fatal(err)
	}
	if _, err = eng.CreateBootstrapAdmin(ctx, "retry", "invalid"); err == nil {
		t.Fatal("expected credential insert failure")
	}
	if u, err := st.FindUserByLogin(ctx, "retry"); err != nil || u != nil {
		t.Fatal("partial bootstrap persisted", err)
	}
	if u, err := eng.CreateBootstrapAdmin(ctx, "retry", "sentinel"); err != nil || u == nil {
		t.Fatal("retry failed", err)
	}
}
