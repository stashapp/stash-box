# pHash distance lookup

On December 8, 2026, the staging database contained 4,156,060 PHASH fingerprints. We copied their signed 64-bit hashes and integer IDs into an isolated PostgreSQL 18.4 instance on the same Ryzen 9 7950X3D host as the Go 1.27.1 benchmark. The fixture occupied 80 ID ranges. Both multi-index implementations used the five-chunk layout optimized for radius four.

The benchmark requests matching (target hash, fingerprint ID) pairs over a local TCP connection. Go timings include opening a read-only transaction, checking the range versions, searching the in-process index, and committing. SQL timings include receiving and decoding all pairs. Scene hydration, GraphQL, concurrent traffic and write throughput are outside the measurement.

## Go hot-path measurements

On the 4,156,060-row staging fixture, the application uses the calling goroutine and up to three additional workers for batches with at least 16 unique targets, at least eight shards, and radius up to eight. The extra worker budget is shared across concurrent requests. Work is divided by shard population. The caller receives matches in serial order, with bounded per-worker buffers. Compact postings use parity bits folded from the entire hash. For the reference radius-four batch, the filter reduced full-hash reads from 40,106 to 25,508 out of 329,498 posting visits.

| Go workload | Before | After |
| --- | ---: | ---: |
| Radius 4, one repeated target | 0.279 ms | 0.279 ms |
| Radius 4, 16 repeated targets | 0.632 ms | 0.458 ms |
| Radius 4, 64 repeated targets | 1.714 ms | 0.758 ms |
| Radius 4, 64 targets cycling through 4,096 inputs | 5.713 ms | 2.016 ms |
| Radius 8, 64 repeated targets, layout tuned for 8 | 22.245 ms | 8.994 ms |
| Radius 4, four concurrent clients, 64 repeated targets | 1,662 batches/s | 1,966 batches/s |

These are medians of three interleaved before/after runs on the Ryzen host with `GOMAXPROCS=4`. Each request includes transaction and generation validation. The rotating case measured 512 requests per run, covering all 64 batches eight times. For a repeated radius-four batch of 64, direct generation-row decoding and the search changes together took allocations from 197 to 62 per request. Allocated bytes per request rose from about 13.7 kB to 16.2 kB including worker channels.

In a separate run that collected every target–ID pair, the new Go path took 0.772 ms and the radius-four PostgreSQL MIH index took 1.131 ms for the same repeated batch. Go uses up to four cores per batch here. Both PostgreSQL indexes (MIH and BK-tree) agreed with the Go results across the benchmark workloads.

An amd64 AVX-512 prototype used vector popcount to filter 16 compact postings at a time, with scalar verification of survivors. On the serial baseline the median was 1.616 ms with vector filtering enabled and 1.698 ms with it disabled. The production path uses portable Go and hardware scalar popcount where available.

Run the following with the fixture and `MIHAMMING_BENCH_DSN` described below. Each command defaults to the distance-four layout.

```bash
go test -mod=readonly ./internal/mihamming -run '^$' -bench 'BenchmarkConfiguredLookup|BenchmarkLookupLoad' -benchmem -count=3
go test -mod=readonly ./internal/mihamming -run '^$' -bench BenchmarkRotatingLookup -benchtime=512x -count=3
```

## Earlier serial baseline

| Targets | Radius | Go MIH | pg_mihamming | BK-tree |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 0.253 | 0.161 | 1.952 |
| 1 | 4 | 0.277 | 0.161 | 31.197 |
| 1 | 8 | 0.430 | 0.321 | 126.413 |
| 64 | 2 | 0.832 | 1.123 | 60.261 |
| 64 | 4 | 1.625 | 1.174 | 256.364 |
| 64 | 8 | 49.396 | 15.181 | 383.445 |

Each cell is the median of three warm Go benchmark means in milliseconds per batch. All three implementations returned identical pairs, including multiplicities. The 64-target batch used 32 stored hashes and 32 stored hashes with their lowest two bits flipped. The single-target case used the first stored hash from that sample. These are repeated lookups of the same targets.

The first Go lookup built the entire index from a warm database in 883 ms. Total live Go heap after GC was 168.9 MiB. Forcing a reload of the largest range (132,639 PHASH rows) took 23.7 ms including the subsequent lookup. Each application process maintains its own cache.

## Controlled check of PostgreSQL layouts

The two PostgreSQL indexes were built on copies of the same 4,156,060 rows in one isolated PostgreSQL 18.4 database. Go and both SQL paths used identical 64-target batches (sampling seeds 17, 53 and 91), and every result was checked against an exhaustive XOR/popcount scan. Each path ran three warmups and twelve timed queries per batch, rotating execution order. The values below are medians of the three batch medians, in milliseconds.

| Query radius | PostgreSQL shared_buffers | pg_mihamming layout 4 | pg_mihamming layout 8 | Go configured for query radius |
| ---: | ---: | ---: | ---: | ---: |
| 4 | 128 MiB | 4.04 | 120.4 | 7.30 |
| 8 | 128 MiB | 36.11 | 127.6 | 23.66 |
| 4 | 1 GiB | 1.77 | 49.73 | 7.05 |
| 8 | 1 GiB | 14.89 | 49.14 | 23.33 |

When each path ran consecutively with 1 GiB of shared buffers, the radius-four medians were 1.14 ms for PostgreSQL layout four and 1.47 ms for Go. At radius eight, PostgreSQL layout four took 13.26 ms, PostgreSQL layout eight took 48.36 ms and Go took 21.85 ms.

