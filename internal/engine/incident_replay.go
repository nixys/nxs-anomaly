package engine

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/nixys/nxs-anomaly/internal/utils"
)

// Replay accepts relative intervals and counts only. There is no store or
// notifier in this path. Candidate counts are those seen at the trigger.
func replayIncidentRule(rule map[string]any, raw any) (map[string]int, error) {
	type sample struct {
		Open       *int   `json:"open_seconds"`
		Reached    int    `json:"reached_step"`
		Candidates int    `json:"candidates"`
		Cancelled  bool   `json:"cancelled"`
		Manual     string `json:"manual_category"`
	}
	var cases []sample
	b, err := json.Marshal(raw)
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err != nil || d.Decode(&cases) != nil || len(cases) == 0 || len(cases) > 1000 {
		return nil, errValidation("invalid replay samples")
	}
	counts := map[string]int{"sample": len(cases)}
	for _, v := range cases {
		if v.Open == nil || *v.Open < 0 || v.Reached < 0 || v.Candidates < 0 || !slices.Contains([]string{"", "unknown", "action", "warning", "false_positive", "duplicate"}, v.Manual) {
			return nil, errValidation("invalid replay fields")
		}
		if v.Cancelled || v.Reached < utils.IntVal(rule, "step") || *v.Open < utils.IntVal(rule, "after_seconds") {
			counts["skipped"]++
			continue
		}
		if utils.BoolVal(rule, "attach_if_unique", false) && v.Candidates > 1 {
			counts["manual_choice"]++
			continue
		}
		if utils.BoolVal(rule, "attach_if_unique", false) && v.Candidates == 1 {
			counts["attach"]++
		} else if utils.StrVal(rule, "declare_for_team_id") != "" {
			counts["declare"]++
		} else {
			counts["draft"]++
		}
		if v.Manual != "" && v.Manual != "unknown" {
			counts["reviewed"]++
			if utils.StrVal(rule, "suggest_category") == v.Manual {
				counts["matched"]++
			}
		}
	}
	return counts, nil
}
