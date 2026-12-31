//go:build integration

package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/queries"
)

func transactionPool(t *testing.T, tracer pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DB")
	if dsn == "" {
		dsn = "postgres@localhost/stash-box-test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig("postgres://" + dsn)
	require.NoError(t, err)
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestTransactionCanceledWhileWaitingForConnection(t *testing.T) {
	pool := transactionPool(t, nil)
	held, err := pool.Acquire(t.Context())
	require.NoError(t, err)
	defer held.Release()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- createWithTxnFunc(pool, nil)(ctx, func(*queries.Queries) error {
			return errors.New("unexpectedly acquired a connection")
		})
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(3 * time.Second):
		t.Fatal("transaction still waiting for a connection after caller deadline")
	}
}

func TestTransactionCanceledDuringQuery(t *testing.T) {
	pool := transactionPool(t, nil)
	require.NoError(t, pool.Ping(t.Context()))
	woke := false
	withTxn := createWithTxnFunc(pool, func() { woke = true })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := withTxn(ctx, func(tx *queries.Queries) error {
		timer := time.AfterFunc(50*time.Millisecond, cancel)
		defer timer.Stop()
		_, err := tx.DB().Exec(ctx, "SELECT pg_sleep(3)")
		return err
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, woke)
	require.NoError(t, pool.Ping(t.Context()))
}

type txnTraceKey struct{}

type txnTrace struct {
	command     string
	value       any
	hasDeadline bool
	err         error
}

func (tr *txnTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	tr.command = data.SQL
	tr.value = ctx.Value(txnTraceKey{})
	_, tr.hasDeadline = ctx.Deadline()
	tr.err = ctx.Err()
	return ctx
}

func (*txnTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestTransactionFinalization(t *testing.T) {
	failure := errors.New("callback failed")
	for _, tc := range []struct {
		name        string
		callbackErr error
		panics      bool
		command     string
		rows        int
	}{
		{name: "success", command: "commit", rows: 1},
		{name: "error", callbackErr: failure, command: "rollback"},
		{name: "panic", panics: true, command: "rollback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := &txnTrace{}
			pool := transactionPool(t, trace)
			_, err := pool.Exec(t.Context(), "CREATE TEMP TABLE txn_test (id int)")
			require.NoError(t, err)
			wakes := 0
			withTxn := createWithTxnFunc(pool, func() { wakes++ })
			ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), txnTraceKey{}, t.Name()), time.Minute)
			defer cancel()
			run := func() {
				err = withTxn(ctx, func(tx *queries.Queries) error {
					require.Equal(t, "begin", trace.command)
					require.True(t, trace.hasDeadline)
					require.Equal(t, t.Name(), trace.value)
					if _, err := tx.DB().Exec(ctx, "INSERT INTO txn_test VALUES (1)"); err != nil {
						return err
					}
					cancel()
					if tc.panics {
						panic(failure)
					}
					return tc.callbackErr
				})
			}
			if tc.panics {
				require.PanicsWithValue(t, failure, run)
			} else {
				run()
				require.ErrorIs(t, err, tc.callbackErr)
			}
			require.Equal(t, tc.command, trace.command)
			require.NoError(t, trace.err)
			require.Equal(t, t.Name(), trace.value)
			require.False(t, trace.hasDeadline)
			require.Equal(t, tc.rows, wakes)

			var count int
			require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM txn_test").Scan(&count))
			require.Equal(t, tc.rows, count)
		})
	}
}

func TestTransactionCommitFailureDoesNotWakeSearch(t *testing.T) {
	pool := transactionPool(t, nil)
	_, err := pool.Exec(t.Context(), "CREATE TEMP TABLE txn_test (id int UNIQUE DEFERRABLE INITIALLY DEFERRED)")
	require.NoError(t, err)
	woke := false
	withTxn := createWithTxnFunc(pool, func() { woke = true })
	err = withTxn(t.Context(), func(tx *queries.Queries) error {
		_, err := tx.DB().Exec(t.Context(), "INSERT INTO txn_test VALUES (1), (1)")
		require.NoError(t, err)
		return nil
	})
	require.ErrorContains(t, err, "23505")
	require.False(t, woke)
}
