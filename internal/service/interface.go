package service

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stashapp/stash-box/internal/queries"
)

// createWithTxnFunc creates a WithTxn function using the provided pgx pool.
func createWithTxnFunc(pool *pgxpool.Pool, wake func()) queries.WithTxnFunc {
	return func(ctx context.Context, fn func(*queries.Queries) error) (err error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}

		// Finish the transaction even if the caller cancels or its deadline expires.
		defer func() {
			finalizeCtx := context.WithoutCancel(ctx)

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
