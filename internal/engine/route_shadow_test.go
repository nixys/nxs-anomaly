package engine

import (
	"fmt"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
)

type shadowSink struct {
	noopMetrics
	same, changed, dropped, errors atomic.Int64
}

func (s *shadowSink) IncRouteShadow(result string) {
	switch result {
	case "same":
		s.same.Add(1)
	case "changed":
		s.changed.Add(1)
	case "dropped":
		s.dropped.Add(1)
	case "error":
		s.errors.Add(1)
	}
}
func waitShadow(t *testing.T, s *routeShadow) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for s.busy.Load() {
		if time.Now().After(until) {
			t.Fatal("probe stuck")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRouteShadow(t *testing.T) {
	t.Setenv("ROUTE_SHADOW_INTEGRATION_ID", "int-1")
	t.Setenv("ROUTE_SHADOW_CHAIN_ID", "alternate")
	for _, v := range []string{"", "0", "9", "x"} {
		t.Setenv("ROUTE_SHADOW_EVERY", v)
		if shadowFromEnv() != nil {
			t.Fatal(v)
		}
	}
	t.Setenv("ROUTE_SHADOW_EVERY", "10")
	m := ingestStore()
	m.seed("escalation_chains", map[string]any{"id": "alternate", "steps": []any{map[string]any{"kind": StepResolve}}})
	e := crudEngine(m)
	e.shadow = shadowFromEnv()
	sink := &shadowSink{}
	e.SetMetricsSink(sink)
	for i := range 10 {
		ingestOne(t, e, fmt.Sprint(i))
	}
	waitShadow(t, e.shadow)
	if sink.changed.Load() != 1 || len(m.data["notifications"]) != 10 {
		t.Fatal("unexpected shadow or live delivery count", sink.changed.Load(), len(m.data["notifications"]))
	}
	e.shadow.busy.Store(true)
	for i := range 10 {
		ingestOne(t, e, fmt.Sprint(i+10))
	}
	if sink.dropped.Load() != 1 || len(m.data["notifications"]) != 20 {
		t.Fatal("busy probe interfered with delivery")
	}
	// Force a panic in the read path, after sampling.
	broken := &Engine{shadow: &routeShadow{integration: "int-1", every: 1}, metrics: sink}
	broken.sampleRoute("int-1", &preparedAlert{}, "", func() *store.State { return nil })
	waitShadow(t, broken.shadow)
	if sink.errors.Load() != 1 {
		t.Fatal("unobserved panic")
	}
}

// Use only an empty disposable database. Alternate paired blocks so database
// growth and warm-up affect both sides. The adapter is local log only.
func TestRouteShadowPostgres(t *testing.T) {
	dsn := os.Getenv("NXS_ANOMALY_TEST_SHADOW_DB_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	t.Setenv("NXS_ANOMALY_DB_DSN", dsn)
	ctx := t.Context()
	st, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	state, err := st.ReadCollections(ctx, []string{"integrations", "notifications", "users"})
	if err != nil || len(state.Integrations)+len(state.Notifications)+len(state.Users) > 0 {
		t.Fatal("requires empty database", err)
	}
	m := ingestStore()
	m.seed("escalation_chains", map[string]any{"id": "alternate", "steps": []any{map[string]any{"kind": StepResolve}}})
	for _, col := range []string{"users", "escalation_chains", "integrations"} {
		for _, row := range m.data[col] {
			if col == "users" {
				row["priority"] = 1
				row["notification_targets"] = []any{map[string]any{"type": "log"}}
			}
			row["created_at"] = "2026-12-22T00:00:00Z"
			row["updated_at"] = row["created_at"]
			if err := st.UpsertItem(ctx, col, row); err != nil {
				t.Fatal(err)
			}
		}
	}
	e := New(st)
	sink := &shadowSink{}
	e.SetMetricsSink(sink)
	shadow := &routeShadow{integration: "int-1", candidate: "alternate", every: 10}
	var ingest, delivery [2][]time.Duration
	// Short ABBA blocks interleave both modes across changes in database size
	// and background load. Keep the 50-event warmup outside the distributions.
	const size = 5
	blocks := 400
	if os.Getenv("NXS_ANOMALY_TEST_SHADOW_LONG") == "1" {
		blocks = 4000
	}
	for block := -10; block < blocks; block++ {
		mode := 0
		if block%4 == 1 || block%4 == 2 {
			mode = 1
		}
		e.shadow = nil
		if mode == 1 {
			e.shadow = shadow
		}
		for i := range size {
			title := fmt.Sprintf("synthetic-%d-%d", block, i)
			start := time.Now()
			ingestOne(t, e, title)
			mid := time.Now()
			out, err := e.ProcessNotificationDeliveries(ctx)
			end := time.Now()
			if err != nil || len(out) != 1 {
				t.Fatal("delivery count", len(out), err)
			}
			n := model.WrapNotification(out[0])
			if n.UserID() != "usr-1" || n.Channel() != "log" || n.Status() != model.NotificationDelivered {
				t.Fatal("unexpected delivery", out)
			}
			if block >= 0 {
				ingest[mode] = append(ingest[mode], mid.Sub(start))
				delivery[mode] = append(delivery[mode], end.Sub(mid))
			}
		}
		waitShadow(t, shadow)
		if block >= 0 && (block+1)%800 == 0 {
			for mode := range 2 {
				a := slices.Clone(ingest[mode][len(ingest[mode])-2000:])
				b := slices.Clone(delivery[mode][len(delivery[mode])-2000:])
				slices.Sort(a)
				slices.Sort(b)
				t.Logf("segment=%d shadow=%d n=2000 ingest_p95=%s delivery_p95=%s", (block+1)/800, mode, a[1899], b[1899])
			}
		}
	}
	for mode := range 2 {
		slices.Sort(ingest[mode])
		slices.Sort(delivery[mode])
		t.Logf("shadow=%d n=%d ingest_p95=%s delivery_p95=%s", mode, len(ingest[mode]), ingest[mode][len(ingest[mode])*95/100-1], delivery[mode][len(delivery[mode])*95/100-1])
	}
	t.Logf("changed=%d dropped=%d errors=%d", sink.changed.Load(), sink.dropped.Load(), sink.errors.Load())
	if sink.changed.Load() == 0 || sink.errors.Load() != 0 || sink.changed.Load()+sink.dropped.Load() != int64(blocks*size/20) {
		t.Fatal("unexpected shadow results")
	}
}
