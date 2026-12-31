package api

import (
	"context"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/dataloader"
	"github.com/stashapp/stash-box/internal/models"
	queryhelper "github.com/stashapp/stash-box/internal/service/query"
)

func (r *queryResolver) FindStudio(ctx context.Context, id *uuid.UUID, name *string) (*models.Studio, error) {
	if id != nil {
		return r.services.Studio().FindByID(ctx, *id)
	} else if name != nil {
		return r.services.Studio().FindByName(ctx, *name)
	}

	return nil, nil
}

func (r *queryResolver) FindStudios(ctx context.Context, ids []uuid.UUID) ([]*models.Studio, error) {
	return loadByIDs(ids, dataloader.For(ctx).StudioByID.LoadAll)
}

func (r *queryResolver) QueryStudios(ctx context.Context, input models.StudioQueryInput) (*models.QueryStudiosResultType, error) {
	return r.services.Studio().Query(ctx, input)
}

func (r *queryResolver) SearchStudio(ctx context.Context, term string, limit *int) ([]models.Studio, error) {
	searchLimit, err := queryhelper.SearchLimit(limit)
	if err != nil {
		return nil, err
	}

	s := r.services.Studio()

	id := parseUUID(term)
	if !id.IsNil() {
		var studios []models.Studio
		studio, err := s.FindByID(ctx, id)
		if studio != nil {
			studios = append(studios, *studio)
		}
		return studios, err
	}

	return s.Search(ctx, term, searchLimit)
}
