package queries

import "context"

// WithTxnFunc runs fn in a transaction. The caller's context governs
// acquisition and BEGIN. Use that same context for queries inside fn.
type WithTxnFunc func(context.Context, func(*Queries) error) error

// Service interface that all services should implement
type Service interface {
	WithTxn(context.Context, func(*Queries) error) error
}
