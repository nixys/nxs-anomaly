package impact

import (
	"slices"
	"time"
)

// Time budgets use seconds, request budgets use requests. An absent sample
// is unknown, even when no failure has been reported.
type Availability struct {
	eligibleNS, badHundredthNS int64
	Status                     string  `json:"status"`
	Unit                       string  `json:"unit"`
	Eligible                   float64 `json:"eligible"`
	Bad                        float64 `json:"bad"`
	Budget                     float64 `json:"budget"`
	Remaining                  float64 `json:"remaining"`
	SLI                        float64 `json:"sli"`
	Burn                       float64 `json:"burn"`
}

func availability(target int, eligible, bad float64, unit string) Availability {
	v := Availability{Status: "unknown", Unit: unit}
	if target <= 0 || target >= 1000000 || eligible <= 0 || bad < 0 || bad > eligible {
		return v
	}
	v.Eligible, v.Bad = eligible, bad
	v.SLI = 1 - bad/eligible
	v.Budget = eligible * float64(1000000-target) / 1000000
	v.Remaining = v.Budget - bad
	v.Burn = bad / v.Budget
	v.Status = "met"
	if v.Remaining < 0 {
		v.Status = "breached"
	}
	return v
}

func RequestAvailability(target int, good, eligible int64, complete bool) Availability {
	if !complete || good < 0 || good > eligible || eligible > maxAmount {
		return Availability{Status: "unknown", Unit: "requests"}
	}
	return availability(target, float64(eligible), float64(eligible-good), "requests")
}

func (p ObjectivePolicy) Availability(from, to time.Time, spans, maintenance []Span) Availability {
	unknown := Availability{Status: "unknown", Unit: "seconds"}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour || p.Validate() != nil || p.Target == 0 {
		return unknown
	}
	// The highest concurrent degradation wins. Use the same calendar boundaries
	// for both numerator and denominator, independent of financial rates.
	type change struct {
		at         time.Time
		pct, delta int
	}
	edges := []change{{from, 0, 0}, {to, 0, 0}}
	add := func(s Span, level int) {
		if !s.Start.Before(to) || !s.End.IsZero() && !s.End.After(from) {
			return
		}
		if s.Start.Before(from) {
			s.Start = from
		}
		if s.End.IsZero() || s.End.After(to) {
			s.End = to
		}
		if !s.Start.Before(s.End) {
			return
		}
		edges = append(edges, change{s.Start, level, 1}, change{s.End, level, -1})
	}
	for _, s := range spans {
		if s.Percent < 1 || s.Percent > 100 {
			return unknown
		}
		if p.Weighted || s.Percent == 100 {
			add(s, s.Percent)
		}
	}
	if p.Pause {
		for _, w := range maintenance {
			add(w, 0)
		}
	}
	slices.SortFunc(edges, func(a, b change) int { return a.at.Compare(b.at) })
	var active [101]int
	var eligible time.Duration
	var bad int64
	cal := p.calendar()
	loc, _ := time.LoadLocation(p.Zone)
	holidays := map[string]bool{}
	for _, day := range p.Holidays {
		holidays[day] = true
	}
	for i, e := range edges[:len(edges)-1] {
		active[e.pct] += e.delta
		end := edges[i+1].at
		if active[0] > 0 || !end.After(e.at) {
			continue
		}
		pct := 100
		for pct > 0 && active[pct] == 0 {
			pct--
		}
		for t := e.at; t.Before(end); {
			local := t.In(loc)
			next := cal.nextBoundary(local)
			if end.Before(next) {
				next = end
			}
			if cal.rate(local) != 0 && !holidays[local.Format(time.DateOnly)] {
				eligible += next.Sub(t)
				bad += int64(next.Sub(t)) * int64(pct)
			}
			t = next
		}
	}
	v := availability(p.Target, eligible.Seconds(), float64(bad)/1e11, "seconds")
	v.eligibleNS, v.badHundredthNS = int64(eligible), bad
	return v
}
