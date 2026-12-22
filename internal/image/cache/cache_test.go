package cache

import (
	"testing"

	"github.com/gofrs/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/config"
)

func TestDeleteCachedImageVariants(t *testing.T) {
	old := config.C.ImageMaxSize
	t.Cleanup(func() { config.C.ImageMaxSize = old })
	config.C.ImageMaxSize = 960
	c := cacheManager{path: t.TempDir()}
	id := uuid.Must(uuid.NewV4())
	other := uuid.Must(uuid.NewV4())
	sizes := []int{300, 600, 1280, 960}
	for _, size := range sizes {
		require.NoError(t, c.Write(id, size, []byte("thumb")))
	}
	require.NoError(t, c.Write(other, 300, []byte("other")))
	require.False(t, IsAllowedSize(960))
	require.NoError(t, c.Delete(id))
	require.NoError(t, c.Delete(id))
	for _, size := range sizes {
		require.NoFileExists(t, c.getItemPath(id, size))
	}
	require.FileExists(t, c.getItemPath(other, 300))
}
