package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type correlationStore interface {
	ServiceMap(context.Context, string) ([]store.ServiceNode, []store.ServiceEdge, []store.IncidentSignal, error)
	CorrelationDecisions(context.Context, string, []string) ([]store.CorrelationDecision, error)
	SaveCorrelation(context.Context, string, store.CorrelationDecision, store.IncidentSignal, store.IncidentSignal, store.AuditEvent) (bool, error)
}

type mappedIncident struct {
	ID       string   `json:"id"`
	Revision int      `json:"revision"`
	Title    string   `json:"title"`
	Status   string   `json:"status"`
	Services []string `json:"services"`
}

type incidentRelation struct {
	store.CorrelationEvidence
	From        string `json:"from"`
	To          string `json:"to"`
	Status      string `json:"status"`
	Token       string `json:"token"`
	revision    int
	left, right *store.IncidentSignal
}

const correlationWindow = 5 * time.Minute
const minCorrelationScore = 40

type dependencies map[string]map[string]bool

// Distance is directional. A cycle can indicate a relationship but cannot
// establish which service is upstream. Label edges only apply to their signal.
func (d dependencies) distance(a, b *store.IncidentSignal) int {
	if a.DependsOn == b.Service || d[a.Service][b.Service] {
		return 1
	}
	if d[a.DependsOn][b.Service] {
		return 2
	}
	for parent := range d[a.Service] {
		if d[parent][b.Service] {
			return 2
		}
	}
	return 0
}

func (d dependencies) shared(a, b *store.IncidentSignal) bool {
	if a.DependsOn != "" && (a.DependsOn == b.DependsOn || d[b.Service][a.DependsOn]) {
		return true
	}
	if d[a.Service][b.DependsOn] {
		return true
	}
	for parent := range d[a.Service] {
		if d[b.Service][parent] {
			return true
		}
	}
	return false
}

func differs(a, b string) bool { return a != "" && b != "" && a != b }

func (d dependencies) score(a, b *store.IncidentSignal) store.CorrelationEvidence {
	var r store.CorrelationEvidence
	delta := a.Started.Sub(b.Started).Abs()
	if a.Service == b.Service || a.Started.IsZero() || b.Started.IsZero() || delta > correlationWindow ||
		differs(a.Environment, b.Environment) || differs(a.Project, b.Project) || differs(a.CorrelationID, b.CorrelationID) {
		return r
	}
	key := a.CorrelationID != "" && a.CorrelationID == b.CorrelationID
	ab, ba := d.distance(a, b), d.distance(b, a)
	shared := ab == 0 && ba == 0 && d.shared(a, b)
	if !key && ab == 0 && ba == 0 && !shared {
		return r
	}
	add := func(code string, points int) { r.Score += points; r.Basis = append(r.Basis, code) }
	if key {
		add("correlation_id", 50)
	}
	switch {
	case ab == 1 || ba == 1:
		add("direct", 40)
	case ab == 2 || ba == 2:
		add("indirect", 25)
	case shared:
		add("shared", 20)
	}
	if ab != 0 && ba == 0 {
		r.Upstream = b.Incident
	}
	if ba != 0 && ab == 0 {
		r.Upstream = a.Incident
	}
	r.Seconds = int(delta / time.Second)
	if delta <= time.Minute {
		add("time", 20)
	} else {
		add("time", 10)
	}
	if a.Environment != "" && a.Environment == b.Environment {
		add("environment", 5)
	}
	if a.Project != "" && a.Project == b.Project {
		add("project", 5)
	}
	if a.Cluster != "" && a.Cluster == b.Cluster {
		add("cluster", 10)
	}
	if a.Namespace != "" && a.Namespace == b.Namespace {
		add("namespace", 5)
	}
	r.Score = min(100, r.Score)
	return r
}

type incidentKey [2]string

func correlate(signals []store.IncidentSignal, edges []store.ServiceEdge, decisions []store.CorrelationDecision) []incidentRelation {
	graph := dependencies{}
	for _, edge := range edges {
		if edge.Source == "label" {
			continue
		}
		if graph[edge.From] == nil {
			graph[edge.From] = map[string]bool{}
		}
		graph[edge.From][edge.To] = true
	}
	// Keep one proposal per pair even when both cases have many episodes.
	best := map[incidentKey]incidentRelation{}
	byID := map[string]*store.IncidentSignal{}
	for i := range signals {
		a := &signals[i]
		byID[a.Incident] = a
		for j := range signals[:i] {
			left, right := a, &signals[j]
			if left.Incident == right.Incident {
				continue
			}
			if left.Incident > right.Incident {
				left, right = right, left
			}
			evidence := graph.score(left, right)
			if evidence.Score < minCorrelationScore {
				continue
			}
			key := incidentKey{left.Incident, right.Incident}
			old := best[key]
			if old.Score > evidence.Score || old.Score == evidence.Score && old.Seconds <= evidence.Seconds {
				continue
			}
			best[key] = incidentRelation{CorrelationEvidence: evidence, From: key[0], To: key[1], Status: "suggested", left: left, right: right}
		}
	}
	for _, decision := range decisions {
		key := incidentKey{decision.From, decision.To}
		r, ok := best[key]
		if !ok {
			// Keep both decisions reversible and prevent indirect grouping after topology changes.
			if decision.Status == "unlinked" || byID[key[0]] == nil || byID[key[1]] == nil {
				continue
			}
			r = incidentRelation{From: key[0], To: key[1], left: byID[key[0]], right: byID[key[1]]}
		}
		r.revision = decision.Revision
		if decision.Status != "unlinked" {
			r.Status = decision.Status
			r.CorrelationEvidence = decision.Evidence
		}
		best[key] = r
	}
	out := make([]incidentRelation, 0, len(best))
	for _, r := range best {
		// Only an opaque version crosses the API, never project or correlation keys.
		data, _ := json.Marshal([]any{"service-v1", r, r.left, r.right, r.revision})
		r.Token = fmt.Sprintf("%x", sha256.Sum256(data))
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b incidentRelation) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Seconds, b.Seconds), strings.Compare(a.From, b.From), strings.Compare(a.To, b.To))
	})
	return out
}

