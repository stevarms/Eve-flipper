package esi

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sync/singleflight"
)

// The first caller giving up must not fail the fetch for a caller still
// waiting on it, and both must share one fetch.
func TestSharedFetchSurvivesFirstCallerCancelling(t *testing.T) {
	var group singleflight.Group
	var calls atomic.Int32
	release := make(chan struct{})
	fn := func(ctx context.Context) (interface{}, error) {
		calls.Add(1)
		select {
		case <-release:
			return "orders", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		_, err := sharedFetch(firstCtx, &group, "k", fn)
		firstErr <- err
	}()
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	// Joined here, not in a goroutine: one that had not reached the group by
	// the time release closes would start a second fetch and fail the count.
	second := joinSharedFetch(context.Background(), &group, "k", fn)

	cancelFirst()
	if err := <-firstErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller: %v, want context.Canceled", err)
	}
	close(release)
	select {
	case res := <-second:
		if res.Err != nil || res.Val != "orders" {
			t.Fatalf("second caller got %v, %v", res.Val, res.Err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second caller never got the shared result")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("fetch ran %d times, want 1", n)
	}
}
