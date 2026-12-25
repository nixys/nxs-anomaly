package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

type blockedWake struct {
	*memStore
	calls   int
	release chan struct{}
}

func (s *blockedWake) NotifyWake(ctx context.Context) error {
	s.calls++
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestIngestWakeCoalescesWithoutLosingLastCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &blockedWake{release: make(chan struct{})}
		e := &Engine{store: s}
		e.wakeAfterIngest()
		synctest.Wait()
		if s.calls != 1 {
			t.Fatalf("first wake calls = %d", s.calls)
		}
		for range 500 {
			e.wakeAfterIngest()
		}
		synctest.Wait()
		if s.calls != 1 {
			t.Fatal("overlapping wake calls")
		}
		close(s.release)
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		if s.calls != 2 {
			t.Fatalf("expected one trailing wake, total = %d", s.calls)
		}
		e.wakeAfterIngest()
		synctest.Wait()
		if s.calls != 3 {
			t.Fatal("idle wake delayed")
		}
		time.Sleep(time.Second) // Allow the idle coalescing interval to expire.
	})
}
