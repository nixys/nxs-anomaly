package engine

import (
	"testing"
	"time"
)

func TestShiftEpisodes(t *testing.T) {
	from := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	to := from.Add(12 * time.Hour)
	at := func(h int) string { return from.Add(time.Duration(h) * time.Hour).Format(time.RFC3339) }
	event := func(typ string, h int) any { return map[string]any{"type": typ, "created_at": at(h)} }
	rows := shiftEpisodes(map[string]any{"id": "g", "created_at": at(-4), "logs": []any{
		event("acknowledged", -3), event("resolved", 2), event("unresolved", 5), event("acknowledged", 12), event("resolved", 13),
	}}, from, to)
	if len(rows) != 2 || rows[0]["carried"] != true || rows[0]["closed"] == nil || rows[0]["ack"] == nil || rows[1]["carried"] != false || rows[1]["closed"] != nil || rows[1]["ack"] != nil {
		t.Fatalf("invalid shift history: %v", rows)
	}
	for _, g := range []map[string]any{{"created_at": at(12)}, {"created_at": at(-4), "resolved_at": at(-1)}} {
		if len(shiftEpisodes(g, from, to)) != 0 {
			t.Fatal("outside shift", g)
		}
	}
	if rows := shiftEpisodes(map[string]any{"created_at": at(-40)}, from, to); len(rows) != 1 || rows[0]["carried"] != true || rows[0]["closed"] != nil {
		t.Fatal("quiet incident dropped")
	}
}
