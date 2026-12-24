package impact

import (
	"slices"
	"time"
)

type ServiceVersion struct {
	ID, Team, Name, Customer string
	At                       time.Time
	Enabled                  bool
	Parents                  []string
}

// PotentialPaths uses the last known topology at the source start time.
// One shortest path per reachable service. It does not allocate money or time.
func PotentialPaths(versions []ServiceVersion, source, team, customer string, at time.Time) [][]string {
	active := map[string]ServiceVersion{}
	for _, v := range versions {
		if v.Team == team && !v.At.After(at) {
			active[v.ID] = v
		}
	}
	edges := map[string][]string{}
	for id, v := range active {
		if v.Enabled && (customer == "" || v.Customer == customer) {
			for _, parent := range v.Parents {
				edges[parent] = append(edges[parent], id)
			}
		}
	}
	root, ok := active[source]
	if !ok || !root.Enabled || customer != "" && root.Customer != customer {
		return nil
	}
	paths := map[string][]string{source: {root.Name}}
	queue := []string{source}
	var result [][]string
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		slices.Sort(edges[id])
		for _, next := range edges[id] {
			if _, seen := paths[next]; seen {
				continue
			}
			paths[next] = append(slices.Clone(paths[id]), active[next].Name)
			result = append(result, paths[next])
			queue = append(queue, next)
		}
	}
	return result
}
