package engine

import "testing"

func TestCostRevisionCommunity(t *testing.T) {
	for _, action := range []string{"review_costs", "finalize_costs", "cost_revision"} {
		if _, err := newEngine().Contracts(adminCtx(), map[string]any{"action": action, "team_id": "t", "currency": "RUB", "month": "2026-01"}); err == nil {
			t.Fatal(action)
		}
	}
}
