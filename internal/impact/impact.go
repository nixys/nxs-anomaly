// Package impact calculates estimated service loss in hundredths of the selected currency.
package impact

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type Rule struct {
	Integration string            `json:"integration_id"`
	Labels      map[string]string `json:"labels"`
	Percent     int               `json:"percent"`
}
type Escalation struct {
	User      string `json:"user_id"`
	Limit     int64  `json:"limit"`
	PerMinute bool   `json:"per_minute"`
}
type Review struct {
	Actual   int64     `json:"actual"`
	Penalty  int64     `json:"penalty"`
	Recovery int64     `json:"recovery"`
	Cause    string    `json:"cause"`
	Note     string    `json:"note"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
}
type Service struct {
	Policy       *ObjectivePolicy `json:"objectives,omitempty"`
	HasMetric    bool             `json:"has_metric,omitempty"`
	Priority     string           `json:"priority,omitempty"`
	StaleMinutes int              `json:"stale_minutes,omitempty"`
	Customer     string           `json:"customer,omitempty"`
	Model        string           `json:"model,omitempty"`
	OrderUnit    string           `json:"order_unit,omitempty"`
	Query        string           `json:"promql,omitempty"`
	Escalations  []Escalation     `json:"escalations,omitempty"`
	Currency     string           `json:"currency,omitempty"`
	DependsOn    []string         `json:"depends_on,omitempty"`
	RevenueGroup string           `json:"revenue_group,omitempty"`
	Thresholds   []int64          `json:"thresholds,omitempty"`
	ID           string           `json:"id"`
	Team         string           `json:"team_id"`
	Name         string           `json:"name"`
	Enabled      bool             `json:"enabled"`
	Rate         int64            `json:"rate"`
	OffRate      int64            `json:"off_rate"`
	Zone         string           `json:"timezone"`
	Days         []int            `json:"days"`  // ISO weekdays, Monday = 1
	Start        int              `json:"start"` // minutes after midnight; equal bounds mean 24 hours
	End          int              `json:"end"`
	Rules        []Rule           `json:"rules"`
}

// Snapshots created before currency selection were always in RUB.
func (s Service) CurrencyCode() string {
	if s.Currency == "" {
		return "RUB"
	}
	return s.Currency
}
func ValidCurrency(code string) bool {
	switch code {
	case "RUB", "USD", "EUR", "GBP", "CNY", "KZT", "BYN", "AMD", "KGS", "UZS", "GEL", "TRY", "AED", "INR", "CHF", "CAD", "AUD", "BRL", "PLN", "UAH":
		return true
	}
	return false
}
func (s Service) Validate() error {
	if s.Policy != nil {
		if err := s.Policy.Validate(); err != nil {
			return err
		}
	}
	if !slices.Contains([]string{"", "P1", "P2", "P3", "P4"}, s.Priority) || s.StaleMinutes < 0 || s.StaleMinutes > 525600 || len(s.Customer) > 200 || len(s.Query) > 4096 || len(s.Escalations) > 32 || !slices.Contains([]string{"", "revenue", "profit", "labor", "recovery", "sla"}, s.Model) {
		return fmt.Errorf("invalid impact settings")
	}
	if !ValidCurrency(s.CurrencyCode()) {
		return fmt.Errorf("unsupported currency")
	}
	if strings.TrimSpace(s.Name) == "" || len(s.Name) > 200 || s.Team == "" || len(s.Rules) == 0 || len(s.Rules) > 100 {
		return fmt.Errorf("service name, team and 1–100 rules required")
	}
	if s.Rate < 0 || s.OffRate < 0 || s.Rate > 100000000 || s.OffRate > 100000000 {
		return fmt.Errorf("rate must be 0–1,000,000 per minute")
	}
	if _, err := time.LoadLocation(s.Zone); err != nil || s.Zone == "" || s.Zone == "Local" {
		return fmt.Errorf("invalid IANA timezone")
	}
	if s.Start < 0 || s.Start >= 1440 || s.End < 0 || s.End >= 1440 ||
		len(s.Days) == 0 || len(s.Days) > 7 || slices.Min(s.Days) < 1 || slices.Max(s.Days) > 7 {
		return fmt.Errorf("invalid business calendar")
	}
	for _, r := range s.Rules {
		if r.Integration == "" || r.Percent < 1 || r.Percent > 100 || len(r.Labels) == 0 {
			return fmt.Errorf("each signal requires an integration, labels and 1–100%% impact")
		}
		for k, v := range r.Labels {
			if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
				return fmt.Errorf("empty signal label")
			}
		}
	}
	return nil
}
func (s Service) Match(integration string, labels map[string]string) int {
	pct := 0
rules:
	for _, r := range s.Rules {
		if r.Integration != integration {
			continue
		}
		for k, v := range r.Labels {
			if labels[k] != v {
				continue rules
			}
		}
		pct = max(pct, r.Percent)
	}
	return pct
}
func (s Service) rate(t time.Time) int64 {
	m := t.Hour()*60 + t.Minute()
	day := (int(t.Weekday())+6)%7 + 1
	if s.Start > s.End && m < s.End {
		day = (day+5)%7 + 1
	}
	working := s.Start == s.End || (s.Start < s.End && m >= s.Start && m < s.End) || (s.Start > s.End && (m >= s.Start || m < s.End))
	if working && slices.Contains(s.Days, day) {
		return s.Rate
	}
	return s.OffRate
}

// nextBoundary advances in elapsed time, stopping at offset transitions before
// recalculating the local clock. A repeated hour can contain a second shift start.
func (s Service) nextBoundary(local time.Time) time.Time {
	minute := local.Hour()*60 + local.Minute()
	next := 1440
	for _, m := range []int{s.Start, s.End} {
		if m > minute && m < next {
			next = m
		}
	}
	step := time.Duration(next-minute)*time.Minute - time.Duration(local.Second())*time.Second - time.Duration(local.Nanosecond())
	boundary := local.Add(step)
	if _, change := local.ZoneBounds(); !change.IsZero() && change.Before(boundary) && change.After(local) {
		return change
	}
	return boundary
}

type Span struct {
	Integration string
	Start, End  time.Time
	Percent     int
	Group       string
}
type Outage struct {
	// Secondary operational groups are references, never additional priced spans.
	LinkedGroups     []string `json:"-"`
	CustomerResponse *time.Time
	Review           *Review
	// Present only when this outage participates in shared revenue accounting.
	priced     []interval
	allocated  []interval
	FirstACK   *time.Time
	ID         string
	Service    Service
	Start, End time.Time
	Signals    []Span
}
type Analysis struct {
	RevenueGroup   string     `json:"revenue_group,omitempty"`
	Excluded       int64      `json:"excluded_cost"`
	FirstACK       *time.Time `json:"first_ack_at,omitempty"`
	Before         int64      `json:"before_ack"`
	After          int64      `json:"after_ack"`
	Unacknowledged int64      `json:"without_ack"`
	Cumulative     int64      `json:"cumulative_cost"`
	Reached        int64      `json:"reached_threshold"`
	Next           int64      `json:"next_threshold"`
}
type Row struct {
	OrderUnit      string                    `json:"order_unit,omitempty"`
	Objectives     map[string]ObjectiveClock `json:"objectives,omitempty"`
	PotentialPaths [][]string                `json:"potential_paths,omitempty"`
	Review         *Review                   `json:"review,omitempty"`
	Priority       string                    `json:"priority,omitempty"`
	Customer       string                    `json:"customer,omitempty"`
	Model          string                    `json:"model,omitempty"`
	Stale          bool                      `json:"stale"`
	Forecast       int64                     `json:"minutes_to_threshold,omitempty"`
	Analysis       *Analysis                 `json:"analysis,omitempty"`
	ID             string                    `json:"id"`
	Service        string                    `json:"service_id"`
	Name           string                    `json:"name"`
	Start          time.Time                 `json:"started_at"`
	End            *time.Time                `json:"ended_at"`
	Seconds        int64                     `json:"seconds"`
	Cost           int64                     `json:"cost"`
	CurrentRate    int64                     `json:"current_rate"`
	Percent        int                       `json:"percent"`
	Groups         []string                  `json:"groups"`
}
type Day struct {
	Date string `json:"date"`
	Cost int64  `json:"cost"`
}

// A rate is kept in hundredths of a kopeck per minute until the final sum.
type interval struct {
	start, end time.Time
	rate       int64
	pct        int
	day        string
}

// Split once at changes in signals, maintenance, shift, local date or zone.
func (o Outage) intervals(from, to time.Time, windows []Span) []interval {
	var parts []interval
	if !o.End.IsZero() && o.End.Before(to) {
		to = o.End
	}
	if o.Start.After(from) {
		from = o.Start
	}
	loc, _ := time.LoadLocation(o.Service.Zone)
	type change struct {
		t           time.Time
		integration string
		pct, delta  int
	}
	var changes []change
	add := func(s Span) {
		if !s.End.IsZero() && !s.End.After(from) || !s.Start.Before(to) {
			return
		}
		if s.Start.Before(from) {
			s.Start = from
		}
		changes = append(changes, change{s.Start, s.Integration, s.Percent, 1})
		if !s.End.IsZero() && s.End.Before(to) {
			changes = append(changes, change{s.End, s.Integration, s.Percent, -1})
		}
	}
	sources := map[string]bool{}

	for _, s := range o.Signals {
		sources[s.Integration] = true
		add(s)
	}
	for _, w := range windows {
		if sources[w.Integration] {
			add(w)
		}
	}
	slices.SortFunc(changes, func(a, b change) int { return a.t.Compare(b.t) })
	active := map[string]*[101]int{} // index 0 counts maintenance windows
	for i, c := range changes {
		if active[c.integration] == nil {
			active[c.integration] = new([101]int)
		}
		active[c.integration][c.pct] += c.delta
		until := to
		if i+1 < len(changes) {
			until = changes[i+1].t
		}
		if !until.After(c.t) {
			continue
		}
		pct := 0
		for _, counts := range active {
			if counts[0] > 0 {
				continue
			}
			for p := 100; p > pct; p-- {
				if counts[p] > 0 {
					pct = p
					break
				}
			}
		}
		if pct == 0 {
			continue
		}

		// Advance by shift, local date or zone change, even for long outages.
		for t := c.t; t.Before(until); {
			local := t.In(loc)
			next := o.Service.nextBoundary(local)
			if next.After(until) {
				next = until
			}
			parts = append(parts, interval{t, next, o.Service.rate(local) * int64(pct), pct, local.Format(time.DateOnly)})
			t = next
		}
	}
	return parts
}

// Calculate preserves the observed duration and degradation even if another
// service has already accounted for the revenue loss.
func (o Outage) Calculate(from, to time.Time, windows []Span) (Row, []Day) {
	row := Row{Review: o.Review, Priority: o.Service.Priority, Customer: o.Service.Customer, Model: o.Service.Model, Stale: o.End.IsZero() && o.Service.StaleMinutes > 0 && to.Sub(o.Start) >= time.Duration(o.Service.StaleMinutes)*time.Minute, ID: o.ID, Service: o.Service.ID, Name: o.Service.Name, Start: o.Start, Groups: []string{}}
	if !o.End.IsZero() {
		row.End = &o.End
	}
	groups := map[string]bool{}
	for _, s := range o.Signals {
		if s.Group != "" && !groups[s.Group] {
			groups[s.Group] = true
			row.Groups = append(row.Groups, s.Group)
		}
	}
	for _, id := range o.LinkedGroups {
		if id != "" && !groups[id] {
			groups[id] = true
			row.Groups = append(row.Groups, id)
		}
	}
	parts := o.priced
	if parts == nil {
		parts = o.intervals(from, to, windows)
	}
	var elapsed time.Duration
	for _, p := range parts {
		if !p.start.Before(to) || !p.end.After(from) {
			continue
		}
		elapsed += minTime(p.end, to).Sub(maxTime(p.start, from))
		if o.End.IsZero() && !p.end.Before(to) {
			row.Percent = p.pct
		}
	}
	row.Seconds = int64(elapsed / time.Second)
	if o.priced != nil {
		parts = o.allocated
	}
	var days []Day
	const divisor = 60 * 100 * 1000
	var remainder int64 = divisor / 2
	for _, p := range parts {
		if !p.start.Before(to) || !p.end.After(from) {
			continue
		}
		if o.End.IsZero() && !p.end.Before(to) {
			row.CurrentRate = (p.rate + 50) / 100
		}
		if len(days) == 0 || days[len(days)-1].Date != p.day {
			days = append(days, Day{Date: p.day})
		}
		remainder += (minTime(p.end, to).UnixMilli() - maxTime(p.start, from).UnixMilli()) * p.rate
		amount := remainder / divisor
		remainder %= divisor
		row.Cost += amount
		days[len(days)-1].Cost += amount
	}
	return row, days
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
