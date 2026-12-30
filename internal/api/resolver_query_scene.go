package api

import (
	"context"
	"errors"
	"strings"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/dataloader"
	"github.com/stashapp/stash-box/internal/models"
	queryhelper "github.com/stashapp/stash-box/internal/service/query"
)

func (r *queryResolver) FindScene(ctx context.Context, id uuid.UUID) (*models.Scene, error) {
	return r.services.Scene().FindByID(ctx, id)
}

func (r *queryResolver) FindScenes(ctx context.Context, ids []uuid.UUID) ([]*models.Scene, error) {
	return loadByIDs(ids, dataloader.For(ctx).SceneByID.LoadAll)
}

func (r *queryResolver) QueryScenes(ctx context.Context, input models.SceneQueryInput) (*models.SceneQuery, error) {
	return &models.SceneQuery{
		Filter: input,
	}, nil
}

func (r *queryResolver) FindScenesBySceneFingerprints(ctx context.Context, sceneFingerprints [][]models.FingerprintQueryInput) ([][]*models.Scene, error) {
	if len(sceneFingerprints) > 40 {
		return nil, errors.New("too many scenes")
	}

	sceneFingerprints = filterMD5FingerprintQueryInputs(sceneFingerprints)
	return r.services.Scene().FindScenesBySceneFingerprints(ctx, sceneFingerprints)
}

type querySceneResolver struct{ *Resolver }

func (r *querySceneResolver) Count(ctx context.Context, obj *models.SceneQuery) (int, error) {
	if obj.SearchResults != nil {
		return obj.SearchResults.Count, nil
	}
	return r.services.Scene().QueryCountForPerformer(ctx, obj.Filter, obj.PerformerID)
}

func (r *querySceneResolver) Scenes(ctx context.Context, obj *models.SceneQuery) ([]models.Scene, error) {
	if obj.SearchResults != nil {
		return obj.SearchResults.Scenes, nil
	}
	return r.services.Scene().QueryForPerformer(ctx, obj.Filter, obj.PerformerID)
}

func (r *queryResolver) QueryExistingScene(ctx context.Context, input models.QueryExistingSceneInput) (*models.QueryExistingSceneResult, error) {
	input.Fingerprints = filterMD5FingerprintInputs(input.Fingerprints)
	return &models.QueryExistingSceneResult{
		Input: input,
	}, nil
}

type queryExistingSceneResolver struct{ *Resolver }

func (r *queryExistingSceneResolver) Edits(ctx context.Context, obj *models.QueryExistingSceneResult) ([]models.Edit, error) {
	return r.services.Edit().FindPendingSceneCreation(ctx, obj.Input)
}

func (r *queryExistingSceneResolver) Scenes(ctx context.Context, obj *models.QueryExistingSceneResult) ([]models.Scene, error) {
	return r.services.Scene().FindExistingScenes(ctx, obj.Input)
}

// Deprecated: Use SearchScenes instead
func (r *queryResolver) SearchScene(ctx context.Context, term string, limit *int) ([]models.Scene, error) {
	result, err := r.searchScenes(ctx, term, limit, nil, nil)
	if err != nil {
		return nil, err
	}
	if result.SearchResults != nil {
		return result.SearchResults.Scenes, nil
	}
	return nil, nil
}

func (r *queryResolver) SearchScenes(ctx context.Context, term string, limit *int, page *int, perPage *int) (*models.SceneQuery, error) {
	return r.searchScenes(ctx, term, limit, page, perPage)
}

func (r *queryResolver) searchScenes(ctx context.Context, term string, limit *int, page *int, perPage *int) (*models.SceneQuery, error) {
	trimmedQuery := strings.TrimSpace(term)
	sceneID, err := uuid.FromString(trimmedQuery)
	if err == nil {
		var scenes []models.Scene
		scene, err := r.services.Scene().FindByID(ctx, sceneID)
		if scene != nil {
			scenes = append(scenes, *scene)
		}
		return &models.SceneQuery{
			SearchResults: &models.SceneSearchResults{
				Scenes: scenes,
				Count:  len(scenes),
			},
		}, err
	}

	p := queryhelper.SearchPagination(limit, page, perPage)

	if strings.HasPrefix(trimmedQuery, "https://") || strings.HasPrefix(trimmedQuery, "http://") {
		scenes, err := r.services.Scene().FindByURL(ctx, trimmedQuery, int(p.Limit))
		return &models.SceneQuery{
			SearchResults: &models.SceneSearchResults{
				Scenes: scenes,
				Count:  len(scenes),
			},
		}, err
	}

	return r.services.Scene().SearchScenesWithCount(ctx, trimmedQuery, int(p.Limit), int(p.Offset))
}
