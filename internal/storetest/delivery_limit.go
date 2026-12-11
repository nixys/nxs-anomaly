package storetest

import (
	"context"
	"time"
)

// Server tests use this fake without external delivery. Concurrency and
// cooldown semantics are verified against PostgreSQL in internal/store.
func (m *Store) AcquireDeliveryPermit(context.Context, string, int) (time.Time, error) {
	return time.Time{}, nil
}
func (m *Store) ExtendDeliveryCooldown(context.Context, string, time.Duration) error { return nil }
