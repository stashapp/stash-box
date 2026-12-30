package api

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/pkg/logger"
)

func captureGraphQLLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	output := new(bytes.Buffer)
	log := logger.WithContext(t.Context()).Logger
	previous, level := log.Out, log.GetLevel()
	log.SetOutput(output)
	log.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() {
		log.SetOutput(previous)
		log.SetLevel(level)
	})
	return output
}

func TestLogGraphQLCancellationOncePerRoot(t *testing.T) {
	output := captureGraphQLLogs(t)
	ctx := graphql.WithOperationContext(t.Context(), &graphql.OperationContext{
		Operation: &ast.OperationDefinition{Operation: ast.Mutation},
	})
	for range 2 {
		logGraphQLRoot(ctx, func(ctx context.Context) graphql.Marshaler {
			var wg sync.WaitGroup
			for range 20 {
				wg.Go(func() {
					logGraphQLError(ctx, graphql.DefaultErrorPresenter(ctx, context.Canceled))
				})
			}
			wg.Wait()
			logGraphQLError(ctx, errors.New("unrelated error"))
			return graphql.Null
		})
	}
	require.Equal(t, 2, strings.Count(output.String(), "graphql.error.kind="))
	require.Equal(t, 2, strings.Count(output.String(), "unrelated error"))
}

func TestLogOversizedPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		query   string
		options []client.Option
		want    []string
	}{
		{
			name:    "input variable and alias",
			query:   "query Browse($input: SceneQueryInput!) { s: queryScenes(input: $input) { count } }",
			options: []client.Option{client.Var("input", map[string]any{"page": 2, "per_page": 75000, "title": "secret"})},
			want:    []string{"graphql.operation.name=Browse", "graphql.field.name=queryScenes", "graphql.page=2", "graphql.requested_page_size=75000"},
		},
		{
			name:    "inline input with variable",
			query:   "query Browse($size: Int!) { queryScenes(input: {per_page: $size}) { count } }",
			options: []client.Option{client.Var("size", 101)},
			want:    []string{"graphql.page=1", "graphql.requested_page_size=101"},
		},
		{
			name:  "search limit in fragment",
			query: `query { ...Search } fragment Search on Query { searchScenes(term: "secret", limit: 201) { count } }`,
			want:  []string{"graphql.field.name=searchScenes", "graphql.requested_page_size=201"},
		},
		{
			name:  "per page takes precedence over limit",
			query: `{ searchScenes(term: "secret", limit: 75000, per_page: 100) { count } }`,
		},
		{
			name:  "default size",
			query: "{ queryScenes(input: {}) { count } }",
		},
		{
			name:  "changelog uses a different limit",
			query: `{ sceneChangelog(since: "2026-01-01T00:00:00Z", limit: 5000) { __typename } }`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := captureGraphQLLogs(t)

			srv := handler.New(models.NewExecutableSchema(models.Config{}))
			srv.AddTransport(transport.POST{})
			srv.AroundRootFields(logGraphQLRoot)
			// Stop immediately before resolution so the test needs no database.
			called := false
			var before string
			srv.AroundRootFields(func(context.Context, graphql.RootResolver) graphql.Marshaler {
				called = true
				before = output.String()
				return graphql.Null
			})
			c := client.New(srv, func(r *client.Request) {
				user := &auth.AuthUser{Name: "alice", APIKey: "secret key"}
				r.HTTP = r.HTTP.WithContext(context.WithValue(r.HTTP.Context(), auth.ContextUser, user))
			})
			response, err := c.RawPost(tc.query, tc.options...)
			require.NoError(t, err)
			require.Empty(t, response.Errors, string(response.Errors))
			require.True(t, called)
			if tc.want == nil {
				require.Empty(t, output.String())
				return
			}
			require.Contains(t, before, "user.name=alice")
			require.NotContains(t, before, "secret")
			for _, field := range tc.want {
				require.Contains(t, before, field)
			}
		})
	}
}
