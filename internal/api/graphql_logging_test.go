package api

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/auth"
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
	for range 2 {
		trackRootCancellation(t.Context(), func(ctx context.Context) graphql.Marshaler {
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

func TestCensoredGraphQLErrorLogging(t *testing.T) {
	output := captureGraphQLLogs(t)
	logger.WithContext(t.Context()).Logger.SetLevel(logrus.InfoLevel)
	ctx := t.Context()
	got := presentGraphQLError(ctx, errors.New("database unavailable"))
	require.Equal(t, "Internal server error", got.Message)
	require.Contains(t, output.String(), "database unavailable")
	require.Contains(t, output.String(), "level=error")
	output.Reset()
	got = presentGraphQLError(ctx, auth.ErrUnauthorized)
	require.Equal(t, auth.ErrUnauthorized.Error(), got.Message)
	require.Empty(t, output.String())
}
