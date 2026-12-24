package impact

import (
	"testing"
	"time"
)

func TestObjectiveCalendar(t *testing.T) {
	start := time.Date(2026, 1, 9, 17, 55, 0, 0, time.UTC)
	p := ObjectivePolicy{Zone: "UTC", Days: []int{1, 2, 3, 4, 5}, Start: 540, End: 1080, Ack: 15, Response: 30, Recovery: 120, Pause: true}
	want := time.Date(2026, 1, 12, 9, 10, 0, 0, time.UTC)
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	ack := start.Add(4 * time.Minute)
	o := Outage{Start: start, FirstACK: &ack, Service: Service{Policy: &p, Rules: []Rule{{Integration: "db"}}}}
	clocks := o.ObjectiveClocks(want, nil)
	if !clocks["ack"].Deadline.Equal(want) || clocks["ack"].Status != "met" || clocks["response"].Status != "pending" || clocks["recovery"].Status != "pending" {
		t.Fatal(clocks)
	}
	p.Holidays = []string{"2026-01-12"}
	pauses := []Span{{Integration: "db", Start: start, End: start.Add(3 * time.Minute)}, {Integration: "db", Start: start.Add(time.Minute), End: start.Add(3 * time.Minute)}}
	clocks = o.ObjectiveClocks(want.Add(48*time.Hour), pauses)
	if !clocks["ack"].Deadline.Equal(want.Add(24*time.Hour+3*time.Minute)) || clocks["ack"].Elapsed != 60 || clocks["response"].Status != "overdue" {
		t.Fatal(clocks)
	}
	p.Holidays = []string{"not-a-date"}
	if p.Validate() == nil {
		t.Fatal("invalid holiday")
	}
}

func TestObjectiveDST(t *testing.T) {
	p := ObjectivePolicy{Zone: "America/New_York", Days: []int{7}, Start: 60, End: 240, Ack: 120}
	if p.Validate() != nil {
		t.Fatal("calendar")
	}
	for _, start := range []time.Time{time.Date(2026, 3, 8, 6, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC)} {
		o := Outage{Start: start, Service: Service{Policy: &p}}
		clock := o.ObjectiveClocks(start.Add(3*time.Hour), nil)["ack"]
		if !clock.Deadline.Equal(start.Add(2*time.Hour)) || clock.Status != "overdue" {
			t.Fatal(clock)
		}
	}
}

func TestObjectiveSummary(t *testing.T) {
	end := time.Now()
	var rows []Row
	for i, status := range []string{"met", "late", "pending", "overdue", "met"} {
		due := end.Add(-time.Hour)
		if i == 2 || i == 4 {
			due = end.Add(time.Hour)
		}
		rows = append(rows, Row{Objectives: map[string]ObjectiveClock{"ack": {Deadline: due, Elapsed: int64(i+1) * 60, Status: status}}})
	}
	v := SummarizeClocks(rows, end)["ack"]
	if v.Matured != 3 || v.OnTime != 1 || v.Pending != 1 || v.Overdue != 1 || v.Completed != 3 || v.P50 != 120 || v.P95 != 300 {
		t.Fatal(v)
	}
}
