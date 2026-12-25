package engine

import (
	"context"
	"github.com/nixys/nxs-anomaly/internal/store"
)

const enterpriseOps = false

func (e *Engine) enterpriseOperation(context.Context, store.ResponseOperationsStore, map[string]any) (any, error) {
	return nil, errForbidden("enterprise required")
}
func (e *Engine) applyRunbooks(context.Context, *store.Incident, store.IncidentEvent, []string) error {
	return nil
}
