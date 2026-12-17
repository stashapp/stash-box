package studio

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/search"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stashapp/stash-box/internal/service/loadutil"
)

// Studio handles studio-related operations
type Studio struct {
	index   *search.Store
	queries *queries.Queries
	withTxn queries.WithTxnFunc
}

// NewStudio creates a new studio service
func NewStudio(queries *queries.Queries, withTxn queries.WithTxnFunc, index *search.Store) *Studio {
	return &Studio{
		index:   index,
		queries: queries,
		withTxn: withTxn,
	}
}

// WithTxn executes a function within a transaction
func (s *Studio) WithTxn(fn func(*queries.Queries) error) error {
	return s.withTxn(fn)
}

// Queries

func (s *Studio) FindByID(ctx context.Context, id uuid.UUID) (*models.Studio, error) {
	studio, err := s.queries.FindStudio(ctx, id)
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}
	return converter.StudioToModelPtr(studio), nil
}

// Changelog returns studios changed since the (since, afterID) keyset cursor,
// including deleted/merged studios, ordered by (updated_at, id) for pagination.
func (s *Studio) Changelog(ctx context.Context, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	rows, err := s.queries.StudioChangelog(ctx, queries.StudioChangelogParams{
		Since:   since,
		AfterID: afterID,
		Limit:   limit,
	})
	if err != nil {
		return nil, err
	}

	changes := make([]models.EntityChange, len(rows))
	for i, row := range rows {
		changes[i] = models.EntityChange{
			ID:         row.ID,
			UpdatedAt:  row.UpdatedAt,
			Deleted:    row.Deleted,
			RedirectTo: converter.NullUUIDToPtr(row.RedirectTo),
		}
	}
	return changes, nil
}

func (s *Studio) FindByName(ctx context.Context, name string) (*models.Studio, error) {
	studio, err := s.queries.FindStudioByName(ctx, strings.ToUpper(name))
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}
	return converter.StudioToModelPtr(studio), nil
}

func (s *Studio) FindByAlias(ctx context.Context, alias string) (*models.Studio, error) {
	studio, err := s.queries.FindStudioByAlias(ctx, strings.ToUpper(alias))
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}
	return converter.StudioToModelPtr(studio), nil
}

func (s *Studio) FindByParentID(ctx context.Context, parentID uuid.UUID) ([]models.Studio, error) {
	studios, err := s.queries.GetChildStudios(ctx, uuid.NullUUID{UUID: parentID, Valid: !parentID.IsNil()})
	if err != nil {
		return nil, err
	}
	return converter.StudiosToModels(studios), nil
}

