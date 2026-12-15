package engine

import (
	"context"
	"time"

	"github.com/nixys/nxs-anomaly/internal/impact"
)

func (e *Engine) addImpactAnalytics(context.Context, map[string]any, []impact.Row, []impact.Day) {}

func (e *Engine) compareImpact(map[string]any, []impact.Outage, []impact.Span, time.Time, time.Time) {
}
func (e *Engine) analyzeOutage(*impact.Row, impact.Outage, []impact.Span, time.Time, time.Time) {}

func (e *Engine) allocateImpact([]impact.Outage, time.Time, []impact.Span) {}

func (e *Engine) processOperations(context.Context, time.Time) {}
func (e *Engine) ImpactMetric(context.Context, string, string) (map[string]any, error) {
	return nil, errForbidden("Enterprise required")
}
