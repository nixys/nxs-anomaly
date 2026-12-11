package tests

import (
	"context"
	"errors"
	"fmt"
	"github.com/nixys/nxs-anomaly/internal/store"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTelegramEventCommitAndReplay(t *testing.T) {
	s, _ := newIntegrationEngine(t, context.Background())
	defer s.Close()
	key := fmt.Sprintf("test/%d", time.Now().UnixNano())
	ctx := store.WithTelegramEvent(context.Background(), &store.TelegramEvent{Key: key})
	_, err := s.UpdateCollectionsFiltered(ctx, nil, nil, func(*store.State) (any, error) { return nil, errors.New("rollback") }, 0)
	if err == nil {
		t.Fatal("expected rollback")
	}
	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			event := &store.TelegramEvent{Key: key}
			got, err := s.UpdateCollectionsFiltered(store.WithTelegramEvent(context.Background(), event), nil, []string{"chatops_messages"}, func(st *store.State) (any, error) {
				calls.Add(1)
				msg := map[string]any{"id": key, "direction": "inbound", "command": "help", "created_at": time.Now().UTC().Format(time.RFC3339)}
				st.ChatopsMessages[key] = msg
				return msg, nil
			}, 0)
			if err != nil || got.(map[string]any)["id"] != key {
				t.Errorf("result %v error %v", got, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("%d applications", calls.Load())
	}
}

func TestTelegramReplayAfterResolution(t *testing.T) {
	ctx := context.Background()
	st, eng := newIntegrationEngine(t, ctx)
	defer st.Close()
	clearStore(t, ctx, st)
	group, _, _ := pagedChatopsGroup(t, ctx, eng, "https://chat.example.com", nil)
	command := map[string]any{"command": "resolve " + group, "actor": "bob"}
	key := "test/telegram/" + group
	run := func() map[string]any {
		t.Helper()
		result, err := eng.PostChatopsDirectCommand(store.WithTelegramEvent(chatopsAdmin(ctx), &store.TelegramEvent{Key: key}), command)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := run()
	before := len(chatopsRows(t, ctx, st, group))
	replay := run()
	if first["id"] != replay["id"] || before != len(chatopsRows(t, ctx, st, group)) {
		t.Fatal("lost response replayed the resolve")
	}
	fresh, err := eng.PostChatopsDirectCommand(store.WithTelegramEvent(chatopsAdmin(ctx), &store.TelegramEvent{Key: key + "/second"}), command)
	if err != nil || fresh["response"].(map[string]any)["text"] == first["response"].(map[string]any)["text"] {
		t.Fatalf("independent press: %v, %v", fresh, err)
	}
}
