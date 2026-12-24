package impact

import (
	"slices"
	"testing"
	"time"
)

func TestPotentialPathsAsOf(t *testing.T) {
	start := time.Now()
	node := func(id string, parents ...string) ServiceVersion {
		return ServiceVersion{ID: id, Name: id, Parents: parents, Team: "ops", At: start, Enabled: true}
	}
	other := node("private", "db")
	other.Team = "other"
	edit := node("api")
	edit.At = start.Add(time.Hour)
	versions := []ServiceVersion{node("db", "web"), node("api", "db"), node("web", "api"), other, edit}
	if got := PotentialPaths(versions, "db", "ops", "", start); len(got) != 2 || !slices.Equal(got[1], []string{"db", "api", "web"}) {
		t.Fatal(got)
	}
	for _, at := range []time.Time{start.Add(-time.Hour), edit.At} {
		if got := PotentialPaths(versions, "db", "ops", "", at); len(got) != 0 {
			t.Fatal(got)
		}
	}
}
