package impact

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestImpactIntervals(t *testing.T) {
	base := time.Date(2026, 1, 5, 8, 55, 0, 0, time.UTC)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }
	svc := Service{Rate: 50000, OffRate: 10000, Zone: "UTC", Days: []int{1}, Start: 540, End: 1080}
	signal := func(id string, first, last, p int) Span {
		return Span{Integration: id, Start: at(first), End: at(last), Percent: p}
	}
	o := Outage{Service: svc, Start: base, End: at(20), Signals: []Span{signal("a", 0, 15, 50), signal("b", 5, 20, 30)}}
	// 5 off-hours at 50%, 10 business minutes at 50%, 5 at 30%.
	row, _ := o.Calculate(base, at(20), nil)
	if row.Cost != 350000 || row.Seconds != 1200 {
		t.Fatal(row)
	}
	// The second integration still contributes 30% while the first is maintained.
	row, _ = o.Calculate(at(5), at(10), []Span{signal("a", 5, 9, 0), signal("a", 8, 12, 0), signal("b", 6, 7, 0)})
	if row.Cost != 60000 || row.Seconds != 240 {
		t.Fatal(row)
	}
	o.End = time.Time{}
	o.Signals = []Span{{Integration: "a", Start: at(5), Percent: 100}, {Integration: "b", Start: at(5), Percent: 100}, {Integration: "c", Start: at(5), Percent: 100}}
	row, _ = o.Calculate(at(5), at(15), nil)
	if row.Cost != 500000 || row.Percent != 100 || row.CurrentRate != 50000 || row.End != nil {
		t.Fatal(row)
	}
	row, _ = o.Calculate(at(5), at(5).Add(10*time.Second), nil)
	if row.Cost != 8333 {
		t.Fatal(row)
	}
}

func TestImpactCalendar(t *testing.T) {
	for _, test := range []struct {
		name, zone, start              string
		day, begin, end, minutes, want int
	}{
		{"Monday overnight", "Asia/Novosibirsk", "2026-01-05T14:00:00Z", 1, 1320, 120, 360, 240},
		{"Sunday overnight", "UTC", "2026-01-04T22:00:00Z", 7, 1320, 120, 300, 240},
		{"skipped hour", "Europe/Berlin", "2026-03-29T00:00:00Z", 7, 60, 240, 240, 120},
		{"repeated hour", "Europe/Berlin", "2026-10-25T00:00:00Z", 7, 120, 180, 180, 120},
		{"off days", "UTC", "2026-01-05T00:00:00Z", 2, 0, 0, 1440, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			start, err := time.Parse(time.RFC3339, test.start)
			if err != nil {
				t.Fatal(err)
			}
			o := Outage{Service: Service{Zone: test.zone, Rate: 100, Start: test.begin, End: test.end, Days: []int{test.day}}, Start: start, Signals: []Span{{Start: start, Percent: 100}}}
			row, days := o.Calculate(start, start.Add(time.Duration(test.minutes)*time.Minute), nil)
			var total int64
			for _, d := range days {
				total += d.Cost
			}
			if row.Cost != int64(test.want*100) || total != row.Cost {
				t.Fatal(row, days)
			}
		})
	}
}

func TestImpactRules(t *testing.T) {
	s := Service{Name: "DB", Team: "DBA", Zone: "UTC", Days: []int{1}, Rules: []Rule{{Integration: "a", Labels: map[string]string{"env": "prod"}, Percent: 30}, {Integration: "a", Labels: map[string]string{"env": "prod", "service": "db"}, Percent: 50}}}
	labels := map[string]string{"env": "prod", "service": "db"}
	if s.Validate() != nil || s.Match("a", labels) != 50 || s.Match("b", labels) != 0 {
		t.Fatal(s)
	}
	s.Rules[0].Percent = 101
	if s.Validate() == nil {
		t.Fatal("invalid degradation accepted")
	}
}
