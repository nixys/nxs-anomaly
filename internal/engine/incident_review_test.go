package engine

import "testing"

func TestReviewTransitions(t *testing.T) {
	for _, row := range []struct {
		state string
		want  []string
	}{
		{"", []string{"draft", "", "", "", "skipped", ""}},
		{"draft", []string{"draft", "submitted", "", "", "skipped", "draft"}},
		{"submitted", []string{"draft", "", "reviewed", "", "", ""}},
		{"reviewed", []string{"draft", "", "", "approved", "", ""}},
		{"approved", []string{"draft", "", "", "", "", "approved"}},
		{"skipped", []string{"draft", "", "", "", "", ""}},
	} {
		for i, op := range []string{"draft", "submit", "sign", "approve", "skip", "task"} {
			if got := reviewTransition(row.state, "review_"+op); got != row.want[i] {
				t.Errorf("%s + %s = %s", row.state, op, got)
			}
		}
	}
}
