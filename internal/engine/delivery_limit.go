package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"
)

func telegramBucketKey(token string) string {
	return fmt.Sprintf("delivery:telegram:%x", sha256.Sum256([]byte(token)))
}

func (e *Engine) telegramPermit(ctx context.Context) (string, deliveryOutcome) {
	key := telegramBucketKey(e.deliveryCfg.TelegramToken)
	next, err := e.store.AcquireDeliveryPermit(ctx, key, e.deliveryCfg.TelegramRatePerSecond)
	if err != nil {
		// A failed shared check is not permission to flood the provider. Keep
		// work pending and let the next cycle retry the database, not delivery.
		slog.Warn("telegram_delivery_gate_failed", "error", err)
		next = time.Now().Add(5 * time.Second)
	}
	if !next.IsZero() {
		return key, deliveryOutcome{Status: "deferred", ProviderStatus: "rate_limited", DeferredUntil: next}
	}
	return key, deliveryOutcome{}
}
