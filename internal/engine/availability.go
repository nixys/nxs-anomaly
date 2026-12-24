package engine

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/nixys/nxs-anomaly/internal/impact"
	"github.com/nixys/nxs-anomaly/internal/store"
)

// Availability evaluates one explicitly observed window against the selected
// service policy. Supplied counter deltas are previews, never ledger entries.
func (e *Engine) Availability(ctx context.Context, p map[string]any) (map[string]any, error) {
	db, c, err := e.impactAccess(ctx)
	if err != nil {
		return nil, err
	}
	var req struct {
		ID       string    `json:"service_id"`
		From     time.Time `json:"from"`
		To       time.Time `json:"to"`
		Complete bool      `json:"complete"`
		Good     *int64    `json:"good"`
		Eligible *int64    `json:"eligible"`
	}
	raw, err := json.Marshal(p)
	if err != nil || json.Unmarshal(raw, &req) != nil || req.From.IsZero() || !req.To.After(req.From) || req.To.After(time.Now()) || req.To.Sub(req.From) > 366*24*time.Hour || (req.Good == nil) != (req.Eligible == nil) {
		return nil, errValidation("invalid SLI interval or counters")
	}
	i := slices.IndexFunc(c.Services, func(s impact.Service) bool { return s.ID == req.ID })
	if i < 0 {
		return nil, errForbiddenTeam("SLI")
	}
	svc := c.Services[i]
	if svc.Policy == nil || svc.Policy.Target == 0 {
		return nil, errValidation("availability target required")
	}
	v := impact.Availability{Status: "unknown", Unit: "seconds"}
	if req.Good != nil {
		v = impact.RequestAvailability(svc.Policy.Target, *req.Good, *req.Eligible, req.Complete)
	} else if req.Complete {
		source, ok := db.(store.AvailabilityStore)
		if !ok {
			return nil, errValidation("SLI history unavailable")
		}
		v, err = source.ServiceSLI(ctx, svc, req.From, req.To)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"availability": v, "version": svc.Policy.Version, "target_ppm": svc.Policy.Target, "from": req.From, "to": req.To}, nil
}
