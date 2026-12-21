package storage

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gofrs/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRemoveS3Files(t *testing.T) {
	deleted := uuid.Must(uuid.NewV4())
	denied := uuid.Must(uuid.NewV4())
	missing := uuid.Must(uuid.NewV4())
	ids := []uuid.UUID{deleted, denied, missing}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.True(t, r.URL.Query().Has("delete"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		for _, id := range ids {
			assert.Contains(t, string(body), shardedKey(id.String()))
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprintf(w, `<DeleteResult>
			<Error><Key>%s</Key><Code>AccessDenied</Code><Message>denied</Message></Error>
			<Deleted><Key>%s</Key></Deleted>
		</DeleteResult>`, shardedKey(denied.String()), shardedKey(deleted.String()))
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("test", "secret", ""),
		Region: "us-east-1",
	})
	require.NoError(t, err)
	results, err := removeS3Files(t.Context(), client, "images", ids)
	require.NoError(t, err)
	require.EqualValues(t, 1, requests.Load())
	require.Contains(t, results, deleted)
	require.NoError(t, results[deleted])
	require.ErrorContains(t, results[denied], "denied")
	require.NotContains(t, results, missing)
}
