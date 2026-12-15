package storage

import (
	"context"
	"io"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/models"
)

func shardedKey(id string) string {
	return id[0:2] + "/" + id[2:4] + "/" + id
}

type Backend interface {
	WriteFile(ctx context.Context, file []byte, image *models.Image) error
	DestroyFile(ctx context.Context, image *models.Image) error
	// DestroyFiles reports a nil error for each confirmed deletion. Missing
	// results and failed keys stay queued for the next cleanup run.
	DestroyFiles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]error, error)
	ReadFile(ctx context.Context, image models.Image) (io.ReadCloser, int64, error)
}

func Image() Backend {
	imageBackend := config.GetImageBackend()

	var backend Backend
	switch imageBackend {
	case config.FileBackend:
		backend = &FileBackend{}
	case config.S3Backend:
		backend = &S3Backend{}
	}

	return backend
}
