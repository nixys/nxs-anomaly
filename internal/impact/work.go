package impact

import (
	"errors"
	"slices"
	"time"
)

// All amounts are minor units. User is empty for a billed channel event.
// Database revisions retain the agreed rate independently of later edits.
type WorkEntry struct {
	Integration string    `json:"integration_id,omitempty"`
	Service     string    `json:"service,omitempty"`
	Rule        string    `json:"rule,omitempty"`
	ID          string    `json:"id"`
	Revision    int       `json:"revision"`
	Team        string    `json:"team_id"`
	Group       string    `json:"group_id"`
	Episode     string    `json:"episode_id"`
	User        string    `json:"user_id,omitempty"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Hourly      int64     `json:"hourly"`
	Channel     int64     `json:"channel"`
	Currency    string    `json:"currency"`
	Source      string    `json:"source"`
}
type WorkCost struct {
	Labor   int64 `json:"labor"`
	Channel int64 `json:"channel"`
	Seconds int64 `json:"seconds"`
}

const maxAmount int64 = 1<<53 - 1

func (e WorkEntry) Valid() bool {
	if e.Start.IsZero() || e.Episode == "" || !ValidCurrency(e.Currency) {
		return false
	}
	if e.User == "" {
		return e.Channel >= 0 && e.Channel <= maxAmount && e.Hourly == 0 && e.End.IsZero()
	}
	return e.Channel == 0 && e.Hourly >= 0 && e.Hourly <= maxAmount && e.End.After(e.Start) && e.Start.Equal(e.Start.Truncate(time.Second)) && e.End.Equal(e.End.Truncate(time.Second))
}

// AllocateWork consumes a single team's ledger in a single currency. Count
// each active person once, and share their time over distinct active episodes.
func AllocateWork(entries []WorkEntry, from, to time.Time) (map[string]WorkCost, error) {
	type edge struct {
		at      int64
		episode string
		rate    int64
		delta   int
	}
	people := map[string][]edge{}
	rows := map[string]WorkCost{}
	var total int64
	if !from.Before(to) || to.Sub(from) > 366*24*time.Hour || from.Nanosecond() != 0 || to.Nanosecond() != 0 {
		return nil, errors.New("invalid work report interval")
	}
	for _, e := range entries {
		if !e.Valid() || e.Currency != entries[0].Currency || e.Team != entries[0].Team {
			return nil, errors.New("invalid or mixed work entries")
		}
		if e.User == "" {
			if e.Start.Before(from) || !e.Start.Before(to) {
				continue
			}
			if e.Channel > maxAmount-total {
				return nil, errors.New("channel amount overflow")
			}
			r := rows[e.Episode]
			r.Channel += e.Channel
			rows[e.Episode] = r
			total += e.Channel
			continue
		}
		start, end := max(e.Start.Unix(), from.Unix()), min(e.End.Unix(), to.Unix())
		if end <= start {
			continue
		}
		people[e.User] = append(people[e.User], edge{start, e.Episode, e.Hourly, 1}, edge{end, e.Episode, e.Hourly, -1})
	}
	for _, edges := range people {
		slices.SortFunc(edges, func(a, b edge) int { return int(a.at - b.at) })
		active := map[string]int{}
		rates := map[int64]int{}
		for i, e := range edges {
			active[e.episode] += e.delta
			if active[e.episode] == 0 {
				delete(active, e.episode)
			}
			rates[e.rate] += e.delta
			if rates[e.rate] == 0 {
				delete(rates, e.rate)
			}
			if i+1 == len(edges) || edges[i+1].at == e.at || len(active) == 0 {
				continue
			}
			if len(rates) != 1 {
				return nil, errors.New("conflicting concurrent hourly rates")
			}
			var rate int64
			for v := range rates {
				rate = v
			}
			seconds := edges[i+1].at - e.at
			// Use a fixed phase within the hour so adjacent report windows reconcile.
			phase := (e.at%3600 + 3600) % 3600
			if rate/3600 > (maxAmount-total)/seconds {
				return nil, errors.New("labor amount overflow")
			}
			amount := rate/3600*seconds + ((phase+seconds)*(rate%3600)+1800)/3600 - (phase*(rate%3600)+1800)/3600
			if amount > maxAmount-total {
				return nil, errors.New("labor amount overflow")
			}
			total += amount
			ids := make([]string, 0, len(active))
			for k := range active {
				ids = append(ids, k)
			}
			slices.Sort(ids)
			// Rotate the remainder from a stable epoch, even across report boundaries.
			n := int64(len(ids))
			hours := (e.at - phase) / 3600
			offset := ((hours%n)*(rate%n) + (phase*(rate/3600)+(phase*(rate%3600)+1800)/3600)%n) % n
			for j, id := range ids {
				r := rows[id]
				r.Labor += shareUnits(amount, j, len(ids), offset)
				r.Seconds += shareUnits(seconds, j, len(ids), e.at%n)
				rows[id] = r
			}
		}
	}
	return rows, nil
}

func shareUnits(value int64, index, count int, offset int64) int64 {
	n := value / int64(count)
	if (int64(index)-offset+int64(count))%int64(count) < value%int64(count) {
		n++
	}
	return n
}
