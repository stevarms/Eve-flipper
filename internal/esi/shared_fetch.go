package esi

import (
	"context"
	"time"

	"golang.org/x/sync/singleflight"
)

// sharedFetchTimeout bounds one shared fetch now that no single caller's
// context can cancel it. A full Forge order book is the slowest thing it runs.
const sharedFetchTimeout = 5 * time.Minute

// cacheFlight coalesces cache misses for the package-level caches that have
// no group of their own (contracts, FW systems, LP offers): concurrent misses
// for one key make one ESI request, not one each.
var cacheFlight singleflight.Group

// sharedFetch runs fn once for all concurrent callers of key.
//
// fn gets a context detached from whichever caller arrived first, so that
// caller cancelling (a closed tab, a stopped scan) no longer fails the fetch
// for everyone waiting on it. Each caller still stops waiting when its own
// ctx ends; the fetch carries on and fills the cache for the rest.
func sharedFetch(ctx context.Context, group *singleflight.Group, key string, fn func(context.Context) (interface{}, error)) (interface{}, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ch := joinSharedFetch(ctx, group, key, fn)
	select {
	case res := <-ch:
		return res.Val, res.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// joinSharedFetch joins (or starts) the flight for key and returns its result
// channel without waiting on it.
func joinSharedFetch(ctx context.Context, group *singleflight.Group, key string, fn func(context.Context) (interface{}, error)) <-chan singleflight.Result {
	if group == nil {
		group = &cacheFlight
	}
	return group.DoChan(key, func() (interface{}, error) {
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), sharedFetchTimeout)
		defer cancel()
		return fn(shared)
	})
}
