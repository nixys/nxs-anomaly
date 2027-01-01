package engine

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/store"
)

func TestCorrelationEvidence(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	a := store.IncidentSignal{Incident: "a", Service: "checkout", Started: start, Episode: "old"}
	b := store.IncidentSignal{Incident: "b", Service: "db", Started: start.Add(5 * time.Minute)}
	graph := dependencies{"checkout": {"api": true}, "api": {"db": true}}
	if got := graph.score(&a, &b); got.Score != 35 || got.Upstream != "b" || !slices.Contains(got.Basis, "indirect") {
		t.Fatal(got)
	}
	a.Cluster, b.Cluster = "c", "c"
	if got := graph.score(&b, &a); got.Score != 45 || got.Upstream != "b" {
		t.Fatal(got)
	}
	graph["checkout"]["db"] = true
	if got := graph.score(&a, &b); got.Score != 60 || !slices.Contains(got.Basis, "direct") {
		t.Fatal(got)
	}
	graph["db"] = map[string]bool{"checkout": true}
	if got := graph.score(&a, &b); got.Upstream != "" {
		t.Fatal("cycle", got)
	}
	graph = dependencies{"checkout": {"cache": true}, "db": {"cache": true}}
	if got := graph.score(&a, &b); got.Score != 40 || got.Upstream != "" || !slices.Contains(got.Basis, "shared") {
		t.Fatal(got)
	}
	if got := (dependencies{}).score(&a, &b); got.Score != 0 {
		t.Fatal("similar labels only", got)
	}
	a.CorrelationID, b.CorrelationID = "secret-label", "secret-label"
	if got := (dependencies{}).score(&a, &b); got.Score != 70 {
		t.Fatal(got)
	}
	edges := []store.ServiceEdge{{From: "checkout", To: "db", Source: "configured"}}
	for _, change := range []func(*store.IncidentSignal, *store.IncidentSignal){
		func(a, b *store.IncidentSignal) { b.Started = b.Started.Add(time.Nanosecond) },
		func(a, b *store.IncidentSignal) { a.Started = time.Time{} },
		func(a, b *store.IncidentSignal) { b.CorrelationID = "other" },
		func(a, b *store.IncidentSignal) { a.Project, b.Project = "a", "b" },
		func(a, b *store.IncidentSignal) { a.Environment, b.Environment = "prod", "qa" },
		func(a, b *store.IncidentSignal) { a.Service = b.Service },
	} {
		x, y := a, b
		change(&x, &y)
		if rows := correlate([]store.IncidentSignal{x, y}, edges, nil); len(rows) != 0 {
			t.Fatal(rows)
		}
	}
	newer := a
	newer.Started = b.Started
	newer.Episode = "new"
	rows := correlate([]store.IncidentSignal{b, a, newer}, edges, nil)
	if len(rows) != 1 || rows[0].Seconds != 0 || rows[0].Score != 100 || rows[0].left.Episode != "new" {
		t.Fatal(rows)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "secret-label") {
		t.Fatal("internal labels leaked")
	}
}

func TestCorrelationClustersRespectBoundaries(t *testing.T) {
	signals := []store.IncidentSignal{{Incident: "a", Environment: "prod"}, {Incident: "b"}, {Incident: "c", Environment: "staging"}}
	pairs := []incidentRelation{{From: "a", To: "b", Status: "suggested"}, {From: "b", To: "c", Status: "accepted"}}
	if got := correlationClusters(pairs, signals); !reflect.DeepEqual(got, [][]string{{"b", "c"}}) {
		t.Fatal(got)
	}
	signals[2].Environment = "prod"
	if got := correlationClusters(pairs, signals); !reflect.DeepEqual(got, [][]string{{"a", "b", "c"}}) {
		t.Fatal(got)
	}
	pairs = append(pairs, incidentRelation{From: "a", To: "c", Status: "rejected"})
	if got := correlationClusters(pairs, signals); !reflect.DeepEqual(got, [][]string{{"b", "c"}}) {
		t.Fatal(got)
	}
}

func TestTechnicalDependencies(t *testing.T) {
	card := map[string]any{"name": "web", "criticality": "P2"}
	i := map[string]any{}
	set := func() error { return parseTechnicalService(i, map[string]any{"technical_service": card}) }
	for _, v := range []any{"db", []string{"web"}, []string{" "}, []string{"db", " db "}, []any{123}, []string{strings.Repeat("x", 201)}} {
		card["depends_on"] = v
		if set() == nil {
			t.Fatal(v)
		}
	}
	card["depends_on"] = []string{" api "}
	if err := set(); err != nil {
		t.Fatal(err)
	}
	delete(card, "depends_on")
	if err := set(); err != nil || !reflect.DeepEqual(i["technical_service"].(map[string]any)["depends_on"], []string{"api"}) {
		t.Fatal(i, err)
	}
	card["depends_on"] = []string{}
	if err := set(); err != nil || i["technical_service"].(map[string]any)["depends_on"] != nil {
		t.Fatal(i, err)
	}
}

func TestCorrelationRejectionSurvivesTopologyChange(t *testing.T) {
	now := time.Now()
	signals := []store.IncidentSignal{
		{Incident: "a", Service: "a", Started: now},
		{Incident: "b", Service: "b", Started: now},
		{Incident: "c", Service: "c", Started: now},
	}
	edges := []store.ServiceEdge{{From: "a", To: "b"}, {From: "b", To: "c"}}
	// A and C no longer have a direct edge or a qualifying indirect proposal.
	signals[0].Started = now.Add(-2 * time.Minute)
	signals[2].Started = now.Add(2 * time.Minute)
	rows := correlate(signals, edges, []store.CorrelationDecision{{From: "a", To: "c", Status: "rejected"}})
	if groups := correlationClusters(rows, signals); len(rows) != 3 || len(groups) != 1 || len(groups[0]) != 2 {
		t.Fatal(rows, groups)
	}
}
