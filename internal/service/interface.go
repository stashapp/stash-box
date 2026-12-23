package service

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stashapp/stash-box/internal/queries"
)

const txnFinalizeTimeout = 5 * time.Second

// createWithTxnFunc creates a WithTxn function using the provided pgx pool.
func createWithTxnFunc(pool *pgxpool.Pool, wake func()) queries.WithTxnFunc {
	return func(ctx context.Context, fn func(*queries.Queries) error) (err error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}

		// Once fn returns, finish the transaction even if the caller has gone
		// away. Start the timeout here so long queries don't consume it.
		defer func() {
			finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txnFinalizeTimeout)
			defer cancel()

			if p := recover(); p != nil {
				_ = tx.Rollback(finalizeCtx)
				panic(p)
			}
			if err != nil {
				_ = tx.Rollback(finalizeCtx)
				return
			}
			err = tx.Commit(finalizeCtx)
			if err == nil && wake != nil {
				wake()
			}
		}()

		return fn(queries.New(tx))
	}
}