// With MinPts=2 (including self), DBSCAN on the accepted neighbourhood is
// connected components excluding isolated points. Expand in descending score
// order and enforce cannot-link constraints across the entire component.
// A service missing a scope label must not bridge prod and staging.
func correlationClusters(relations []incidentRelation, signals []store.IncidentSignal) [][]string {
	type scope struct{ env, project, key string }
	scopes := map[string][]scope{}
	for _, s := range signals {
		scopes[s.Incident] = append(scopes[s.Incident], scope{s.Environment, s.Project, s.CorrelationID})
	}
	blocked := map[incidentKey]bool{}
	for _, r := range relations {
		if r.Status == "rejected" {
			blocked[incidentKey{r.From, r.To}] = true
		}
	}
	compatible := func(a, b []string) bool {
		for _, x := range a {
			for _, y := range b {
				if blocked[incidentKey{min(x, y), max(x, y)}] {
					return false
				}
				for _, u := range scopes[x] {
					for _, v := range scopes[y] {
						if differs(u.env, v.env) || differs(u.project, v.project) || differs(u.key, v.key) {
							return false
						}
					}
				}
			}
		}
		return true
	}
	groups := map[string][]string{}
	for _, status := range []string{"accepted", "suggested"} {
		for _, r := range relations {
			if r.Status != status {
				continue
			}
			a, b := groups[r.From], groups[r.To]
			if len(a) > 0 && len(b) > 0 && a[0] == b[0] {
				continue
			}
			if len(a) == 0 {
				a = []string{r.From}
			}
			if len(b) == 0 {
				b = []string{r.To}
			}
			if !compatible(a, b) {
				continue
			}
			merged := append(a, b...)
			for _, id := range merged {
				groups[id] = merged
			}
		}
	}
	out := [][]string{}
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		group := groups[id]
		if group[0] == id {
			out = append(out, slices.Sorted(slices.Values(group)))
		}
	}
	return out
}

func (e *Engine) serviceMap(ctx context.Context, team string, p map[string]any, write bool) (map[string]any, error) {
	db, ok := e.incidents.(correlationStore)
	if !ok {
		return nil, errValidation("service map storage unavailable")
	}
	nodes, edges, signals, err := db.ServiceMap(ctx, team)
	if errors.Is(err, store.ErrServiceMapLimit) {
		return nil, errValidation(err.Error())
	}
	if err != nil {
		return nil, err
	}
	cases := map[string]mappedIncident{}
	for _, s := range signals {
		c, ok := cases[s.Incident]
		if !ok {
			c = mappedIncident{ID: s.Incident, Revision: s.Revision, Title: s.Title, Status: s.Status}
		}
		if !slices.Contains(c.Services, s.Service) {
			c.Services = append(c.Services, s.Service)
		}
		cases[s.Incident] = c
	}
	ids := slices.Sorted(maps.Keys(cases))
	decisions, err := db.CorrelationDecisions(ctx, team, ids)
	if err != nil {
		return nil, err
	}
	relations := correlate(signals, edges, decisions)
	if write {
		return e.decideCorrelation(ctx, db, team, p, relations)
	}
	items := make([]mappedIncident, 0, len(ids))
	for _, id := range ids {
		items = append(items, cases[id])
	}
	return map[string]any{"incidents": items, "nodes": nodes, "edges": edges, "relations": relations, "clusters": correlationClusters(relations, signals)}, nil
}

func (e *Engine) decideCorrelation(ctx context.Context, db correlationStore, team string, p map[string]any, rows []incidentRelation) (map[string]any, error) {
	action := utils.StrVal(p, "action")
	status := map[string]string{"correlation_accept": "accepted", "correlation_reject": "rejected", "correlation_unlink": "unlinked"}[action]
	reason := strings.TrimSpace(utils.StrVal(p, "comment"))
	if status == "" || status != "accepted" && reason == "" || len(reason) > 4000 {
		return nil, errValidation("invalid correlation action or missing reason")
	}
	for _, r := range rows {
		if r.From != utils.StrVal(p, "id") || r.To != utils.StrVal(p, "related_id") || r.Token != utils.StrVal(p, "token") {
			continue
		}
		if (status == "unlinked") == (r.Status == "suggested") {
			return nil, errValidation("invalid correlation transition")
		}
		decision := store.CorrelationDecision{From: r.From, To: r.To, Revision: r.revision, Status: status, Evidence: r.CorrelationEvidence}
		audit := e.buildAuditEvent(ctx, action, "incident", r.From, map[string]any{"team_id": team, "related_id": r.To, "reason": reason, "score": r.Score, "basis": r.Basis, "version": "service-v1"})
		saved, err := db.SaveCorrelation(ctx, team, decision, *r.left, *r.right, audit)
		if err != nil {
			return nil, err
		}
		if saved {
			return map[string]any{"ok": true}, nil
		}
		break
	}
	return nil, &conflictError{"refresh incident correlations"}
}
