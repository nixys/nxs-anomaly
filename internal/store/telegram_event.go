package store

import "context"

// TelegramEvent identifies the command transaction so delivery retries can
// recover its committed response after a lost HTTP reply.
type TelegramEvent struct {
	Key       string
	Replayed  bool
	Retryable bool
}

type telegramEventKey struct{}

func WithTelegramEvent(ctx context.Context, event *TelegramEvent) context.Context {
	return context.WithValue(ctx, telegramEventKey{}, event)
}

func TelegramEventFrom(ctx context.Context) *TelegramEvent {
	event, _ := ctx.Value(telegramEventKey{}).(*TelegramEvent)
	return event
}
