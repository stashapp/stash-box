package search

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"
	log "github.com/sirupsen/logrus"
)

type Database interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}
type Store struct {
	ctx     context.Context
	cancel  context.CancelFunc
	db      Database
	mu      sync.RWMutex
	indices map[Kind]*index
	dirty   atomic.Bool
	worker  atomic.Bool
}

func New(db Database) *Store {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Store{db: db, ctx: ctx, cancel: cancel}
	s.dirty.Store(true)
	return s
}

func (s *Store) Close() { s.cancel() }

// Wake coalesces commits. Readers racing the worker can finish the refresh themselves.
func (s *Store) Wake() {
	s.dirty.Store(true)
	if s.worker.CompareAndSwap(false, true) {
		go s.drain()
	}
}
func (s *Store) drain() {
	for {
		if s.ctx.Err() != nil {
			return
		}
		if err := s.ready(s.ctx); err != nil {
			if s.ctx.Err() != nil {
				return
			}
			log.WithError(err).Error("refreshing search index")
			time.Sleep(time.Second)
			continue
		}
		s.worker.Store(false)
		if !s.dirty.Load() || !s.worker.CompareAndSwap(false, true) {
			return
		}
	}
}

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
	s.mu.RLock()
	dirty := s.dirty.Load()
	s.mu.RUnlock()
	if !dirty {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty.Swap(false) {
		return nil
	}
	if err := s.refresh(ctx); err != nil {
		s.dirty.Store(true)
		return err
	}
	return nil
}
func (s *Store) refresh(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	pending := map[Kind][]uuid.UUID{}
	rows, err := tx.Query(ctx, "DELETE FROM search_pending RETURNING kind,entity_id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var kind Kind
		var id uuid.UUID
		if err := rows.Scan(&kind, &id); err != nil {
			rows.Close()
			return err
		}
		pending[kind] = append(pending[kind], id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var initial map[Kind]*index
	if s.indices == nil {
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
		s.indices = initial
		return nil
	}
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

func (s *Store) Initialize(ctx context.Context) error { return s.ready(ctx) }

// Listen uses a dedicated connection so an idle listener never occupies a pool slot.
// Draining after LISTEN also covers commits during a disconnect.
func (s *Store) Listen(config *pgx.ConnConfig) {
	for s.ctx.Err() == nil {
		conn, err := pgx.ConnectConfig(s.ctx, config)
		if err == nil {
			_, err = conn.Exec(s.ctx, "LISTEN stash_search_changed")
			if err == nil {
				s.Wake()
			}
			for err == nil {
				_, err = conn.WaitForNotification(s.ctx)
				if err == nil {
					s.Wake()
				}
			}
			conn.Close(context.Background())
		}
		if s.ctx.Err() != nil {
			return
		}
		log.WithError(err).Warn("reconnecting search notification listener")
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
