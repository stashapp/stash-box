package mihamming

import "testing"

func TestPublishedSnapshotsSurviveChangesAndCompaction(t *testing.T) {
	cache := NewCache(nil, 4)
	cache.shards = make(map[int]publishedShard)
	live := make(map[int]int64)
	var ids []int
	for id := 1; id <= compactAfter; id++ {
		ids = append(ids, id)
		live[id] = int64(id)
	}
	cache.apply(ids, live)
	base := cache.snapshot
	cache.apply([]int{1, 2}, map[int]int64{2: 900})
	updated := cache.snapshot
	cache.apply(ids, nil)
	check := func(s Snapshot, hash int64, want int) {
		t.Helper()
		var count int
		err := s.Search(t.Context(), []int64{hash}, 0, func(_ int64, _ Entry) { count++ })
		if err != nil || count != want {
			t.Fatalf("hash %d: got %d, want %d: %v", hash, count, want, err)
		}
	}
	check(base, 1, 1)
	check(base, 2, 1)
	check(base, 900, 0)
	check(updated, 1, 0)
	check(updated, 2, 0)
	check(updated, 900, 1)
	check(cache.snapshot, 900, 0)
}
