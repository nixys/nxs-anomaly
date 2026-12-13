package tests

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/impact"
)

// Set NXS_ANOMALY_IMPACT_LOAD to 1 (burst) or 150 (paced) and point NXS_ANOMALY_TEST_DATABASE_URL at
// a disposable database. Run this test alone with -count=1 -v.
func TestBusinessImpactLoad(t *testing.T) {
	mode := os.Getenv("NXS_ANOMALY_IMPACT_LOAD")
	if mode != "1" && mode != "150" {
		t.Skip("opt-in impact load test")
	}
	ctx := authz.NewContext(t.Context(), authz.Actor{Kind: authz.KindUser, Role: authz.RoleAdmin, ID: "admin"})
	st, e := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	team, err := e.CreateTeam(ctx, map[string]any{"name": "Load"})
	if err != nil {
		t.Fatal(err)
	}
	const workers, services = 4, 100
	cycles := 4
	if mode == "150" {
		cycles = 45 // 9,000 events over one minute
	}
	var sources [workers]map[string]any
	for i := range sources {
		sources[i], err = e.CreateIntegration(ctx, map[string]any{"name": fmt.Sprint("Source", i), "team_id": team["id"]})
		if err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	run := func(prefix string) {
		var wg sync.WaitGroup
		var samples [workers][]time.Duration
		begin := time.Now()
		for i, src := range sources {
			wg.Go(func() {
				for c := range cycles {
					at := base.Add(time.Duration(2*c) * time.Minute)
					for j := i; j < services; j += workers {
						name := fmt.Sprint(prefix, j)
						p := map[string]any{"title": name, "labels": map[string]any{"service": name}, "starts_at": at.Format(time.RFC3339)}
						for _, status := range []string{"firing", "resolved"} {
							p["status"] = status
							if status == "resolved" {
								p["ends_at"] = at.Add(time.Minute).Format(time.RFC3339)
							}
							start := time.Now()
							if mode == "150" {
								// Measure from scheduled arrival to include any backlog.
								n := len(samples[i])*workers + i
								start = begin.Add(time.Duration(n) * time.Second / 150)
								time.Sleep(time.Until(start))
							}
							if _, err := e.IngestAlert(ctx, src["key"].(string), p); err != nil {
								t.Error(err)
								return
							}
							samples[i] = append(samples[i], time.Since(start))
						}
					}
				}
			})
		}
		wg.Wait()
		elapsed := time.Since(begin)
		if t.Failed() {
			t.FailNow()
		}
		times := slices.Concat(samples[:]...)
		slices.Sort(times)
		t.Logf("%s: %d events, %.1f/s, p50=%v p95=%v", prefix, len(times), float64(len(times))/elapsed.Seconds(), times[len(times)/2], times[len(times)*95/100])
	}
	if mode == "1" {
		run("baseline")
	}
	for n := range services {
		name := fmt.Sprint("svc", n)
		var rules []impact.Rule
		for _, src := range sources {
			rules = append(rules, impact.Rule{Integration: src["id"].(string), Labels: map[string]string{"service": name}, Percent: 100})
		}
		_, err := e.SaveBusinessImpact(ctx, map[string]any{"name": name, "team_id": team["id"], "rate": 50000, "off_rate": 0, "start": 0, "end": 0, "enabled": true, "days": []int{1, 2, 3, 4, 5, 6, 7}, "timezone": "UTC", "rules": rules}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	run("svc")
	start := time.Now()
	report, err := e.BusinessImpact(ctx, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := len(report["rows"].([]impact.Row))
	t.Logf("%d outages, total=%v kopecks, report=%v", rows, report["total"], time.Since(start))
	if rows != cycles*services || report["total"] != int64(50000*cycles*services) {
		t.Fatal("incorrect outage count or total")
	}
}
