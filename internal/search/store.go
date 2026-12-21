package search

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	log "github.com/sirupsen/logrus"
)

type Store struct {
	ctx     context.Context
	cancel  context.CancelFunc
	db      *pgxpool.Pool
	mu      sync.RWMutex
	indices map[Kind]*index

	// A read following a local commit must observe that commit even when the
	// listener has not yet received its notifications.
	committed atomic.Uint64
	applied   atomic.Uint64
	synced    chan struct{}
	barrier   sync.Mutex
}

func New(db *pgxpool.Pool) *Store {
	ctx, cancel := context.WithCancel(context.Background())
	return &Store{ctx: ctx, cancel: cancel, db: db, synced: make(chan struct{}, 1)}
}
func (s *Store) Close()     { s.cancel() }
func (s *Store) Committed() { s.committed.Add(1) }

// Bulk builds aggregate aliases and credits once. Incremental loads restrict
// those lookups to the changed scenes.
const allScenes = `
WITH credits AS (
 SELECT sp.scene_id, string_agg(concat_ws(' ',p.name,sp."as"),' ') AS names
 FROM scene_performers sp JOIN performers p ON p.id=sp.performer_id GROUP BY sp.scene_id
), studio_names AS MATERIALIZED (
 SELECT s.id,s.parent_studio_id,s.name,string_agg(a.alias,' ') AS aliases
 FROM studios s LEFT JOIN studio_aliases a ON a.studio_id=s.id GROUP BY s.id
)
SELECT s.id, ARRAY[coalesce(s.title,''),coalesce(s.code,''),coalesce(s.date,''),
 coalesce(c.names,''),coalesce(t.name,''),coalesce(t.aliases,''),coalesce(n.name,''),coalesce(n.aliases,'')], ''
FROM scenes s LEFT JOIN credits c ON c.scene_id=s.id
LEFT JOIN studio_names t ON t.id=s.studio_id LEFT JOIN studio_names n ON n.id=t.parent_studio_id
WHERE NOT s.deleted`

var sources = map[Kind]string{
	Scene: `SELECT s.id, ARRAY[coalesce(s.title,''),coalesce(s.code,''),coalesce(s.date,''),
 coalesce((SELECT string_agg(concat_ws(' ',p.name,sp."as"),' ') FROM scene_performers sp
           JOIN performers p ON p.id=sp.performer_id WHERE sp.scene_id=s.id),''),
 coalesce(t.name,''),coalesce((SELECT string_agg(alias,' ') FROM studio_aliases WHERE studio_id=t.id),''),
 coalesce(n.name,''),coalesce((SELECT string_agg(alias,' ') FROM studio_aliases WHERE studio_id=n.id),'')], ''
 FROM scenes s LEFT JOIN studios t ON t.id=s.studio_id LEFT JOIN studios n ON n.id=t.parent_studio_id
 WHERE NOT s.deleted`,
	Performer: `SELECT s.id, ARRAY[s.name,coalesce(s.disambiguation,'')] ||
 ARRAY(SELECT alias FROM performer_aliases WHERE performer_id=s.id), coalesce(s.gender,'')
 FROM performers s WHERE NOT s.deleted`,
	Studio: `SELECT s.id, ARRAY[s.name,coalesce(n.name,'')] ||
 ARRAY(SELECT alias FROM studio_aliases WHERE studio_id=s.id), ''
 FROM studios s LEFT JOIN studios n ON n.id=s.parent_studio_id WHERE NOT s.deleted`,
	Tag: `SELECT s.id, ARRAY[s.name] || ARRAY(SELECT alias FROM tag_aliases WHERE tag_id=s.id), ''
 FROM tags s WHERE NOT s.deleted`,
}

func (s *Store) ready(ctx context.Context) error {
	target := s.committed.Load()
	if s.applied.Load() >= target {
		return nil
	}
	s.barrier.Lock()
	defer s.barrier.Unlock()
	if s.applied.Load() >= target {
		return nil
	}
	if _, err := s.db.Exec(ctx, "SELECT pg_notify('stash_search_changed', $1)", fmt.Sprintf("sync:%d", target)); err != nil {
		return err
	}
	for s.applied.Load() < target {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-s.synced:
		}
	}
	return nil
}
func (s *Store) ack(seq uint64) {
	if seq > s.applied.Load() {
		s.applied.Store(seq)
		select {
		case s.synced <- struct{}{}:
		default:
		}
	}
}

