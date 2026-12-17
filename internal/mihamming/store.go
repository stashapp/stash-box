package mihamming

import (
	"context"
	"errors"
	"maps"
	"math/bits"
	"slices"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/queries"
)

const shardBits = 18
const compactAfter = 256

// publishedShard shares its immutable base with snapshots held by readers.
type publishedShard struct {
	entries []Entry // sorted by ID
	base    shardIndex
	removed map[int]bool
	added   []Entry
}

func (s *publishedShard) Len() int { return len(s.entries) - len(s.removed) + len(s.added) }
func (s *publishedShard) Matches(dst []Entry, target int64, radius int) []Entry {
	start := len(dst)
	if s.base != nil {
		dst = s.base.Matches(dst, target, radius)
	}
	if len(s.removed) > 0 {
		keep := dst[:start]
		for _, e := range dst[start:] {
			if !s.removed[e.ID] {
				keep = append(keep, e)
			}
		}
		dst = keep
	}
	for _, e := range s.added {
		if bits.OnesCount64(uint64(target^e.Hash)) <= radius {
			dst = append(dst, e)
		}
	}
	return dst
}

// Store maintains an in-memory pHash index and publishes immutable snapshots for readers.
type Store struct {
	layout   layout
	pool     *pgxpool.Pool
	mu       sync.RWMutex
	shards   map[int]publishedShard
	snapshot Snapshot
}

func NewStore(pool *pgxpool.Pool, distance int) *Store {
	return &Store{pool: pool, layout: layoutForDistance(distance)}
}

// Initialize loads the authoritative rows before the server accepts requests.
func (c *Store) Initialize(ctx context.Context) error {
	conn, err := c.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	return c.load(ctx, conn)
}

func (c *Store) load(ctx context.Context, conn interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) error {
	rows, err := conn.Query(ctx, "SELECT id,hash FROM fingerprints WHERE algorithm='PHASH' ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	shards := make(map[int]publishedShard)
	var entries []Entry
	var bucket int
	flush := func() {
		if len(entries) > 0 {
			shards[bucket] = publishedShard{entries: entries, base: build(entries, c.layout)}
			entries = nil
		}
	}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Hash); err != nil {
			return err
		}
		if key := e.ID >> shardBits; key != bucket {
			flush()
			bucket = key
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	flush()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shards = shards
	c.publish()
	return nil
}

func (c *Store) publish() {
	result := make(Snapshot, 0, len(c.shards))
	for _, k := range slices.Sorted(maps.Keys(c.shards)) {
		s := c.shards[k]
		if len(s.added) == 0 && len(s.removed) == 0 {
			result = append(result, s.base)
		} else {
			result = append(result, &s)
		}
	}
	c.snapshot = result
}

func (c *Store) apply(ids []int, live map[int]int64) {
	grouped := make(map[int][]int)
	for _, id := range ids {
		key := id >> shardBits
		grouped[key] = append(grouped[key], id)
	}
	for key, changed := range grouped {
		s := c.shards[key]
		added := make(map[int]int64, len(s.added))
		for _, e := range s.added {
			added[e.ID] = e.Hash
		}
		removed := maps.Clone(s.removed)
		for _, id := range changed {
			hash, exists := live[id]
			i := sort.Search(len(s.entries), func(i int) bool { return s.entries[i].ID >= id })
			if i < len(s.entries) && s.entries[i].ID == id {
				if exists && s.entries[i].Hash == hash {
					delete(removed, id)
					delete(added, id)
					continue
				}
				if removed == nil {
					removed = make(map[int]bool)
				}
				removed[id] = true
			}
			if exists {
				added[id] = hash
			} else {
				delete(added, id)
			}
		}
		s.removed = removed
		s.added = make([]Entry, 0, len(added))
		for id, hash := range added {
			s.added = append(s.added, Entry{ID: id, Hash: hash})
		}
		if s.Len() == 0 {
			delete(c.shards, key)
			continue
		}
		if len(added)+len(removed) >= compactAfter {
			entries := make([]Entry, 0, s.Len())
			for _, e := range s.entries {
				if !removed[e.ID] {
					entries = append(entries, e)
				}
			}
			entries = append(entries, s.added...)
			sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
			s = publishedShard{entries: entries, base: build(entries, c.layout)}
		}
		c.shards[key] = s
	}
	c.publish()
}

func (c *Store) Read(ctx context.Context, fn func(*queries.Queries, Snapshot) error) error {
	conn, err := c.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	c.mu.RLock()
	if c.snapshot == nil {
		c.mu.RUnlock()
		return errors.New("fingerprint index has not been initialized")
	}
	index := c.snapshot
	c.mu.RUnlock()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(queries.New(tx), index); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