func (s *Studio) CountByPerformer(ctx context.Context, performerID uuid.UUID, studioID *uuid.UUID) ([]models.PerformerStudio, error) {
	var result []models.PerformerStudio

	if studioID != nil {
		// Filter to studios in the network (the studio, its parent, and children)
		rows, err := s.queries.GetStudiosByPerformerAndNetwork(ctx, queries.GetStudiosByPerformerAndNetworkParams{
			PerformerID: performerID,
			StudioID:    *studioID,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get studios by performer and network: %w", err)
		}

		for _, row := range rows {
			performerStudio := models.PerformerStudio{
				Studio:     converter.StudioToModelPtr(row.Studio),
				SceneCount: int(row.SceneCount),
			}
			result = append(result, performerStudio)
		}
	} else {
		// Return all studios
		rows, err := s.queries.GetStudiosByPerformer(ctx, performerID)
		if err != nil {
			return nil, fmt.Errorf("failed to get studios by performer: %w", err)
		}

		for _, row := range rows {
			performerStudio := models.PerformerStudio{
				Studio:     converter.StudioToModelPtr(row.Studio),
				SceneCount: int(row.SceneCount),
			}
			result = append(result, performerStudio)
		}
	}

	return result, nil
}

func (s *Studio) GetChildren(ctx context.Context, studioID uuid.UUID) ([]models.Studio, error) {
	children, err := s.queries.GetChildStudios(ctx, uuid.NullUUID{UUID: studioID, Valid: !studioID.IsNil()})
	if err != nil {
		return nil, err
	}
	return converter.StudiosToModels(children), nil
}

func (s *Studio) GetAliases(ctx context.Context, studioID uuid.UUID) ([]string, error) {
	return s.queries.GetStudioAliases(ctx, studioID)
}

func (s *Studio) GetURLs(ctx context.Context, studioID uuid.UUID) ([]models.URL, error) {
	urls, err := s.queries.GetStudioURLs(ctx, studioID)
	if err != nil {
		return nil, err
	}

	var result []models.URL
	for _, url := range urls {
		result = append(result, models.URL{
			URL:    url.Url,
			SiteID: url.SiteID,
		})
	}
	return result, nil
}

// Mutations

func (s *Studio) Create(ctx context.Context, input models.StudioCreateInput) (*models.Studio, error) {
	// Populate a new studio from the input
	newStudio, err := converter.StudioCreateInputToCreateParams(input)
	if err != nil {
		return nil, err
	}

	var studio *models.Studio
	err = s.withTxn(func(tx *queries.Queries) error {
		var err error
		dbStudio, err := tx.CreateStudio(ctx, newStudio)
		if err != nil {
			return err
		}
		studio = converter.StudioToModelPtr(dbStudio)

		// Save the aliases
		if err := createAliases(ctx, tx, studio.ID, input.Aliases); err != nil {
			return err
		}

		// Save the URLs
		if err := createURLs(ctx, tx, studio.ID, input.Urls); err != nil {
			return err
		}

		// Save the images
		return createImages(ctx, tx, studio.ID, input.ImageIds)
	})

	return studio, err
}

func (s *Studio) Update(ctx context.Context, input models.StudioUpdateInput) (*models.Studio, error) {
	var studio *models.Studio
	err := s.withTxn(func(tx *queries.Queries) error {
		// Get the existing studio and modify it
		existingStudio, err := tx.FindStudio(ctx, input.ID)
		if err != nil {
			return err
		}

		// Populate studio from the input
		params := converter.UpdateStudioFromUpdateInput(existingStudio, input)
		dbStudio, err := tx.UpdateStudio(ctx, params)
		if err != nil {
			return err
		}
		studio = converter.StudioToModelPtr(dbStudio)

		// TODO: only do this if provided
		// Save the aliases
		if err := updateAliases(ctx, tx, studio.ID, input.Aliases); err != nil {
			return err
		}

		// Save the URLs
		if err := updateURLs(ctx, tx, studio.ID, input.Urls); err != nil {
			return err
		}

		// Save the images
		return updateImages(ctx, tx, studio.ID, input.ImageIds)
	})

	return studio, err
}

func (s *Studio) Delete(ctx context.Context, id uuid.UUID) error {
	return s.withTxn(func(tx *queries.Queries) error {
		// references have on delete cascade, so shouldn't be necessary
		// to remove them explicitly
		return tx.DeleteStudio(ctx, id)
	})
}

func (s *Studio) Favorite(ctx context.Context, id uuid.UUID, favorite bool) error {
	currentUser := auth.GetCurrentUser(ctx)
	return s.withTxn(func(tx *queries.Queries) error {
		studio, err := tx.FindStudio(ctx, id)
		if err != nil {
			return err
		}
		if studio.Deleted {
			return fmt.Errorf("studio is deleted, unable to make favorite")
		}

		if favorite {
			return tx.CreateStudioFavorite(ctx, queries.CreateStudioFavoriteParams{
				StudioID: studio.ID,
				UserID:   currentUser.ID,
			})
		}
		return tx.DeleteStudioFavorite(ctx, queries.DeleteStudioFavoriteParams{
			StudioID: studio.ID,
			UserID:   currentUser.ID,
		})
	})
}

func (s *Studio) Search(ctx context.Context, term string, limit int) ([]models.Studio, error) {
	result, err := s.index.Search(ctx, search.Studio, term, limit, 0, nil)
	if err != nil {
		return nil, err
	}
	ids := result.IDs
	// Load full studios
	studioPtrs, errs := s.LoadIds(ctx, ids)
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	studios := make([]models.Studio, 0, len(studioPtrs))
	for _, studio := range studioPtrs {
		if studio != nil {
			studios = append(studios, *studio)
		}
	}

	return studios, nil
}

func createAliases(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, aliases []string) error {
	var params []queries.CreateStudioAliasesParams
	for _, alias := range aliases {
		params = append(params, queries.CreateStudioAliasesParams{
			StudioID: studioID,
			Alias:    alias,
		})
	}
	_, err := tx.CreateStudioAliases(ctx, params)
	return err
}

func updateAliases(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, aliases []string) error {
	if err := tx.DeleteStudioAliases(ctx, studioID); err != nil {
		return err
	}
	return createAliases(ctx, tx, studioID, aliases)
}

func createURLs(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, urls []models.URL) error {
	var params []queries.CreateStudioURLsParams
	for _, url := range urls {
		params = append(params, queries.CreateStudioURLsParams{
			StudioID: studioID,
			Url:      url.URL,
			SiteID:   url.SiteID,
		})
	}
	_, err := tx.CreateStudioURLs(ctx, params)
	return err
}

func updateURLs(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, urls []models.URL) error {
	if err := tx.DeleteStudioURLs(ctx, studioID); err != nil {
		return err
	}
	return createURLs(ctx, tx, studioID, urls)
}

func createImages(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, images []uuid.UUID) error {
	var params []queries.CreateStudioImagesParams
	for _, image := range images {
		params = append(params, queries.CreateStudioImagesParams{
			StudioID: studioID,
			ImageID:  image,
		})
	}

	_, err := tx.CreateStudioImages(ctx, params)
	return err
}

func updateImages(ctx context.Context, tx *queries.Queries, studioID uuid.UUID, images []uuid.UUID) error {
	if err := tx.DeleteStudioImages(ctx, studioID); err != nil {
		return err
	}
	return createImages(ctx, tx, studioID, images)
}

// Dataloader methods

func (s *Studio) LoadIds(ctx context.Context, ids []uuid.UUID) ([]*models.Studio, []error) {
	return loadutil.One(ids,
		func(ids []uuid.UUID) ([]queries.Studio, error) { return s.queries.GetStudios(ctx, ids) },
		func(studio queries.Studio) uuid.UUID { return studio.ID },
		converter.StudioToModelPtr,
	)
}

// Dataloader for urls for multiple scenes
func (s *Studio) LoadURLs(ctx context.Context, ids []uuid.UUID) ([][]models.URL, []error) {
	return loadutil.Many(ids,
		func(ids []uuid.UUID) ([]queries.StudioUrl, error) { return s.queries.FindStudioUrlsByIds(ctx, ids) },
		func(url queries.StudioUrl) uuid.UUID { return url.StudioID },
		func(url queries.StudioUrl) models.URL {
			return models.URL{
				URL:    url.Url,
				SiteID: url.SiteID,
			}
		},
	)

}

func (s *Studio) LoadAliases(ctx context.Context, ids []uuid.UUID) ([][]string, []error) {
	return loadutil.Many(ids,
		func(ids []uuid.UUID) ([]queries.StudioAlias, error) {
			return s.queries.FindStudioAliasesByIds(ctx, ids)
		},
		func(alias queries.StudioAlias) uuid.UUID { return alias.StudioID },
		func(alias queries.StudioAlias) string { return alias.Alias },
	)

}

func (s *Studio) LoadIsFavorite(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]bool, []error) {
	return loadutil.One(ids,
		func(ids []uuid.UUID) ([]queries.FindStudioFavoritesByIdsRow, error) {
			return s.queries.FindStudioFavoritesByIds(ctx, queries.FindStudioFavoritesByIdsParams{StudioIds: ids, UserID: userID})
		},
		func(favorite queries.FindStudioFavoritesByIdsRow) uuid.UUID { return favorite.StudioID },
		func(favorite queries.FindStudioFavoritesByIdsRow) bool { return favorite.IsFavorite },
	)

}