// A nil batch rebuilds the complete snapshot. Only the listener writes.
func (s *Store) refresh(ctx context.Context, pending map[Kind][]uuid.UUID) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() {
		// Rollback is a no-op after commit. The main path returns transaction errors.
		_ = tx.Rollback(ctx)
	}()
	var initial map[Kind]*index
	if pending == nil {
		initial = make(map[Kind]*index)
	}
	changes := map[Kind][]Document{}
	for _, kind := range []Kind{Scene, Performer, Studio, Tag} {
		query := sources[kind]
		var args []any
		if initial != nil {
			initial[kind] = newIndex()
			if kind == Scene {
				query = allScenes
			}
		} else {
			if len(pending[kind]) == 0 {
				continue
			}
			query += " AND s.id=ANY($1::uuid[])"
			args = append(args, pending[kind])
		}
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("loading %s: %w", kind, err)
		}
		for rows.Next() {
			var d Document
			if err := rows.Scan(&d.ID, &d.Fields, &d.Gender); err != nil {
				rows.Close()
				return err
			}
			if initial != nil {
				initial[kind].add(kind, d)
			} else {
				changes[kind] = append(changes[kind], d)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if initial != nil {
		initial[Scene].finishScenes()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.indices = initial
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for kind, ids := range pending {
		for _, id := range ids {
			s.indices[kind].remove(id)
		}
		for _, d := range changes[kind] {
			s.indices[kind].add(kind, d)
		}
	}
	return nil
}
func (s *Store) Search(ctx context.Context, k Kind, term string, limit, offset int, gender *string) (Result, error) {
	if limit < 0 || offset < 0 {
		return Result{}, fmt.Errorf("negative search limit or offset")
	}
	if err := s.ready(ctx); err != nil {
		return Result{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.indices[k].ranked(k, term, limit, offset, gender), nil
}
func (s *Store) SceneMatches(ctx context.Context, term string) ([]uuid.UUID, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.indices[Scene].strict(term), nil
}

func (s *Store) subscribe(ctx context.Context) (*pgx.Conn, error) {
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return nil, err
	}
	// Subscribe before taking the snapshot. Replaying IDs already in that
	// snapshot is harmless because refresh reads their current state.
	if _, err = conn.Exec(ctx, "LISTEN stash_search_changed"); err == nil {
		seq := s.committed.Load()
		err = s.refresh(ctx, nil)
		if err == nil {
			s.ack(seq)
			return conn, nil
		}
	}
	conn.Close(context.Background())
	return nil, err
}
func (s *Store) Initialize(ctx context.Context) error {
	conn, err := s.subscribe(ctx)
	if err != nil {
		return err
	}
	go func() {
		for {
			err = s.consume(conn)
			conn.Close(context.Background())
			for s.ctx.Err() == nil {
				log.WithError(err).Warn("reconnecting search listener")
				select {
				case <-s.ctx.Done():
					return
				case <-time.After(time.Second):
				}
				conn, err = s.subscribe(s.ctx)
				if err == nil {
					break
				}
			}
			if s.ctx.Err() != nil {
				return
			}
		}
	}()
	return nil
}
func (s *Store) consume(conn *pgx.Conn) error {
	for {
		n, err := conn.WaitForNotification(s.ctx)
		if err != nil {
			return err
		}
		batch, fence, err := collectChanges(s.ctx, conn, n.Payload)
		if err != nil {
			return err
		}
		if len(batch) > 0 {
			if err := s.refresh(s.ctx, batch); err != nil {
				return err
			}
		}
		s.ack(fence)
	}
}

// PostgreSQL delivers one notification per distinct payload after commit.
// Coalesce a burst before fetching the current rows, bounded like the PHASH listener.
func collectChanges(parent context.Context, conn *pgx.Conn, payload string) (map[Kind][]uuid.UUID, uint64, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Millisecond)
	defer cancel()
	batch := make(map[Kind][]uuid.UUID)
	seen := make(map[string]bool)
	for count := 1; ; count++ {
		key, value, ok := strings.Cut(payload, ":")
		if !ok {
			return nil, 0, fmt.Errorf("invalid search notification %q", payload)
		}
		if key == "sync" {
			seq, err := strconv.ParseUint(value, 10, 64)
			return batch, seq, err
		}
		if !seen[payload] {
			kind := Kind(key)
			if _, ok := sources[kind]; !ok {
				return nil, 0, fmt.Errorf("unknown search kind %q", key)
			}
			id, err := uuid.FromString(value)
			if err != nil {
				return nil, 0, err
			}
			batch[kind] = append(batch[kind], id)
			seen[payload] = true
		}
		if count >= 1024 || ctx.Err() != nil {
			break
		}
		n, err := conn.WaitForNotification(ctx)
		if errors.Is(err, context.DeadlineExceeded) {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		payload = n.Payload
	}
	return batch, 0, nil
}
