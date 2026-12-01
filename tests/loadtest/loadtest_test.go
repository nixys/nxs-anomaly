//go:build loadtest

package main

import (
	"context"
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
		{"recovered claim", []string{"/u/0", "/u/0", "/u/1", "/u/2"}, 1, true},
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
