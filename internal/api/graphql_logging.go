package api

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/99designs/gqlgen/graphql"
	"github.com/sirupsen/logrus"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/pkg/logger"
)

func graphqlLog(ctx context.Context) *logrus.Entry {
	entry := logger.WithContext(ctx)
	if user := auth.GetCurrentUser(ctx); user != nil {
		entry = entry.WithField("user.name", user.Name)
	}
	if graphql.HasOperationContext(ctx) {
		if op := graphql.GetOperationContext(ctx).Operation; op != nil && op.Name != "" {
			entry = entry.WithField("graphql.operation.name", op.Name)
		}
	}
	if root := graphql.GetRootFieldContext(ctx); root != nil && root.Field.Field != nil {
		entry = entry.WithField("graphql.field.name", root.Field.Name)
	}
	return entry
}

type cancellationLoggedKey struct{}

func logGraphQLError(ctx context.Context, err error) {
	// A canceled request can surface the same error on thousands of child
	// fields. Keep the first cancellation per root and all unrelated errors.
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			if logged, ok := ctx.Value(cancellationLoggedKey{}).(*atomic.Bool); ok && logged.Swap(true) {
				return
			}
			graphqlLog(ctx).WithField("graphql.error.kind", cause.Error()).WithError(err).Debug("GraphQL error")
			return
		}
	}
	graphqlLog(ctx).WithError(err).Debug("GraphQL error")
}

func trackRootCancellation(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
	return next(context.WithValue(ctx, cancellationLoggedKey{}, new(atomic.Bool)))
}
