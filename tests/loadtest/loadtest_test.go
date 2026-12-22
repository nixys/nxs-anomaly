//go:build loadtest

package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/store"
)

type deliveredStore struct {
	store.PostgreSQLStore
	rows int
}

func (s deliveredStore) CountCollection(context.Context, string, map[string]any) (int, error) {
	return s.rows, nil
}

func TestRecipientCoverage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		paths    []string
		reclaims int64
		pass     bool
	}{
		{"complete", []string{"/u/0", "/u/1", "/u/2"}, 0, true},
		{"missing", []string{"/u/0"}, 0, false},
		{"repeat masks missing", []string{"/u/0", "/u/0", "/u/2"}, 1, false},
		{"unexpected recipient", []string{"/u/0", "/u/1", "/u/99"}, 0, false},
		{"reclaim repeated an effect", []string{"/u/0", "/u/0", "/u/1", "/u/2"}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sh := newStub()
			sh.firstSeen["grp"] = time.Now()
			for _, path := range tc.paths {
				sh.count[delivery{"grp", path}]++
			}
			r := buildReport(context.Background(), deliveredStore{rows: 3}, sh, map[string]bool{"grp": true}, 1, 3, "baseline", 0, time.Second, true, tc.reclaims)
			if r.Pass != tc.pass {
				t.Fatalf("pass=%v failures=%v", r.Pass, r.Failures)
			}
		})
	}
}

func TestConcurrentRedelivery(t *testing.T) {
	sh := newStub()
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			r := httptest.NewRequest("POST", "/u/0", strings.NewReader(`{"groupKey":"grp"}`))
			r.Header.Set("Idempotency-Key", "ntf_1")
			w := httptest.NewRecorder()
			sh.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Errorf("status %d", w.Code)
			}
		})
	}
	wg.Wait()
	r := buildReport(t.Context(), deliveredStore{rows: 1}, sh, map[string]bool{"grp": true}, 1, 1, "worker_kill", 0, time.Second, true, 11)
	if !r.Pass || r.TotalDeliveries != 1 || r.SuppressedRetries != 11 {
		t.Fatalf("%+v", r)
	}
}
