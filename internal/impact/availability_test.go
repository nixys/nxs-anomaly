package impact

import (
	"math"
	"testing"
	"time"
)

func TestAvailabilityScenarioD(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(30 * 24 * time.Hour)
	p := ObjectivePolicy{Zone: "UTC", Days: []int{1, 2, 3, 4, 5, 6, 7}, Target: 999000}
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	spans := []Span{{Start: start, End: at(10), Percent: 100}, {Start: at(5), End: at(20), Percent: 50}, {Start: start, End: at(9), Percent: 100}}
	check := func(s Availability, bad int) {
		t.Helper()
		if s.Eligible != 2592000 || s.Bad != float64(bad*60) || math.Abs(s.Budget-2592) > 1e-8 || math.Abs(s.Remaining-(2592-float64(bad*60))) > 1e-8 {
			t.Fatal(s)
		}
	}
	check(p.Availability(start, end, spans, nil), 10)
	p.Weighted = true
	check(p.Availability(start, end, spans, nil), 15)
	p.Weighted = false
	spans = append(spans, Span{Start: at(30), End: at(68), Percent: 100})
	result := p.Availability(start, end, spans, nil)
	check(result, 48)
	if result.Status != "breached" || math.Abs(result.SLI*100-99.88889) > 0.00001 {
		t.Fatal(result)
	}
	p.Pause = true
	got := p.Availability(start, end, spans, []Span{{Start: start, End: at(5)}, {Start: at(2), End: at(6)}})
	if got.Bad != 42*60 || got.Eligible != 2592000-360 {
		t.Fatal(got)
	}
	if r := p.Availability(start, end, nil, []Span{{Start: start, End: end}}); r.Status != "unknown" {
		t.Fatal(r)
	}
}
func TestRequestSLI(t *testing.T) {
	if r := RequestAvailability(999000, 990, 1000, true); r.Burn != 10 || r.Status != "breached" {
		t.Fatal(r)
	}
	for _, r := range []Availability{RequestAvailability(999000, 0, 0, true), RequestAvailability(999000, 9, 10, false), RequestAvailability(999000, 11, 10, true)} {
		if r.Status != "unknown" {
			t.Fatal(r)
		}
	}
}
