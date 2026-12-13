package image

import (
	"context"
	"errors"
	"io/fs"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/image/cache"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/storage"
	"github.com/stashapp/stash-box/pkg/logger"
)

// Reusing a checksum or recropping gives the submitter a fresh grace period
// even when there is no pending edit yet.
func resetRetention(ctx context.Context, q *queries.Queries, img *models.Image) error {
	ids := []uuid.UUID{img.ID}
	if img.OriginalImageID.Valid {
		ids = append(ids, img.OriginalImageID.UUID)
	}
	return q.ResetImageRetention(ctx, ids)
}

// CleanExpiredImages runs daily. Only transitions start the clock, so a
// first scan gives previously untracked images their full grace period.
func (s *Image) CleanExpiredImages(ctx context.Context) error {
	opts := queries.LockExpiredImagesParams{
		HistoricalDays: config.GetImageRetentionHistorical(),
		OriginalDays:   config.GetImageRetentionOriginals(),
		OrphanDays:     config.GetImageRetentionOrphans(),
	}
	marked, err := s.queries.RefreshImageOrphans(ctx, queries.RefreshImageOrphansParams{
		Historical: opts.HistoricalDays >= 0,
		Originals:  opts.OriginalDays >= 0,
		Orphans:    opts.OrphanDays >= 0,
	})
	if err != nil {
		return err
	}
	logger.Infof("Image retention started for %d images", marked)

	for {
		var ids []uuid.UUID
		err := s.withTxn(func(tx *queries.Queries) error {
			var err error
			ids, err = tx.LockExpiredImages(ctx, opts)
			if err != nil || len(ids) == 0 {
				return err
			}
			_, err = tx.DeleteExpiredImages(ctx, ids)
			return err
		})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		opts.AfterID = ids[len(ids)-1]
	}
	return s.cleanImageFiles(ctx)
}

func (s *Image) cleanImageFiles(ctx context.Context) error {
	backend := storage.Image()
	if backend == nil {
		return errors.New("unknown image storage backend")
	}
	var after uuid.UUID
	for {
		ids, err := s.queries.PendingImageFileDeletions(ctx, after)
		if err != nil || len(ids) == 0 {
			return err
		}
		after = ids[len(ids)-1]
		done := make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := removeImageFile(ctx, backend, id); err != nil {
				logger.Errorf("Removing image %s, will retry next run: %v", id, err)
				continue
			}
			done = append(done, id)
		}
		if err := s.queries.CompleteImageFileDeletions(ctx, done); err != nil {
			return err
		}
	}
}

func removeImageFile(ctx context.Context, backend storage.Backend, id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, storageTimeout)
	defer cancel()
	if err := backend.DestroyFile(ctx, &models.Image{ID: id}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if manager := cache.GetCacheManager(); manager != nil {
		return manager.Delete(id)
	}
	return nil
}
