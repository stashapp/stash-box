package mihamming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stashapp/stash-box/pkg/logger"
)

// Listen builds the startup snapshot and owns one connection until ctx ends.
func (c *Store) Listen(ctx context.Context) error {
	conn, err := c.subscribe(ctx)
	if err != nil {
		return err
	}
	go func() {
		for {
			err = c.consume(ctx, conn)
			conn.Close(context.Background())
			if ctx.Err() != nil {
				return
			}
			logger.Warnf("PHASH listener disconnected: %v", err)
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				conn, err = c.subscribe(ctx)
				if err == nil {
					break
				}
				logger.Warnf("PHASH listener reconnect: %v", err)
			}
		}
	}()
	return nil
}

func (c *Store) subscribe(ctx context.Context) (*pgx.Conn, error) {
	cfg := c.pool.Config().ConnConfig
	cfg.RuntimeParams["application_name"] += "-phash-listener"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// The table lock prevents a write from committing between the snapshot and
	// activation of LISTEN. It is only held during startup or reconnection.
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE fingerprints IN SHARE MODE"); err != nil {
			return err
		}
		// Resolve the same table as the snapshot query, even with a multi-schema search path.
		var channel string
		if err := tx.QueryRow(ctx, "SELECT 'phash_change_' || 'fingerprints'::regclass::oid").Scan(&channel); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return err
		}
		return c.load(ctx, tx)
	})
	if err != nil {
		conn.Close(context.Background())
		return nil, err
	}
	return conn, nil
}

func (c *Store) consume(ctx context.Context, conn *pgx.Conn) error {
	for {
		first, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		live := make(map[int]int64)
		changed := make(map[int]bool)
		reset := false
		// Start the timer on the first event so an idle listener does no work.
		batch, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
		n := first
		for count := 1; ; count++ {
			var e struct {
				Action string
				ID     int
				Hash   int64
			}
			err = json.Unmarshal([]byte(n.Payload), &e)
			if err != nil {
				cancel()
				return err
			}
			switch e.Action {
			case "clear":
				reset = true
				clear(live)
				clear(changed)
			case "put":
				changed[e.ID] = true
				live[e.ID] = e.Hash
			case "delete":
				changed[e.ID] = true
				delete(live, e.ID)
			default:
				cancel()
				return fmt.Errorf("unknown PHASH action %q", e.Action)
			}
			if count >= 1024 || batch.Err() != nil {
				break
			}
			n, err = conn.WaitForNotification(batch)
			if errors.Is(err, context.DeadlineExceeded) {
				break
			}
			if err != nil {
				cancel()
				return err
			}
		}
		cancel()
		c.mu.Lock()
		if reset {
			clear(c.shards)
		}
		c.apply(slices.Collect(maps.Keys(changed)), live)
		c.mu.Unlock()
	}
}
