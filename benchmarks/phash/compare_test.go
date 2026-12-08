package phash_test

import (
	"context"
	"math/bits"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/mihamming"
	"github.com/stashapp/stash-box/internal/queries"
)

type pair struct {
	target int64
	id     int
}

// Posting lists can overlap. Count each visit, including repeated visits to
// the same row through different chunks, as the extension's scan does.
type histogram struct {
	width, shift uint
	buckets      []int
}

func histograms(widths ...uint) []histogram {
	var chunks []histogram
	var shift uint
	for _, w := range widths {
		chunks = append(chunks, histogram{w, shift, make([]int, 1<<w)})
		shift += w
	}
	return chunks
}
func (h histogram) key(v int64) uint64 { return uint64(v) >> h.shift & uint64(len(h.buckets)-1) }
func visits(chunks []histogram, targets []int64, r int) int {
	n := 0
	for _, t := range targets {
		for _, h := range chunks {
			k := h.key(t)
			n += h.buckets[k]
			// Both tested radii give local radius zero or one.
			if r >= len(chunks) {
				for bit := range h.width {
					n += h.buckets[k^(1<<bit)]
				}
			}
		}
	}
	return n
}

func TestControlledLayouts(t *testing.T) {
	dsn := os.Getenv("MIHAMMING_COMPARE_DSN")
	if dsn == "" {
		t.Skip("set MIHAMMING_COMPARE_DSN to the two-layout fixture")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pgTables := []string{"fingerprints", "fingerprints8"}
	hists := [][]histogram{histograms(13, 13, 13, 13, 12), histograms(8, 7, 7, 7, 7, 7, 7, 7, 7)}
	for _, seed := range []int{17, 53, 91} {
		rows, err := db.Query(ctx, "SELECT hash FROM fingerprints TABLESAMPLE SYSTEM(2) REPEATABLE($1) WHERE algorithm='PHASH' ORDER BY md5(id::text) LIMIT 64", seed)
		if err != nil {
			t.Fatal(err)
		}
		targets, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(targets) != 64 {
			t.Fatalf("sample %d: %v", len(targets), err)
		}
		for i := 1; i < len(targets); i += 2 {
			targets[i] ^= 3
		}
		var truth4, truth8 []pair
		rows, err = db.Query(ctx, "SELECT id,hash FROM fingerprints WHERE algorithm='PHASH'")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int
			var h int64
			if err := rows.Scan(&id, &h); err != nil {
				t.Fatal(err)
			}
			if seed == 17 {
				for _, hs := range hists {
					for _, chunk := range hs {
						chunk.buckets[chunk.key(h)]++
					}
				}
			}
			for _, v := range targets {
				d := bits.OnesCount64(uint64(h ^ v))
				if d <= 8 {
					truth8 = append(truth8, pair{v, id})
					if d <= 4 {
						truth4 = append(truth4, pair{v, id})
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		for _, r := range []int{4, 8} {
			cache := mihamming.NewCache(db, r)
			want := truth4
			if r == 8 {
				want = truth8
			}
			order := func(a, b pair) int {
				if a.target < b.target {
					return -1
				}
				if a.target > b.target {
					return 1
				}
				return a.id - b.id
			}
			slices.SortFunc(want, order)
			var samples [3][]time.Duration
			sql := func(table string) string {
				return "SELECT t,fp.id FROM unnest($1::bigint[]) t JOIN " + table + " fp ON fp.hash <@ (t,$2::int)::mihamming_area AND fp.algorithm='PHASH'"
			}
			isolated := os.Getenv("MIHAMMING_COMPARE_ORDER") == "isolated"
			for iteration := 0; iteration < 45; iteration++ {
				round, step := iteration/3, iteration%3
				which := (round + step) % 3
				if isolated {
					which = iteration / 15
					round = iteration % 15
				}
				start := time.Now()
				var got []pair
				if which == 2 {
					err = cache.Read(ctx, func(_ *queries.Queries, s mihamming.Snapshot) error {
						return s.Search(ctx, targets, r, func(v int64, e mihamming.Entry) { got = append(got, pair{v, e.ID}) })
					})
				} else {
					var res pgx.Rows
					res, err = db.Query(ctx, sql(pgTables[which]), targets, r)
					if err == nil {
						got, err = pgx.CollectRows(res, func(row pgx.CollectableRow) (pair, error) {
							var p pair
							err := row.Scan(&p.target, &p.id)
							return p, err
						})
					}
				}
				elapsed := time.Since(start)
				if err != nil {
					t.Fatal(err)
				}
				slices.SortFunc(got, order)
				if !slices.Equal(got, want) {
					t.Fatalf("seed %d radius %d path %d mismatch", seed, r, which)
				}
				if round >= 3 {
					samples[which] = append(samples[which], elapsed)
				}
			}
			for i := range samples {
				slices.Sort(samples[i])
			}
			t.Logf("seed=%d r=%d pairs=%d visits4=%d visits8=%d pg4=%v pg8=%v go=%v", seed, r, len(want), visits(hists[0], targets, r), visits(hists[1], targets, r), median(samples[0]), median(samples[1]), median(samples[2]))
			if seed == 17 {
				for _, table := range pgTables {
					logPlan(t, ctx, db, sql(table), targets, r)
				}
			}
		}
	}
}
func median(d []time.Duration) time.Duration { return (d[len(d)/2-1] + d[len(d)/2]) / 2 }
func logPlan(t *testing.T, ctx context.Context, db *pgxpool.Pool, sql string, targets []int64, r int) {
	t.Helper()
	rows, err := db.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) "+sql, targets, r)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		t.Log(line)
	}
}
