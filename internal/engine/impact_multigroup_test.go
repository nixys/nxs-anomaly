package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/nixys/nxs-anomaly/internal/impact"
)

func TestImpactSharedOutageAcrossGroups(t *testing.T) {
	start := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	ack := start.Add(4 * time.Minute)
	end := start.Add(20 * time.Minute)
	o := impact.Outage{Start: start, End: end, FirstACK: &ack, Service: impact.Service{Rate: 100000, Zone: "UTC", Days: []int{1}}}
	for i := 0; i < 40; i++ {
		s := impact.Span{Group: fmt.Sprintf("g%d", i%3), Integration: "a", Start: start, End: end, Percent: 50}
		if i%2 == 0 {
			s.Percent = 100
			s.End = start.Add(10 * time.Minute)
		}
		o.Signals = append(o.Signals, s)
	}
	row, days := o.Calculate(start, end, nil)
	if row.Cost != 1500000 || len(row.Groups) != 3 || len(days) != 1 || days[0].Cost != row.Cost {
		t.Fatal(row, days)
	}
	before, _ := o.Calculate(start, ack, nil)
	after, _ := o.Calculate(ack, end, nil)
	if before.Cost != 400000 || after.Cost != 1100000 {
		t.Fatal(before, after)
	}
	e := &Engine{}
	e.analyzeOutage(&row, o, nil, start, end)
	if e.AnalyticsSupported() && (row.Analysis == nil || row.Analysis.Before != before.Cost || row.Analysis.After != after.Cost) {
		t.Fatal(row.Analysis)
	}
}
