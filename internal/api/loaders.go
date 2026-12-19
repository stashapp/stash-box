package api

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/dataloader"
	"github.com/stashapp/stash-box/internal/models"
)

func tagList(ctx context.Context, tagIDs []uuid.UUID) ([]models.Tag, error) {
	if len(tagIDs) == 0 {
		return nil, nil
	}

	ret, errors := dataloader.For(ctx).TagByID.LoadAll(tagIDs)
	for _, err := range errors {
		if err != nil {
			return nil, err
		}
	}

	var tags []models.Tag
	for _, tag := range ret {
		if tag != nil {
			tags = append(tags, *tag)
		}
	}

	return tags, nil
}

func imageList(ctx context.Context, imageIDs []uuid.UUID) ([]models.Image, error) {
	if len(imageIDs) == 0 {
		return nil, nil
	}

	res, errors := dataloader.For(ctx).ImageByID.LoadAll(imageIDs)
	for _, err := range errors {
		if err != nil {
			return nil, err
		}
	}
	var images []models.Image
	for _, image := range res {
		if image != nil {
			images = append(images, *image)
		}
	}
	return images, nil
}

// maxBulkFindIDs is the maximum number of ids accepted by the bulk find queries.
const maxBulkFindIDs = 100

func validateBulkFindIDs(ids []uuid.UUID) error {
	if len(ids) > maxBulkFindIDs {
		return fmt.Errorf("too many ids: %d, maximum is %d", len(ids), maxBulkFindIDs)
	}
	return nil
}

// loadByIDs resolves a list of ids using a dataloader, returning the results in
// the same order as the ids, with nil in the place of any id that was not found.
func loadByIDs[T any](ids []uuid.UUID, loadAll func([]uuid.UUID) ([]*T, []error)) ([]*T, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := validateBulkFindIDs(ids); err != nil {
		return nil, err
	}

	res, errors := loadAll(ids)
	for _, err := range errors {
		if err != nil {
			return nil, err
		}
	}

	return res, nil
}
