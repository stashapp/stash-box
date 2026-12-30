package api

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/99designs/gqlgen/graphql"
	"github.com/sirupsen/logrus"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/stashapp/stash-box/internal/auth"
	queryhelper "github.com/stashapp/stash-box/internal/service/query"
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

// Log the requested size before the resolver starts, even for unsampled traces.
// The field's schema name works for aliases and fragments. Changelog limits
// follow a separate policy and are intentionally excluded.
func logGraphQLRoot(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
	op := graphql.GetOperationContext(ctx)
	if op.Operation.Operation == ast.Query {
		root := graphql.GetRootFieldContext(ctx)
		page, size := requestedPage(root.Field, op.Variables)
		if size > queryhelper.MaxPerPage {
			graphqlLog(ctx).WithFields(logrus.Fields{
				"graphql.page":                max(page, 1),
				"graphql.requested_page_size": size,
			}).Warn("Oversized GraphQL page requested")
		}
	}
	return next(context.WithValue(ctx, cancellationLoggedKey{}, new(atomic.Bool)))
}

func requestedPage(field graphql.CollectedField, vars map[string]any) (page, size int) {
	// Read only pagination values. Avoid rebuilding inline filters or evaluating
	// search terms just to log a request.
	readInt := func(value *ast.Value) int {
		raw, err := value.Value(vars)
		if err != nil {
			return 0
		}
		n, _ := graphql.UnmarshalInt(raw)
		return n
	}
	switch {
	case strings.HasPrefix(field.Name, "query"):
		arg := field.Arguments.ForName("input")
		if arg == nil {
			return 0, 0
		}
		if arg.Value.Kind == ast.ObjectValue {
			fields := arg.Value.Children
			return readInt(fields.ForName("page")), readInt(fields.ForName("per_page"))
		}
		value, _ := arg.Value.Value(vars)
		input, _ := value.(map[string]any)
		page, _ = graphql.UnmarshalInt(input["page"])
		size, _ = graphql.UnmarshalInt(input["per_page"])
	case strings.HasPrefix(field.Name, "search"):
		argInt := func(name string) int {
			if arg := field.Arguments.ForName(name); arg != nil {
				return readInt(arg.Value)
			}
			return 0
		}
		page = argInt("page")
		size = argInt("per_page")
		if size <= 0 {
			size = argInt("limit")
		}
	}
	return page, size
}
