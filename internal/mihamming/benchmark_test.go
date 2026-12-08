package mihamming

import (
	"context"
	"fmt"
	"maps"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/queries"
)

// BenchmarkLookup uses a PHASH corpus with migration 78 and a pg_mihamming
// index. Match its optimized_distance to the Go
// setting (MIHAMMING_BENCH_DISTANCE) to compare equivalent workloads.
func BenchmarkLookup(b *testing.B) {
	dsn := os.Getenv("MIHAMMING_BENCH_DSN")
	if dsn == "" {
		b.Skip("set MIHAMMING_BENCH_DSN to a migrated benchmark database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	targets := benchmarkTargets(b, db, 64)
	cache := NewCache(db, benchmarkDistance(b))
	type pair struct {
		target int64
		id     int
	}
	lookupGo := func(targets []int64, r int) ([]pair, error) {
		var pairs []pair
		err := cache.Read(ctx, func(_ *queries.Queries, s Snapshot) error {
			return s.Search(ctx, targets, r, func(target int64, e Entry) { pairs = append(pairs, pair{target, e.ID}) })
		})
		return pairs, err
	}
	type lookup func([]int64, int) ([]pair, error)
	lookupPG := func(targets []int64, r int) ([]pair, error) {
		rows, err := db.Query(ctx, "SELECT t,fp.id FROM unnest($1::bigint[]) t JOIN fingerprints fp ON fp.hash <@ (t,$2::int)::mihamming_area AND fp.algorithm='PHASH'", targets, r)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (pair, error) {
			var p pair
			err := row.Scan(&p.target, &p.id)
			return p, err
		})
	}
	start := time.Now()
	if _, err := lookupGo(targets[:1], 2); err != nil {
		b.Fatal(err)
	}
	elapsed := time.Since(start)
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	b.Logf("first lookup %v, total live Go heap %.1f MiB", elapsed, float64(mem.HeapAlloc)/(1<<20))
	var count, largest, bucket int
	for k, shard := range cache.shards {
		n := shard.index.Len()
		count += n
		if n > largest {
			largest, bucket = n, k
		}
	}
	var dbCount int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM (SELECT algorithm FROM fingerprints OFFSET 0) f WHERE algorithm='PHASH'").Scan(&dbCount); err != nil {
		b.Fatal(err)
	}
	if count != dbCount {
		b.Fatalf("cached %d of %d PHASH rows", count, dbCount)
	}
	delete(cache.shards, bucket)
	start = time.Now()
	if _, err := lookupGo(targets[:1], 2); err != nil {
		b.Fatal(err)
	}
	b.Logf("reload largest shard (%d of %d rows): %v", largest, count, time.Since(start))
	for _, n := range []int{1, 64} {
		for _, r := range []int{2, 4, 8} {
			ref, err := lookupGo(targets[:n], r)
			if err != nil {
				b.Fatal(err)
			}
			counts := func(pairs []pair) map[pair]int {
				result := make(map[pair]int, len(pairs))
				for _, p := range pairs {
					result[p]++
				}
				return result
			}
			for _, impl := range []struct {
				name   string
				lookup lookup
			}{
				{"Go", lookupGo}, {"PGMIH", lookupPG},
			} {
				check, err := impl.lookup(targets[:n], r)
				if err != nil {
					b.Fatal(err)
				}
				if !maps.Equal(counts(check), counts(ref)) {
					b.Fatalf("%s: pair mismatch n=%d r=%d", impl.name, n, r)
				}
				b.Run(fmt.Sprintf("%s/n%d/r%d", impl.name, n, r), func(b *testing.B) {
					for b.Loop() {
						pairs, err := impl.lookup(targets[:n], r)
						if err != nil || len(pairs) != len(ref) {
							b.Fatalf("lookup: %v", err)
						}
					}
				})
			}
		}
	}
}

func benchmarkTargets(b *testing.B, db *pgxpool.Pool, count int) []int64 {
	b.Helper()
	rows, err := db.Query(b.Context(), "SELECT hash FROM fingerprints TABLESAMPLE SYSTEM(2) REPEATABLE(17) WHERE algorithm='PHASH' ORDER BY md5(id::text) LIMIT $1", count)
	if err != nil {
		b.Fatal(err)
	}
	targets, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(targets) != count {
		b.Fatalf("sample: %d targets, err %v", len(targets), err)
	}
	for i := 1; i < len(targets); i += 2 {
		targets[i] ^= 3
	}
	return targets
}
