package mihamming

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/queries"
)

// Run each configuration in a fresh process to measure the build high-water
// mark with /usr/bin/time -v. The fixture needs only migration 78.
func BenchmarkConfiguredLookup(b *testing.B) {
	ctx := b.Context()
	db := benchmarkPool(b)
	distance := benchmarkDistance(b)
	targets := benchmarkTargets(b, db, 64)
	cache := NewCache(db, distance)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	err := cache.Read(ctx, func(_ *queries.Queries, _ Snapshot) error { return nil })
	if err != nil {
		b.Fatal(err)
	}
	elapsed := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	b.Logf("build %s, retained heap delta %.1f MiB, cumulative build allocation %.1f MiB, live process heap %.1f MiB", elapsed, float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), float64(after.TotalAlloc-before.TotalAlloc)/(1<<20), float64(after.HeapAlloc)/(1<<20))
	for _, r := range []int{4, 8} {
		for _, n := range []int{1, 16, 64} {
			b.Run(fmt.Sprintf("distance%d/n%d/r%d", distance, n, r), func(b *testing.B) {
				for b.Loop() {
					err := cache.Read(ctx, func(_ *queries.Queries, s Snapshot) error {
						return s.Search(ctx, targets[:n], r, func(_ int64, _ Entry) {})
					})
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func benchmarkDistance(b *testing.B) int {
	b.Helper()
	distance := 4
	if value := os.Getenv("MIHAMMING_BENCH_DISTANCE"); value != "" {
		var err error
		distance, err = strconv.Atoi(value)
		if err != nil {
			b.Fatal(err)
		}
	}
	return distance
}

// BenchmarkLookupLoad measures end-to-end throughput with GOMAXPROCS clients.
// Each request validates its snapshot in a read-only transaction.
func BenchmarkLookupLoad(b *testing.B) {
	ctx := b.Context()
	pool := benchmarkPool(b)
	distance := benchmarkDistance(b)
	cache := NewCache(pool, distance)
	targets := benchmarkTargets(b, pool, 64)
	lookup := func() (int, error) {
		hits := 0
		err := cache.Read(ctx, func(_ *queries.Queries, s Snapshot) error {
			return s.Search(ctx, targets, distance, func(_ int64, _ Entry) { hits++ })
		})
		return hits, err
	}
	expected, err := lookup()
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			hits, err := lookup()
			if err != nil || hits != expected {
				b.Errorf("got %d matches, want %d: %v", hits, expected, err)
				return
			}
		}
	})
}

// BenchmarkRotatingLookup cycles through 64 distinct batches to exercise
// posting lists outside the repeatedly queried batch's CPU cache footprint.
func BenchmarkRotatingLookup(b *testing.B) {
	ctx := b.Context()
	db := benchmarkPool(b)
	const batchSize = 64
	targets := benchmarkTargets(b, db, 64*batchSize)
	distance := benchmarkDistance(b)
	cache := NewCache(db, distance)
	if err := cache.Read(ctx, func(_ *queries.Queries, _ Snapshot) error { return nil }); err != nil {
		b.Fatal(err)
	}
	var offset, hits int
	for b.Loop() {
		err := cache.Read(ctx, func(_ *queries.Queries, s Snapshot) error {
			return s.Search(ctx, targets[offset:offset+batchSize], distance, func(_ int64, _ Entry) { hits++ })
		})
		if err != nil {
			b.Fatal(err)
		}
		offset = (offset + batchSize) % len(targets)
	}
	b.ReportMetric(float64(hits)/float64(b.N), "pairs/op")
}

func benchmarkPool(b *testing.B) *pgxpool.Pool {
	b.Helper()
	dsn := os.Getenv("MIHAMMING_BENCH_DSN")
	if dsn == "" {
		b.Skip("set MIHAMMING_BENCH_DSN to the benchmark database")
	}
	db, err := pgxpool.New(b.Context(), dsn)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(db.Close)
	return db
}