For seed 17 at radius eight, each path returned the same 334 target–ID pairs. Counting actual bucket populations gives 3,969,263 posting visits for layout four and 21,233,298 for layout eight. Layout four probes 69 buckets per target across five 12–13-bit chunks. Layout eight probes nine exact buckets across nine 7–8-bit chunks. Its shorter keys make the individual posting lists much longer. These counts include visits to the same fingerprint through multiple chunks.

Both radius-eight plans used the expected indexes. With 128 MiB of shared buffers, the example layout-eight query reported 34,332 shared blocks read. With 1 GiB it reported 43,757 shared-buffer hits and zero reads. A shared-buffer read can be served by the OS cache. The layout-eight index occupied 573 MiB, compared with 319 MiB for layout four.

To reproduce, use the disposable fixture from the reproduction section with a layout-four index on `fingerprints`. Add a copy for layout eight as follows, set `MIHAMMING_COMPARE_DSN` to that database, and run `go test -mod=readonly ./benchmarks/phash -run TestControlledLayouts -v -count=1`. Set `MIHAMMING_COMPARE_ORDER=isolated` to run each path consecutively.

```sql
CREATE TABLE fingerprints8 AS SELECT * FROM fingerprints;
CREATE INDEX mih8 ON fingerprints8 USING mihamming(hash) WITH (optimized_distance=8);
ANALYZE fingerprints8;
```

## Configured Go layouts

A fresh staging copy with the same 4,156,060 fingerprints was used to measure the layout selected at startup. Each build read a warm PostgreSQL database into an empty application cache. Build measurements are medians of three fresh processes per configuration. Retained heap is the change in live Go heap after GC. Peak RSS includes the entire benchmark process through the build and excludes PostgreSQL.

| Configured distance | Chunk widths in bits | Load and build | Retained heap | Peak RSS (observed range) | 64 targets, radius 4 | 64 targets, radius 8 |
| ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 4 | 13/13/13/13/12 | 858 ms | 167.5 MiB | 258–265 MiB | 1.74 ms | 48.71 ms |
| 8 | 12/12/12/10/9/9 | 912 ms | 270.1 MiB | 359–386 MiB | 2.89 ms | 22.59 ms |

The 64-target timings include version checks and visiting the matches. At radius eight the six-chunk layout probes one-bit neighbors in the first three chunks and exact buckets in the other three. The wider signature rejects more candidates before fetching their full hashes. Copying the extension's nine-chunk layout with compact postings took 102 ms for the same radius-eight batch.

To measure build memory, use the disposable fixture below. Compile once and run the executable directly so peak RSS excludes the Go compiler. Repeat in fresh processes with `MIHAMMING_BENCH_DISTANCE` set to 4 and 8. The sub-benchmark filter runs only setup for the build measurement.

```bash
go test -mod=readonly -c -o /tmp/mihamming-bench.test ./internal/mihamming
MIHAMMING_BENCH_DISTANCE=4 /usr/bin/time -v /tmp/mihamming-bench.test \
  -test.run '^$' -test.bench 'BenchmarkConfiguredLookup/buildonly' -test.v
```

## Where the Go lookup spends time

A follow-up run used a fresh copy of the 4,156,060 staging hashes and the same target sampling procedure. The read-only transaction and version check alone took 240 µs with all 80 ranges current. Searching a pinned Go snapshot for one target took 3.2 µs at radius two and 8.7 µs at radius four. These search-only timings counted matches in process.

For 64 targets, radius four visited 329,498 postings. The compact hash signature eliminated all but 40,106 full-entry reads. At radius eight, Go visited 2,242,996 postings and fetched 1,651,236 full entries. The extension stores the full hash in each posting, so its verification loop can read consecutive hashes directly.

An experimental Go layout duplicated each 16-byte hash/ID entry into the five posting lists, replacing the 4-byte compact postings. Searching a warm snapshot at radius eight fell from 48.6 ms to 23.9 ms per 64 targets (median of three benchmark means). At radius four the two layouts took 1.31 and 1.29 ms. The wider postings cost about 238 MiB extra on this corpus. The comparison identifies a large cost of indirect reads at radius eight. It does not apportion the remaining difference to the PostgreSQL extension.

## Reproduction

Use an empty disposable PostgreSQL database with the pg_mihamming 0.1.0 extension files installed. Set `STAGING_DSN` to the source and `MIHAMMING_BENCH_DSN` to the disposable database. Run from the repository root in Bash. The current benchmark compares Go with pg_mihamming. The BK-tree column records an earlier run.

```bash
set -eo pipefail
export MIHAMMING_BENCH_DSN
psql -X "$MIHAMMING_BENCH_DSN" -v ON_ERROR_STOP=1 -c "
  CREATE TABLE fingerprints (
    id integer PRIMARY KEY, hash bigint NOT NULL, algorithm text DEFAULT 'PHASH'
  );"
psql -X "$STAGING_DSN" -v ON_ERROR_STOP=1 -c "
  COPY (SELECT id, hash FROM fingerprints WHERE algorithm = 'PHASH') TO STDOUT" |
  psql -X "$MIHAMMING_BENCH_DSN" -v ON_ERROR_STOP=1 -c 'COPY fingerprints(id, hash) FROM STDIN'
psql -X "$MIHAMMING_BENCH_DSN" -v ON_ERROR_STOP=1 -1 \
  -f internal/database/migrations/postgres/78_phash_generations.up.sql
psql -X "$MIHAMMING_BENCH_DSN" -v ON_ERROR_STOP=1 -c "
  CREATE EXTENSION pg_mihamming;
  CREATE INDEX ON fingerprints USING mihamming (hash) WITH (optimized_distance = 4);
  ANALYZE fingerprints;"
go test -mod=readonly ./internal/mihamming -run '^$' -bench=BenchmarkLookup -benchtime=1s -count=3 -v
```
