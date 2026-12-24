package impact

import (
	"errors"
	"slices"
	"time"
)

// ObjectivePolicy is snapshotted with the outage. It is independent of the
// financial rate calendar and of operational group/incident transitions.
type ObjectivePolicy struct {
	BurnUser  string   `json:"burn_user_id,omitempty"`
	BurnLimit int      `json:"burn_limit,omitempty"`
	Target    int      `json:"target_ppm,omitempty"`
	Weighted  bool     `json:"weighted,omitempty"`
	Version   string   `json:"version,omitempty"`
	Zone      string   `json:"timezone"`
	Days      []int    `json:"days"`
	Start     int      `json:"start"`
	End       int      `json:"end"`
	Holidays  []string `json:"holidays,omitempty"`
	Pause     bool     `json:"pause_maintenance"`
	Ack       int      `json:"ack_minutes"`
	Response  int      `json:"response_minutes"`
	Recovery  int      `json:"recovery_minutes"`
}

type ObjectiveClock struct {
	Version  string     `json:"version"`
	Deadline time.Time  `json:"deadline"`
	Stopped  *time.Time `json:"stopped_at,omitempty"`
	Elapsed  int64      `json:"elapsed_seconds"`
	Status   string     `json:"status"`
}

func (p ObjectivePolicy) Validate() error {
	invalid := errors.New("invalid objective calendar or targets")
	if p.Zone == "" || p.Zone == "Local" || len(p.Days) == 0 || len(p.Days) > 7 || p.Start < 0 || p.Start >= 1440 || p.End < 0 || p.End >= 1440 || len(p.Holidays) > 366 {
		return invalid
	}
	if _, err := time.LoadLocation(p.Zone); err != nil {
		return invalid
	}
	seen := map[int]bool{}
	for _, day := range p.Days {
		if day < 1 || day > 7 || seen[day] {
			return invalid
		}
		seen[day] = true
	}
	for _, date := range p.Holidays {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return invalid
		}
	}
	minutes := (p.End - p.Start + 1440) % 1440
	if minutes == 0 {
		minutes = 1440
	}
	for _, n := range []int{p.Ack, p.Response, p.Recovery} {
		if n < 0 || n > minutes*len(p.Days)*52 {
			return invalid
		}
	}
	if p.Target < 0 || p.Target >= 1000000 || p.Ack+p.Response+p.Recovery+p.Target == 0 {
		return invalid
	}
	return nil
}

func (p ObjectivePolicy) calendar() Service {
	return Service{Zone: p.Zone, Days: p.Days, Start: p.Start, End: p.End, Rate: 1}
}

func (o Outage) ObjectiveClocks(to time.Time, windows []Span) map[string]ObjectiveClock {
	p := o.Service.Policy
	if p == nil || p.Validate() != nil || o.Start.IsZero() || o.Start.After(to) {
		return nil
	}
	pauses := []Span{}
	if p.Pause {
		sources := map[string]bool{}
		for _, r := range o.Service.Rules {
			sources[r.Integration] = true
		}
		for _, w := range windows {
			if sources[w.Integration] && w.End.After(o.Start) && w.End.After(w.Start) {
				pauses = append(pauses, w)
			}
		}
		slices.SortFunc(pauses, func(a, b Span) int { return a.Start.Compare(b.Start) })
	}
	result := map[string]ObjectiveClock{}
	add := func(key string, n int, stop *time.Time) {
		if n == 0 {
			return
		}
		if stop != nil && (stop.After(to) || stop.Before(o.Start)) {
			stop = nil
		}
		until := to
		if stop != nil {
			until = *stop
		}
		deadline, elapsed := p.measure(o.Start, until, time.Duration(n)*time.Minute, pauses)
		status := "pending"
		if stop != nil {
			status = "met"
			if stop.After(deadline) {
				status = "late"
			}
		} else if !to.Before(deadline) {
			status = "overdue"
		}
		result[key] = ObjectiveClock{Version: p.Version, Deadline: deadline, Stopped: stop, Elapsed: int64(elapsed / time.Second), Status: status}
	}
	add("ack", p.Ack, o.FirstACK)
	add("response", p.Response, o.CustomerResponse)
	add("recovery", p.Recovery, &o.End)
	return result
}

func (p ObjectivePolicy) measure(start, stop time.Time, target time.Duration, pauses []Span) (time.Time, time.Duration) {
	calendar := p.calendar()
	loc, _ := time.LoadLocation(p.Zone)
	holidays := map[string]bool{}
	for _, date := range p.Holidays {
		holidays[date] = true
	}
	var deadline time.Time
	var used, elapsed time.Duration
	for at := start; deadline.IsZero() || at.Before(stop); {
		for len(pauses) > 0 && !pauses[0].End.After(at) {
			pauses = pauses[1:]
		}
		if len(pauses) > 0 && !pauses[0].Start.After(at) {
			at = pauses[0].End
			continue
		}
		local := at.In(loc)
		next := calendar.nextBoundary(local)
		if len(pauses) > 0 && pauses[0].Start.Before(next) {
			next = pauses[0].Start
		}
		if calendar.rate(local) != 0 && !holidays[local.Format(time.DateOnly)] {
			if at.Before(stop) {
				end := next
				if stop.Before(end) {
					end = stop
				}
				elapsed += end.Sub(at)
			}
			if deadline.IsZero() && used+next.Sub(at) >= target {
				deadline = at.Add(target - used).UTC()
			}
			used += next.Sub(at)
		}
		at = next
	}
	return deadline, elapsed
}

type ClockStats struct {
	Matured   int   `json:"matured"`
	OnTime    int   `json:"on_time"`
	Pending   int   `json:"pending"`
	Overdue   int   `json:"overdue"`
	Completed int   `json:"completed"`
	P50       int64 `json:"p50_seconds"`
	P95       int64 `json:"p95_seconds"`
}

// Only matured obligations contribute to compliance. Response latency uses
// the independent sample of all completed responses, including early ones.
func SummarizeClocks(rows []Row, to time.Time) map[string]ClockStats {
	out := map[string]ClockStats{}
	samples := map[string][]int64{}
	for _, r := range rows {
		for k, c := range r.Objectives {
			v := out[k]
			if !c.Deadline.After(to) {
				v.Matured++
				if c.Status == "met" {
					v.OnTime++
				}
			}
			switch c.Status {
			case "pending":
				v.Pending++
			case "overdue":
				v.Overdue++
			case "met", "late":
				samples[k] = append(samples[k], c.Elapsed)
			}
			out[k] = v
		}
	}
	for k, x := range samples {
		slices.Sort(x)
		v := out[k]
		v.Completed = len(x)
		v.P50 = x[(len(x)*50-1)/100]
		v.P95 = x[(len(x)*95-1)/100]
		out[k] = v
	}
	return out
}
