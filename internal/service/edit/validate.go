package edit

import (
	"context"
	"encoding/json"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
	studioservice "github.com/stashapp/stash-box/internal/service/studio"
	"github.com/stashapp/stash-box/pkg/utils"
)

var ErrEditAlreadyApplied = errutil.Public("edit already applied")
var ErrInvalidVoteStatus = errutil.Public("invalid vote status")
var ErrCommentNotFound = errutil.Public("comment not found")
var ErrEditNotFound = errutil.Public("edit not found")
var ErrEntityNotFound = errutil.Public("entity not found")
var ErrEntityDeleted = errutil.Public("entity is deleted")
var ErrInvalidDraft = errutil.Public("invalid draft id")
var ErrInvalidImage = errutil.Public("invalid image id")
var ErrInvalidStudio = errutil.Public("invalid studio id")
var ErrInvalidPerformer = errutil.Public("invalid performer id")
var ErrInvalidTag = errutil.Public("invalid tag id")
var ErrInvalidSite = errutil.Public("invalid url site id")

type editEntity interface {
	IsDeleted() bool
}

func entityLookupError(err error, kind string, id uuid.UUID) error {
	return errutil.ReplaceNotFound(err, errutil.Publicf("%w: %s %s", ErrEntityNotFound, kind, id))
}

func validateEditEntity(entity *editEntity, id uuid.UUID, typeName string) error {
	if entity == nil {
		return errutil.Publicf("%w: %s %s", ErrEntityNotFound, typeName, id.String())
	}
	if (*entity).IsDeleted() {
		return errutil.Publicf("%w: %s %s", ErrEntityDeleted, typeName, id.String())
	}

	return nil
}

func validateEditPresence(edit *models.Edit) error {
	if edit == nil {
		return ErrEditNotFound
	}

	if edit.Applied {
		return ErrEditAlreadyApplied
	}

	return nil
}

func validateEditPrerequisites(edit *models.Edit) error {
	var status models.VoteStatusEnum
	utils.ResolveEnumString(edit.Status, &status)
	if status != models.VoteStatusEnumPending {
		return errutil.Publicf("%w: %s", ErrInvalidVoteStatus, edit.Status)
	}

	return nil
}

func validateSceneEditInput(ctx context.Context, queries *queries.Queries, input models.SceneEditInput, edit *models.Edit, update bool) error {
	if input.Details == nil {
		return nil
	}

	if input.Details.DraftID != nil {
		if err := validateDraftID(ctx, queries, *input.Details.DraftID, edit.ID, update); err != nil {
			return err
		}
	}

	if input.Details.StudioID != nil {
		_, err := queries.FindStudio(ctx, *input.Details.StudioID)
		if err != nil {
			return errutil.Publicf("%w: %s", ErrInvalidStudio, *input.Details.StudioID)
		}
	}
	if len(input.Details.ImageIds) > 0 {
		images, err := queries.FindImagesByIds(ctx, input.Details.ImageIds)
		if err != nil {
			return err
		}
		if len(images) < len(input.Details.ImageIds) {
			return ErrInvalidImage
		}
	}
	if len(input.Details.TagIds) > 0 {
		tags, err := queries.FindTagsByIds(ctx, input.Details.TagIds)
		if err != nil {
			return err
		}
		if len(tags) < len(input.Details.TagIds) {
			return ErrInvalidTag
		}
	}
	if len(input.Details.Performers) > 0 {
		var ids []uuid.UUID
		for _, appearance := range input.Details.Performers {
			ids = append(ids, appearance.PerformerID)
		}
		performers, err := queries.FindPerformersByIds(ctx, ids)
		if err != nil {
			return err
		}
		if len(performers) < len(ids) {
			return ErrInvalidPerformer
		}
	}

	return validateURLs(ctx, queries, input.Details.Urls)
}

func validatePerformerEditInput(ctx context.Context, queries *queries.Queries, input models.PerformerEditInput, edit *models.Edit, update bool) error {
	if input.Details == nil {
		return nil
	}

	if input.Details.DraftID != nil {
		if err := validateDraftID(ctx, queries, *input.Details.DraftID, edit.ID, update); err != nil {
			return err
		}
	}

	if len(input.Details.ImageIds) > 0 {
		images, err := queries.FindImagesByIds(ctx, input.Details.ImageIds)
		if err != nil {
			return err
		}
		if len(images) < len(input.Details.ImageIds) {
			return ErrInvalidImage
		}
	}

	return validateURLs(ctx, queries, input.Details.Urls)
}

func validateDraftID(ctx context.Context, queries *queries.Queries, draftID uuid.UUID, editID uuid.UUID, update bool) error {
	if !update {
		draft, err := queries.FindDraft(ctx, draftID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrInvalidDraft)
		}
		if current := auth.GetCurrentUser(ctx); current == nil || current.ID != draft.UserID {
			return ErrInvalidDraft
		}
	} else {
		edit, err := queries.FindEdit(ctx, editID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		type Data struct {
			New struct {
				DraftID *uuid.UUID `json:"draft_id"`
			} `json:"new_data"`
		}

		var data Data
		err = json.Unmarshal(edit.Data, &data)
		if err != nil {
			return err
		}

		if data.New.DraftID == nil || *data.New.DraftID != draftID {
			return errutil.Publicf("%w: %s", ErrInvalidDraft, draftID)
		}
	}

	return nil
}

func validateStudioEditInput(ctx context.Context, queries *queries.Queries, input models.StudioEditInput) error {
	if input.Details == nil {
		return nil
	}

	studioID := uuid.Nil
	if input.Edit.ID != nil {
		studioID = *input.Edit.ID
	}
	if err := studioservice.ValidateParent(ctx, queries, studioID, input.Details.ParentID); err != nil {
		return err
	}

	if len(input.Details.ImageIds) > 0 {
		images, err := queries.FindImagesByIds(ctx, input.Details.ImageIds)
		if err != nil {
			return err
		}
		if len(images) < len(input.Details.ImageIds) {
			return ErrInvalidImage
		}
	}

	return validateURLs(ctx, queries, input.Details.Urls)
}

func validateURLs(ctx context.Context, queries *queries.Queries, urls []models.URL) error {
	if len(urls) == 0 {
		return nil
	}

	var ids []uuid.UUID
	for _, url := range urls {
		ids = append(ids, url.SiteID)
	}
	sites, err := queries.FindSitesByIds(ctx, ids)
	if err != nil {
		return err
	}

	siteMap := make(map[uuid.UUID]bool, len(sites))
	for _, site := range sites {
		siteMap[site.ID] = true
	}

	for _, id := range ids {
		if !siteMap[id] {
			return ErrInvalidSite
		}
	}

	return nil
}
