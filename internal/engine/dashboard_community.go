package engine

import (
	"context"
	"github.com/nixys/nxs-anomaly/internal/store"
)

func catalogRules(map[string]any) bool { return false }
func bindCatalog(integration, _ map[string]any) error {
	delete(integration, "grafana_targets")
	return nil
}
func setCatalog(context.Context, *store.State, map[string]any, any) error {
	return errForbidden("enterprise required")
}
