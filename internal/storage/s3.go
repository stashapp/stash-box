package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"

	"github.com/gofrs/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/models"
)

type S3Backend struct{}

var s3Client = sync.OnceValues(func() (*minio.Client, error) {
	cfg := config.GetS3Config()
	return minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.Secret, ""),
		Secure: true,
	})
})

func (s *S3Backend) WriteFile(ctx context.Context, file []byte, image *models.Image) error {
	client, err := s3Client()
	if err != nil {
		return fmt.Errorf("creating minio client: %w", err)
	}
	cfg := config.GetS3Config()
	if err := uploadS3File(ctx, client, file, cfg.Bucket, image.ID.String(), cfg.UploadHeaders); err != nil {
		return fmt.Errorf("uploading to s3: %w", err)
	}
	return nil
}

func (s *S3Backend) DestroyFile(ctx context.Context, image *models.Image) error {
	client, err := s3Client()
	if err != nil {
		return err
	}
	return client.RemoveObject(ctx, config.GetS3Config().Bucket, shardedKey(image.ID.String()), minio.RemoveObjectOptions{})
}

func (s *S3Backend) DestroyFiles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]error, error) {
	client, err := s3Client()
	if err != nil {
		return nil, err
	}
	return removeS3Files(ctx, client, config.GetS3Config().Bucket, ids)
}

func removeS3Files(ctx context.Context, client *minio.Client, bucket string, ids []uuid.UUID) (map[uuid.UUID]error, error) {
	objects := make([]minio.ObjectInfo, len(ids))
	byKey := make(map[string]uuid.UUID, len(ids))
	for i, id := range ids {
		key := shardedKey(id.String())
		objects[i].Key = key
		byKey[key] = id
	}
	deletions, err := client.RemoveObjectsWithIter(ctx, bucket, slices.Values(objects), minio.RemoveObjectsOptions{})
	if err != nil {
		return nil, err
	}
	// S3 may report failures first or omit keys on an incomplete response.
	results := make(map[uuid.UUID]error, len(ids))
	for deletion := range deletions {
		id, ok := byKey[deletion.ObjectName]
		if !ok {
			if deletion.Err != nil {
				return nil, deletion.Err
			}
			return nil, fmt.Errorf("unexpected S3 deletion key %q", deletion.ObjectName)
		}
		results[id] = deletion.Err
	}
	return results, ctx.Err()
}

func uploadS3File(ctx context.Context, client *minio.Client, file []byte, bucket string, id string, headers map[string]string) error {
	// SVG is not correctly detected so we set it manually if the file is xml
	contentType := http.DetectContentType(file)
	if contentType == "text/xml; charset=utf-8" || contentType == "text/plain; charset=utf-8" {
		contentType = "image/svg+xml"
	}

	path := shardedKey(id)
	_, err := client.PutObject(
		ctx,
		bucket,
		path,
		bytes.NewReader(file),
		int64(len(file)),
		minio.PutObjectOptions{
			ContentType:  contentType,
			UserMetadata: headers,
		},
	)

	return err
}

func (s *S3Backend) ReadFile(ctx context.Context, image models.Image) (io.ReadCloser, int64, error) {
	client, err := s3Client()
	if err != nil {
		return nil, 0, err
	}

	id := image.ID.String()
	path := shardedKey(id)

	object, err := client.GetObject(
		ctx,
		config.GetS3Config().Bucket,
		path,
		minio.GetObjectOptions{},
	)
	if err != nil {
		return nil, 0, err
	}

	stat, err := object.Stat()
	if err != nil {
		_ = object.Close()
		return nil, 0, err
	}

	return object, stat.Size, err
}
