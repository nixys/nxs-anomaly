package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		expected []string
	}{
		{"night", 0, []string{
			"ops/team/ops", "ops/user/u1", "ops/user/u2", "ops/user/u3", "ops/schedule/night", "ops/override/dst",
			"ops/step/first", "ops/step/backup", "ops/chain/critical", "ops/integration/monitor", "ops/route/p1",
		}},
		{"conflicts", 1, []string{
			"east/team/east", "east/user/u1", "east/integration/monitor:unsupported_template",
			"west/team/west", "west/user/u1:missing_contact", "west/step/first:blocked_reference",
			"west/chain/critical:blocked_reference", "west/route/p1:missing_reference",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := fixture(t, tc.name)
			var first, again bytes.Buffer
			if run(strings.NewReader(input), &first) != tc.status || run(strings.NewReader(input), &again) != tc.status || first.String() != again.String() {
				t.Fatal("unexpected status or unstable report")
			}
			var r report
			if err := json.Unmarshal(first.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if len(r.Objects) != len(tc.expected) || r.Source != "lab" {
				t.Fatal(first.String())
			}
			blocked := 0
			for i, d := range r.Objects {
				got := d.Team + "/" + d.Kind + "/" + d.ID
				if d.Reason != "" {
					blocked++
					got += ":" + d.Reason
				}
				if got != tc.expected[i] {
					t.Errorf("got %s, want %s", got, tc.expected[i])
				}
			}
			if r.Blocked != blocked {
				t.Fatal("incorrect blocker count")
			}
		})
	}
}

func TestRejectedInputs(t *testing.T) {
	night := fixture(t, "night")
	for _, tc := range []struct{ old, new, reason string }{
		{"oncall-oss/v1", "oncall-oss/v2", "invalid_snapshot"},
		{"Europe/Berlin", "Local", "unsupported_zone"},
		{"22:00", "06:00", "invalid_rotation"},
		{"02:30:00+01:00", "02:30:00+02:00", "invalid_interval"},
		{"NOTIFY_USER", "CUSTOM", "unsupported_step"},
		{`"target":"night"`, `"target":"unknown"`, "missing_reference"},
		{`"id":"u2"`, `"id":"u1"`, "invalid_or_duplicate_id"},
		{`"id":"dst"`, `"id":""`, "invalid_or_duplicate_id"},
		{`"name":"Operator"`, `"url":"https://example.invalid/?token=PRIVATE"`, "invalid_snapshot"},
	} {
		var out bytes.Buffer
		input := strings.Replace(night, tc.old, tc.new, 1)
		if run(strings.NewReader(input), &out) == 0 || !strings.Contains(out.String(), tc.reason) || strings.Contains(out.String(), "PRIVATE") {
			t.Errorf("%s: unexpected result", tc.old)
		}
	}
	for _, raw := range []string{night + "{}", night + strings.Repeat(" ", maxSize), night[:50]} {
		var out bytes.Buffer
		if run(strings.NewReader(raw), &out) != 2 {
			t.Error("accepted invalid file")
		}
	}
}
