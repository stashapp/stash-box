package mihamming

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/queries"
)

// Keep the ID boundaries aligned with migration 78.
const shardBits = 18

type shard struct {
	version int64
	index   shardIndex
}

// Cache is shared by services using a single database pool.
type Cache struct {
	layout layout
	pool   *pgxpool.Pool
	mu     sync.Mutex
	shards map[int]shard
}

func NewCache(pool *pgxpool.Pool, distance int) *Cache {
	return &Cache{layout: layoutForDistance(distance), pool: pool, shards: make(map[int]shard)}
}

// Read resolves matches and their database associations in one MVCC snapshot.
func (c *Cache) Read(ctx context.Context, fn func(*queries.Queries, Snapshot) error) error {
	return pgx.BeginTxFunc(ctx, c.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		index, err := c.load(ctx, tx)
		if err != nil {
			return err
		}
		return fn(queries.New(tx), index)
	})
}

func (c *Cache) load(ctx context.Context, tx pgx.Tx) (Snapshot, error) {
	rows, err := tx.Query(ctx, "SELECT bucket, version FROM phash_generations ORDER BY bucket")
	if err != nil {
		return nil, err
	}
	var versions []queries.PhashGeneration
	var v queries.PhashGeneration
	_, err = pgx.ForEachRow(rows, []any{&v.Bucket, &v.Version}, func() error {
		versions = append(versions, v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make(Snapshot, 0, len(versions))
	for _, v := range versions {
		s := c.shards[v.Bucket]
		if s.version != v.Version {
			lo := int64(v.Bucket) << shardBits
			hi := lo + (1 << shardBits) - 1
			rows, err := tx.Query(ctx, "SELECT hash, id FROM fingerprints WHERE algorithm='PHASH' AND id BETWEEN $1 AND $2", lo, hi)
			if err != nil {
				return nil, err
			}
			entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
			if err != nil {
				return nil, err
			}
			s = shard{version: v.Version, index: build(entries, c.layout)}
			c.shards[v.Bucket] = s
		}
		result = append(result, s.index)
	}
	return result, nil
}
