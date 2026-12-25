// Command oncall-check validates a local, normalized OnCall snapshot before import.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"
	_ "time/tzdata"
)

const maxSize = 4 << 20

type snapshot struct {
	Format, Source string
	Teams          []team
}

type team struct {
	ID    string
	Users []struct {
		ID, Name string
		Contact  bool
	}
	Schedules []struct {
		ID, Zone, Start, End, Anchor, Unit string
		Interval                           int
		Users                              []string
	}
	Overrides []struct{ ID, Schedule, User, Start, End string }
	Chains    []struct {
		ID    string
		Steps []struct{ ID, Kind, Target string }
	}
	Integrations []struct{ ID, Template string }
	Routes       []struct{ ID, Integration, Chain string }
}

type key struct{ Team, Kind, ID string }
type decision struct {
	key
	Reason string
}
type report struct {
	Source  string
	Objects []decision
	Blocked int
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func run(input io.Reader, output io.Writer) int {
	data, err := io.ReadAll(io.LimitReader(input, maxSize+1))
	var src snapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err != nil || len(data) > maxSize || dec.Decode(&src) != nil || dec.Decode(new(any)) != io.EOF ||
		src.Format != "oncall-oss/v1" || !identifier.MatchString(src.Source) || len(src.Teams) == 0 {
		_, _ = fmt.Fprintln(output, "invalid_snapshot")
		return 2
	}
	r := report{Source: src.Source}
	seen := make(map[key]bool)
	for _, t := range src.Teams {
		for _, d := range inspect(t) {
			if !identifier.MatchString(d.ID) || seen[d.key] {
				_, _ = fmt.Fprintln(output, "invalid_or_duplicate_id")
				return 2
			}
			seen[d.key] = true
			if d.Reason != "" {
				r.Blocked++
			}
			r.Objects = append(r.Objects, d)
		}
	}
	if json.NewEncoder(output).Encode(r) != nil {
		return 2
	}
	if r.Blocked > 0 {
		return 1
	}
	return 0
}

// Resolve dependencies in topological order, with fresh indexes for every team.
func inspect(t team) []decision {
	var rows []decision
	allowed := make(map[key]bool)
	add := func(kind, id, reason string) {
		k := key{t.ID, kind, id}
		rows = append(rows, decision{k, reason})
		allowed[k] = reason == ""
	}
	ref := func(kind, id string) string {
		ok, exists := allowed[key{t.ID, kind, id}]
		if !exists {
			return "missing_reference"
		}
		if !ok {
			return "blocked_reference"
		}
		return ""
	}
	add("team", t.ID, "")
	for _, u := range t.Users {
		reason := ""
		if !u.Contact {
			reason = "missing_contact"
		}
		add("user", u.ID, reason)
	}
	for _, s := range t.Schedules {
		_, zoneErr := time.LoadLocation(s.Zone)
		start, a := time.Parse("15:04", s.Start)
		end, b := time.Parse("15:04", s.End)
		reason := ""
		switch {
		case zoneErr != nil || s.Zone == "" || s.Zone == "Local":
			reason = "unsupported_zone"
		case a != nil || b != nil || start.Equal(end) && s.Anchor == "" || len(s.Users) == 0:
			reason = "invalid_rotation"
		default:
			for _, id := range s.Users {
				if reason = ref("user", id); reason != "" {
					break
				}
			}
		}
		add("schedule", s.ID, reason)
	}
	for _, o := range t.Overrides {
		start, a := time.Parse(time.RFC3339, o.Start)
		end, b := time.Parse(time.RFC3339, o.End)
		reason := ref("schedule", o.Schedule)
		if reason == "" {
			reason = ref("user", o.User)
		}
		if a != nil || b != nil || !start.Before(end) {
			reason = "invalid_interval"
		}
		add("override", o.ID, reason)
	}
	for _, c := range t.Chains {
		reason := ""
		if len(c.Steps) == 0 {
			reason = "empty_chain"
		}
		for _, s := range c.Steps {
			issue := "unsupported_step"
			switch s.Kind {
			case "NOTIFY_SCHEDULE":
				issue = ref("schedule", s.Target)
			case "NOTIFY_USER":
				issue = ref("user", s.Target)
			}
			add("step", s.ID, issue)
			if issue != "" {
				reason = "blocked_reference"
			}
		}
		add("chain", c.ID, reason)
	}
	for _, i := range t.Integrations {
		reason := ""
		if i.Template != "webhook" {
			reason = "unsupported_template"
		}
		add("integration", i.ID, reason)
	}
	for _, r := range t.Routes {
		reason := ref("integration", r.Integration)
		if reason == "" {
			reason = ref("chain", r.Chain)
		}
		add("route", r.ID, reason)
	}
	return rows
}

func main() {
	if len(os.Args) == 1 {
		os.Exit(run(os.Stdin, os.Stdout))
	}
	if err := migrate(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
