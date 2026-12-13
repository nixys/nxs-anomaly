//go:build loadtest

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/engine"
	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/server"
	"github.com/nixys/nxs-anomaly/internal/store"
)

// Only stop a cluster created here. Never use a caller's database for crash tests.
func TestImpactHTTPRestart(t *testing.T) {
	if os.Getenv("NXS_ANOMALY_IMPACT_HTTP") != "1" {
		t.Skip("opt-in PostgreSQL crash test")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "pg")
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
	}
	run("initdb", "-D", data, "-U", "postgres", "-A", "trust", "--no-locale")
	start := func() {
		run("pg_ctl", "-D", data, "-o", "-h '' -k "+dir, "-l", filepath.Join(dir, "pg.log"), "-w", "start")
	}
	start()
	defer run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop")
	t.Setenv("NXS_ANOMALY_DB_DSN", "host="+dir+" user=postgres dbname=postgres sslmode=disable")
	t.Setenv("NXS_ANOMALY_NOTIFY_ON_RESOLVE", "false")
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, err := store.NewPostgreSQLStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := engine.New(st)
	provider := newStub()
	sink := httptest.NewServer(provider)
	defer sink.Close()
	const sources, services, alerts, recipients, rate = 4, 100, 1500, 3, 150
	if err := setup(ctx, st, e, sink.URL, recipients, sources); err != nil {
		t.Fatal(err)
	}
	team, err := e.CreateTeam(ctx, map[string]any{"name": "HTTP"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.ListCollectionPage(ctx, "integrations", map[string]any{"limit": sources})
	if err != nil {
		t.Fatal(err)
	}
	items := list["items"].([]map[string]any)
	if len(items) != sources {
		t.Fatal("missing integration")
	}
	for _, src := range items {
		if _, err := e.UpdateIntegration(ctx, src["id"].(string), map[string]any{"team_id": team["id"]}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range services {
		name := strconv.Itoa(i)
		var rules []impact.Rule
		for _, src := range items {
			rules = append(rules, impact.Rule{Integration: src["id"].(string), Labels: map[string]string{"service": name}, Percent: 100})
		}
		_, err := e.SaveBusinessImpact(ctx, map[string]any{
			"name": name, "team_id": team["id"], "enabled": true, "rules": rules,
			"rate": 50000, "off_rate": 0, "start": 0, "end": 0, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC",
		}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	api := httptest.NewServer(server.NewTestHandler(st, e))
	defer api.Close()
	client := api.Client()
	client.Timeout = 15 * time.Second
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	payloads := make([]map[string]any, alerts)
	groups := make([]string, alerts)
	var retryAt time.Time
	post := func(i int, resolve, offline bool) error {
		p := payloads[i]
		at := base.Add(time.Duration(i/services) * time.Minute)
		if p == nil {
			p = map[string]any{"title": fmt.Sprintf("%s%d:%d", titlePrefix, time.Now().UnixNano(), i),
				"dedupe_key": strconv.Itoa(i),
				"labels":     map[string]string{"service": strconv.Itoa(i % services), "seq": strconv.Itoa(i)},
				"status":     "firing", "starts_at": at.Format(time.RFC3339)}
			payloads[i] = p
		}
		if resolve {
			p["status"] = "resolved"
			p["ends_at"] = at.Add(2 * time.Minute).Format(time.RFC3339)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		url := api.URL + "/integrations/v1/webhook/" + items[i%sources]["key"].(string)
		resp, err := client.Post(url, "application/json", bytes.NewReader(raw))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if offline {
			seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
			if resp.StatusCode != http.StatusServiceUnavailable || err != nil || seconds < 1 || seconds > 30 {
				return fmt.Errorf("expected 503 with Retry-After, got %s", resp.Status)
			}
			retryAt = time.Now().Add(time.Duration(seconds) * time.Second)
			return nil
		}
		var result struct {
			Group  struct{ ID string }
			Result string
		}
		if resp.StatusCode != http.StatusAccepted {
			return fmt.Errorf("webhook %d: %s", i, resp.Status)
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return err
		}
		if result.Group.ID == "" || resolve && (result.Group.ID != groups[i] || result.Result != "resolved") {
			return fmt.Errorf("unexpected group for %d: %+v", i, result)
		}
		groups[i] = result.Group.ID
		return nil
	}
	// Leave a committed notification in the queue, then retry the next POST
	// through the same HTTP handler and connection pool after crash recovery.
	if err := post(0, false, false); err != nil {
		t.Fatal(err)
	}
	run("pg_ctl", "-D", data, "-m", "immediate", "-w", "stop")
	offlineErr := post(1, false, true)
	start()
	if offlineErr != nil {
		t.Fatal(offlineErr)
	}
	time.Sleep(time.Until(retryAt))
	if err := post(1, false, false); err != nil {
		t.Fatal(err)
	}
	workerCtx, cancel := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	for range 2 {
		worker := engine.New(st)
		workers.Go(func() {
			for workerCtx.Err() == nil {
				if _, err := worker.RunWorkerCycle(workerCtx); err != nil && workerCtx.Err() == nil {
					t.Error(err)
					return
				}
				time.Sleep(2 * time.Millisecond)
			}
		})
	}
	phase := func(first int, resolve bool) time.Duration {
		times := make([]time.Duration, alerts-first)
		begin := time.Now()
		var wg sync.WaitGroup
		for j := range sources {
			wg.Go(func() {
				for i := first + j; i < alerts; i += sources {
					scheduled := begin.Add(time.Duration(i-first) * time.Second / rate)
					time.Sleep(time.Until(scheduled))
					if err := post(i, resolve, false); err != nil {
						t.Error(err)
						return
					}
					times[i-first] = time.Since(scheduled)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		elapsed := time.Since(begin)
		slices.Sort(times)
		t.Logf("resolve=%v requests=%d elapsed=%s p95 incl. queue=%s", resolve, len(times), elapsed, times[len(times)*95/100])
		return elapsed
	}
	elapsed := phase(2, false)
	expected := map[string]bool{}
	for _, id := range groups {
		expected[id] = true
	}
	if len(expected) != alerts {
		t.Fatalf("expected %d independent groups, got %d", alerts, len(expected))
	}
	deadline := time.Now().Add(time.Minute)
	drained := false
	for time.Now().Before(deadline) {
		n, err := st.CountCollection(ctx, "notifications", map[string]any{"status": "delivered"})
		if err != nil {
			t.Fatal(err)
		}
		if n == alerts*recipients {
			drained = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	workers.Wait()
	report := buildReport(ctx, st, provider, expected, alerts, recipients, "baseline", 0, elapsed, drained, 0)
	t.Logf("delivery: %+v", report)
	if !report.Pass || len(provider.latencies) != alerts {
		t.Fatal("delivery check failed")
	}
	phase(0, true)
	// Each service has 15 overlapping two-minute signals, one minute apart.
	reportData, err := e.BusinessImpact(ctx, "", "", team["id"].(string), "")
	if err != nil {
		t.Fatal(err)
	}
	rows := reportData["rows"].([]impact.Row)
	if len(rows) != services || reportData["total"] != int64(80000000) {
		t.Fatalf("rows=%d total=%v", len(rows), reportData["total"])
	}
	for _, row := range rows {
		if row.End == nil || row.Cost != 800000 || len(row.Groups) != 15 {
			t.Fatalf("unexpected outage: %+v", row)
		}
	}
}
