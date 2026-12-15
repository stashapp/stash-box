package mihamming

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// The deliberately dense corpus fills the workers' result channels, including
// when the visitor cancels while another worker is waiting to deliver results.
func TestParallelSearch(t *testing.T) {
	old := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(old) })
	var snapshot Snapshot
	for i := range 12 {
		entries := make([]Entry, 80+i*11)
		for j := range entries {
			entries[j] = Entry{ID: i*1000 + j, Hash: int64(j % 32)}
		}
		snapshot = append(snapshot, build(entries, layoutForDistance(4)))
	}
	ctx := t.Context()
	var targets []int64
	for i := range 32 {
		targets = append(targets, int64(i))
	}
	var want, got []match
	if err := snapshot.searchRange(ctx, targets, 4, func(h int64, e Entry) { want = append(want, match{h, e}) }); err != nil {
		t.Fatal(err)
	}
	// Repeated targets emit matches only once.
	if err := snapshot.Search(ctx, append(targets, targets...), 4, func(h int64, e Entry) { got = append(got, match{h, e}) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(want, got) {
		t.Fatalf("serial and parallel output differ (%d vs %d)", len(want), len(got))
	}
	var clients sync.WaitGroup
	for range 6 {
		clients.Go(func() {
			var results []match
			err := snapshot.Search(ctx, targets, 4, func(h int64, e Entry) { results = append(results, match{h, e}) })
			if err != nil || !slices.Equal(want, results) {
				t.Error("concurrent search differs from serial search", err)
			}
		})
	}
	clients.Wait()
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := snapshot.Search(cancelCtx, targets, 4, func(int64, Entry) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	if len(searchSlots) != 0 {
		t.Fatal("worker slots still occupied after search returned")
	}
}
