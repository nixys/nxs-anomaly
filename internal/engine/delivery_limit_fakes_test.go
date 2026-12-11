package engine

import (
	"context"
	"time"
)

// Unrelated engine tests do not model rate limiting; dedicated delivery-limit
// tests override these methods with a shared gate. SQL is tested in store.
func (m *memStore) AcquireDeliveryPermit(context.Context, string, int) (time.Time, error) {
	return time.Time{}, nil
}
func (m *memStore) ExtendDeliveryCooldown(context.Context, string, time.Duration) error { return nil }
