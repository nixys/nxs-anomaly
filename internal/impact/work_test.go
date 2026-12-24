package impact

import (
	"testing"
	"time"
)

func TestEpisodeWorkAllocation(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	entry := func(ep, user string, from, to int) WorkEntry {
		return WorkEntry{Episode: ep, User: user, Start: at(from), End: at(to), Hourly: 300000, Currency: "RUB"}
	}
	a, b := entry("a", "u", 0, 25), entry("a", "v", 0, 15)
	calls := WorkEntry{Episode: "a", Start: start, Channel: 6000, Currency: "RUB"}
	rows, err := AllocateWork([]WorkEntry{a, b, calls}, start, at(60))
	if err != nil || rows["a"].Labor != 200000 || rows["a"].Channel != 6000 || rows["a"].Seconds != 2400 {
		t.Fatal(rows, err)
	}
	a, b = entry("a", "u", 0, 20), entry("b", "u", 10, 30)
	rows, err = AllocateWork([]WorkEntry{b, a, a}, start, at(60))
	if err != nil || rows["a"].Labor != 75000 || rows["b"].Labor != 75000 || rows["a"].Seconds != 900 || rows["b"].Seconds != 900 {
		t.Fatal(rows, err)
	}
	rows, err = AllocateWork([]WorkEntry{a, b, calls}, at(10), at(20))
	if err != nil || rows["a"].Labor != 25000 || rows["b"].Labor != 25000 || rows["a"].Channel != 0 {
		t.Fatal(rows, err)
	}
	b.Currency = "USD"
	if _, err = AllocateWork([]WorkEntry{a, b}, start, at(60)); err == nil {
		t.Fatal("mixed currency")
	}
}

func TestWorkRoundingAndInvalidRates(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	a := WorkEntry{User: "u", Episode: "a", Hourly: 101, Start: start, End: end, Currency: "RUB"}
	b := a
	b.Episode = "b"
	rows, err := AllocateWork([]WorkEntry{b, a}, start, end)
	if err != nil || rows["a"].Labor != 51 || rows["b"].Labor != 50 {
		t.Fatal(rows, err)
	}
	b.Hourly++
	if _, err = AllocateWork([]WorkEntry{a, b}, start, end); err == nil {
		t.Fatal("ambiguous rate")
	}
	a.Hourly = 1 << 62
	if _, err = AllocateWork([]WorkEntry{a}, start, end); err == nil {
		t.Fatal("overflow")
	}
}

func TestWorkAdjacentWindows(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	a := WorkEntry{User: "u", Episode: "a", Hourly: 101, Start: start, End: end, Currency: "RUB"}
	b := a
	b.Episode = "b"
	entries := []WorkEntry{a, b}
	all, _ := AllocateWork(entries, start, end)
	for i := 1; i < 3600; i += 13 {
		mid := start.Add(time.Duration(i) * time.Second)
		left, _ := AllocateWork(entries, start, mid)
		right, _ := AllocateWork(entries, mid, end)
		for id, r := range all {
			if left[id].Labor+right[id].Labor != r.Labor || left[id].Seconds+right[id].Seconds != r.Seconds {
				t.Fatal(i, r, left, right)
			}
		}
	}
}
