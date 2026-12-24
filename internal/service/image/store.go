package image

import (
	"bytes"
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"time"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/imagetype"
	"github.com/stashapp/stash-box/internal/storage"
	"github.com/stashapp/stash-box/pkg/logger"
)

type storeParams struct {
	url            *string
	types          []models.ImageTypeEnum
	date           *string
	inheritedTypes imagetype.AssignedTypes
	originalID     uuid.NullUUID
	originalFile   []byte
}

const storageTimeout = time.Minute

// A new file is written under its final UUID before the transaction. Only the
// row that wins the checksum constraint can make that UUID visible.
type stagedFile struct {
	image *models.Image
	data  []byte // nil for an existing row
}

func (s *Image) prepareFile(ctx context.Context, data []byte, validateUpload bool) (stagedFile, error) {
	sum := md5.Sum(data)
	checksum := hex.EncodeToString(sum[:])
	row, err := s.queries.ReuseImageByChecksum(ctx, checksum)
	if err == nil {
		return stagedFile{image: converter.ImageToModelPtr(queries.Image(row))}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return stagedFile{}, err
	}
	id, err := newImageID()
	if err != nil {
		return stagedFile{}, err
	}
	w, h, err := imageDimensions(data, validateUpload)
	if err != nil {
		return stagedFile{}, err
	}
	return stagedFile{image: &models.Image{ID: id, Checksum: checksum, Width: w, Height: h}, data: data}, nil
}

func (f stagedFile) insert(ctx context.Context, tx *queries.Queries) (*models.Image, error) {
	if f.data == nil {
		return f.image, nil
	}
	img := f.image
	for {
		row, err := tx.InsertImageFile(ctx, queries.InsertImageFileParams{
			ID: img.ID, Checksum: img.Checksum, Width: img.Width, Height: img.Height,
		})
		if err == nil {
			return converter.ImageToModelPtr(row), nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// If cleanup removed the checksum winner before we could lock it,
		// retry the insert with the file we already staged.
		match, err := tx.ReuseImageByChecksum(ctx, img.Checksum)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return converter.ImageToModelPtr(queries.Image(match)), nil
	}
}

func (s *Image) storeFile(ctx context.Context, file []byte, p storeParams) (*models.Image, error) {
	if int64(len(file)) > maxUploadBytes {
		return nil, errUploadTooBig
	}
	// Rounding at the edges can turn a requested crop into an untouched upload.
	if bytes.Equal(file, p.originalFile) {
		p.originalFile = nil
	}
	output, err := s.prepareFile(ctx, file, p.originalFile == nil && !p.originalID.Valid)
	if err != nil {
		return nil, err
	}
	if output.data == nil {
		return output.image, nil
	}
	if err := imagetype.ValidateImageAssignment(ctx, s.queries, output.image.ID, p.types, p.date, p.inheritedTypes); err != nil {
		return nil, err
	}

	var original stagedFile
	if p.originalFile != nil && config.GetImageRetentionOriginals() != 0 {
		original, err = s.prepareFile(ctx, p.originalFile, false)
		if err != nil {
			return nil, err
		}
	}

	// Files stay in this set until we know the database references them.
	pending := make(map[uuid.UUID]*models.Image)
	defer func() {
		if len(pending) == 0 {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageTimeout)
		defer cancel()
		for _, img := range pending {
			if err := storage.Image().DestroyFile(cleanup, img); err != nil && !errors.Is(err, fs.ErrNotExist) {
				logger.Errorf("Removing staged image %s: %v", img.ID, err)
			}
		}
	}()
	writeCtx, cancel := context.WithTimeout(ctx, storageTimeout)
	defer cancel()
	for _, f := range []stagedFile{output, original} {
		if f.data == nil {
			continue
		}
		pending[f.image.ID] = f.image
		if err := storage.Image().WriteFile(writeCtx, f.data, f.image); err != nil {
			return nil, err
		}
	}

	var result *models.Image
	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		var insertErr error
		result, insertErr = p.insert(ctx, tx, output, original)
		if insertErr != nil {
			return insertErr
		}
		// A recrop references its source by ID, bypassing checksum reuse.
		if result.ID == output.image.ID && p.originalID.Valid {
			return tx.ResetImageRetention(ctx, []uuid.UUID{p.originalID.UUID})
		}
		return nil
	})
	if err == nil {
		delete(pending, result.ID)
		delete(pending, result.OriginalImageID.UUID)
		return result, nil
	}
	if result != nil && result.ID == output.image.ID {
		if checkErr := s.checkCommit(ctx, result.ID, pending); checkErr != nil {
			// A file with an unknown commit outcome must be preserved.
			clear(pending)
			return nil, errors.Join(err, checkErr)
		}
	}
	return nil, err
}

func (p storeParams) insert(ctx context.Context, tx *queries.Queries, output, original stagedFile) (*models.Image, error) {
	if err := tx.LockImageWrite(ctx, output.image.ID); err != nil {
		return nil, err
	}
	img, err := output.insert(ctx, tx)
	if err != nil || img.ID != output.image.ID {
		// A competing upload won the checksum. Keep its metadata and source.
		return img, err
	}
	if err := imagetype.SetImageAssignments(ctx, tx, img.ID, p.types); err != nil {
		return nil, err
	}
	if original.image != nil {
		source, err := original.insert(ctx, tx)
		if err != nil {
			return nil, err
		}
		p.originalID = source.OriginalImageID
		if !p.originalID.Valid {
			p.originalID = uuid.NullUUID{UUID: source.ID, Valid: true}
		}
	}
	if !p.originalID.Valid && p.url == nil && p.date == nil && len(p.types) == 0 {
		return img, nil
	}
	row, err := tx.SetImageFileMetadata(ctx, queries.SetImageFileMetadataParams{
		ID: img.ID, Url: p.url, Date: p.date, OriginalImageID: p.originalID,
		CategorizedAt: categorizationTime(p.types, p.date),
		CategorizedBy: categorizationActor(ctx, p.types, p.date),
	})
	if err != nil {
		return nil, err
	}
	return converter.ImageToModelPtr(row), nil
}

// A lost COMMIT response can arrive while PostgreSQL is still committing.
// Wait for this upload and check both rows, since an original can be shared.
func (s *Image) checkCommit(ctx context.Context, id uuid.UUID, pending map[uuid.UUID]*models.Image) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return s.withTxn(ctx, func(tx *queries.Queries) error {
		if err := tx.LockImageWrite(ctx, id); err != nil {
			return err
		}
		rows, err := tx.FindImagesByIds(ctx, slices.Collect(maps.Keys(pending)))
		if err != nil {
			return err
		}
		for _, row := range rows {
			delete(pending, row.ID)
		}
		return nil
	})
}
