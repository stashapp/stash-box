package mihamming

import (
	"context"
	"runtime"
	"sync"
)

type Snapshot []shardIndex

// Search processes all query hashes against one shard before visiting the next.
func (s Snapshot) Search(ctx context.Context, targets []int64, radius int, visit func(int64, Entry)) error {
	if len(targets) <= 1 {
		return s.searchRange(ctx, targets, radius, visit)
	}
	unique := make([]int64, 0, len(targets))
	seen := make(map[int64]struct{}, len(targets))
	for _, target := range targets {
		if _, ok := seen[target]; ok {
			continue
		}
		seen[target] = struct{}{}
		unique = append(unique, target)
	}
	// Small searches avoid goroutine and coordination costs. Concurrent requests
	// share the same pool of extra workers and always make progress on their caller.
	if len(unique) < 16 || len(s) < 8 || radius > 8 {
		return s.searchRange(ctx, unique, radius, visit)
	}
	workers := 1
	limit := min(cap(searchSlots)+1, runtime.GOMAXPROCS(0))
reserve:
	for workers < limit {
		select {
		case searchSlots <- struct{}{}:
			workers++
		default:
			break reserve
		}
	}
	if workers == 1 {
		return s.searchRange(ctx, unique, radius, visit)
	}
	return s.searchParallel(ctx, unique, radius, workers, visit)
}

var searchSlots = make(chan struct{}, 3)

type match struct {
	target int64
	entry  Entry
}

// ID ranges can have very different fingerprint populations. Keep each
// worker's shards contiguous for ordered delivery and balance by row count.
func (s Snapshot) partitions(workers int) []Snapshot {
	var remaining int64
	for _, idx := range s {
		remaining += int64(idx.Len())
	}
	parts := make([]Snapshot, 0, workers)
	for workers > 1 {
		target := remaining / int64(workers)
		end := 1
		size := int64(s[0].Len())
		for end < len(s)-workers+1 && size < target {
			size += int64(s[end].Len())
			end++
		}
		parts = append(parts, s[:end])
		s = s[end:]
		remaining -= size
		workers--
	}
	return append(parts, s)
}

// Search disjoint shard ranges. Each worker has a bounded result channel so even a
// dense result set has bounded buffering. Only the caller invokes visit, in
// the same shard and target order as the serial search.
func (s Snapshot) searchParallel(ctx context.Context, targets []int64, radius, workers int, visit func(int64, Entry)) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	parts := s.partitions(workers)
	streams := make([]chan match, workers-1)
	for i, shards := range parts[1:] {
		out := make(chan match, 64)
		streams[i] = out
		wg.Go(func() {
			defer close(out)
			defer func() { <-searchSlots }()
			// Cancellation is shared with the caller, which returns ctx.Err().
			_ = shards.searchRange(ctx, targets, radius, func(target int64, e Entry) {
				select {
				case out <- match{target, e}:
				case <-ctx.Done():
				}
			})
		})
	}
	if err := parts[0].searchRange(ctx, targets, radius, visit); err != nil {
		return err
	}
	for _, stream := range streams {
		for m := range stream {
			if err := ctx.Err(); err != nil {
				return err
			}
			visit(m.target, m.entry)
		}
	}
	return ctx.Err()
}

func (s Snapshot) searchRange(ctx context.Context, targets []int64, radius int, visit func(int64, Entry)) error {
	var matches []Entry
	for _, idx := range s {
		for _, target := range targets {
			if err := ctx.Err(); err != nil {
				return err
			}
			matches = idx.Matches(matches[:0], target, radius)
			for _, entry := range matches {
				visit(target, entry)
			}
		}
	}
	return nil
}
