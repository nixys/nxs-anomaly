package engine

import (
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/nixys/nxs-anomaly/internal/model"
	"github.com/nixys/nxs-anomaly/internal/store"
	"github.com/nixys/nxs-anomaly/internal/utils"
)

type routeShadow struct {
	integration, candidate string
	every                  uint64
	seen                   atomic.Uint64
	busy                   atomic.Bool
	next                   atomic.Int64
}

func shadowFromEnv() *routeShadow {
	id := os.Getenv("ROUTE_SHADOW_INTEGRATION_ID")
	chain := os.Getenv("ROUTE_SHADOW_CHAIN_ID")
	n, err := strconv.Atoi(os.Getenv("ROUTE_SHADOW_EVERY"))
	if err != nil || n < 10 || id == "" || chain == "" {
		return nil
	}
	return &routeShadow{integration: id, candidate: chain, every: uint64(n)}
}

// Reuse immutable routing references from ingest. The only event fields
// copied into the goroutine are the selected chain, channel names and time.
func (e *Engine) sampleRoute(id string, p *preparedAlert, ts string, snapshot func() *store.State) {
	s := e.shadow
	if id != s.integration || resolvedStatuses[p.status] || s.seen.Add(1)%s.every != 0 {
		return
	}
	now := time.Now()
	if !s.busy.CompareAndSwap(false, true) {
		e.sink().IncRouteShadow("dropped")
		return
	}
	if now.UnixNano() < s.next.Load() {
		s.busy.Store(false)
		e.sink().IncRouteShadow("dropped")
		return
	}
	s.next.Store(now.Add(time.Second).UnixNano())
	state := snapshot()
	chain := utils.StrVal(p.route, "escalation_chain_id")
	channels := slices.Clone(p.filteredChannels)
	go func() {
		defer s.busy.Store(false)
		defer func() {
			if recover() != nil {
				e.sink().IncRouteShadow("error")
			}
		}()
		e.sink().IncRouteShadow(e.compareShadow(state, chain, channels, ts))
	}()
}

func (e *Engine) compareShadow(state *store.State, chain string, channels []string, ts string) string {
	s := e.shadow
	integration := state.Integrations[s.integration]
	candidate := state.EscalationChains[s.candidate]
	if integration == nil || softDeleted(integration) || candidate == nil || softDeleted(candidate) || utils.StrVal(candidate, "team_id") != utils.StrVal(integration, "team_id") {
		return "error"
	}
	trace := func(id string) ([]RouteEvent, error) {
		g := model.WrapAlertGroup(map[string]any{"integration_id": s.integration, "status": model.StatusOpen, "escalation_chain_id": id})
		g.SetNotificationChannels(channels)
		return e.traceChain(state, g, mustParseTime(ts), false, 256)
	}
	a, err := trace(chain)
	if err != nil {
		return "error"
	}
	b, err := trace(s.candidate)
	if err != nil {
		return "error"
	}
	if slices.Equal(a, b) {
		return "same"
	}
	return "changed"
}
