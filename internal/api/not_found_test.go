package api

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

func TestPresentGraphQLError(t *testing.T) {
	require.Equal(t, "Internal server error", presentGraphQLError(t.Context(), errors.New("secret")).Message)
	path := ast.Path{ast.PathName("update")}
	for _, cause := range []error{pgx.ErrNoRows, fmt.Errorf("lookup: %w", pgx.ErrNoRows)} {
		original := gqlerror.WrapPath(path, cause)
		got := presentGraphQLError(t.Context(), original)
		require.Equal(t, "Resource not found", got.Message)
		require.Equal(t, path, got.Path)
		require.Equal(t, cause.Error(), original.Message)
	}
	wrapped := fmt.Errorf("private details: %w", errutil.Public("invalid invite"))
	require.Equal(t, "invalid invite", presentGraphQLError(t.Context(), wrapped).Message)
	original := gqlerror.WrapPath(path, errors.New("private details"))
	original.Extensions = map[string]any{"debug": "secret"}
	got := presentGraphQLError(t.Context(), original)
	require.Empty(t, got.Extensions)
	require.Equal(t, "Internal server error", got.Message)
}
