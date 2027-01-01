package edit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stashapp/stash-box/internal/service/loadutil"
	"github.com/stashapp/stash-box/pkg/logger"
	"github.com/stashapp/stash-box/pkg/utils"
)

var ErrUnauthorizedUpdate = errutil.Public("only the creator can update edits")
var ErrUpdateClosedEdit = errutil.Public("only pending edits can be updated")
var ErrClosedEdit = errutil.Public("votes can only be cast on pending edits")
var ErrUnauthorizedBot = errutil.Public("you do not have permission to submit bot edits")
var ErrUpdateLimit = errutil.Public("edit update limit reached")
var ErrSceneDraftRequired = errutil.Public("scenes have to be submitted through drafts")
var ErrPendingEdit = errutil.Public("cannot delete pending edit - only closed edits can be deleted")
var ErrAmendPendingEdit = errutil.Public("cannot amend pending edit - only closed edits can be amended")
var ErrNoChangesToAmend = errutil.Public("must specify at least one field or item to remove")
var ErrAmendEmptyResult = errutil.Public("cannot remove all fields - edit must retain some content")
var ErrHidePrimaryComment = errutil.Public("cannot hide the edit's primary comment")

func destroySubmittedDraft(ctx context.Context, tx *queries.Queries, draftID uuid.UUID, userID uuid.UUID) error {
	draft, err := tx.FindDraft(ctx, draftID)
	if err != nil {
		return errutil.IgnoreNotFound(err)
	}

	if draft.UserID != userID {
		return ErrInvalidDraft
	}

	return tx.DeleteDraft(ctx, draftID)
}

// Edit handles edit-related operations
type Edit struct {
	queries *queries.Queries
	withTxn queries.WithTxnFunc
}

// NewEdit creates a new edit service
func NewEdit(queries *queries.Queries, withTxn queries.WithTxnFunc) *Edit {
	return &Edit{
		queries: queries,
		withTxn: withTxn,
	}
}

func (s *Edit) FindByID(ctx context.Context, id uuid.UUID) (*models.Edit, error) {
	edit, err := s.queries.FindEdit(ctx, id)
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}
	return converter.EditToModelPtr(edit), nil
}

func (s *Edit) GetComments(ctx context.Context, editID uuid.UUID) ([]models.EditComment, error) {
	comments, err := s.queries.GetEditComments(ctx, editID)
	if err != nil {
		return nil, err
	}

	result := converter.EditCommentsToModels(comments)

	// Hidden comments are only visible to moderators and the comment's author
	if err := auth.ValidateRole(ctx, models.RoleEnumModerate); err != nil {
		currentUser := auth.GetCurrentUser(ctx)
		result = slices.DeleteFunc(result, func(c models.EditComment) bool {
			isOwner := currentUser != nil && c.UserID.Valid && c.UserID.UUID == currentUser.ID
			return c.IsHidden && !isOwner
		})
	}

	return result, nil
}

func (s *Edit) GetVotes(ctx context.Context, editID uuid.UUID) ([]models.EditVote, error) {
	votes, err := s.queries.GetEditVotes(ctx, editID)
	if err != nil {
		return nil, err
	}
	return converter.EditVotesToModels(votes), nil
}

// LoadVotesByEditIDs returns votes grouped in the same order as the supplied edit IDs.
func (s *Edit) LoadVotesByEditIDs(ctx context.Context, ids []uuid.UUID) ([][]models.EditVote, []error) {
	return loadutil.Many(ids,
		func(ids []uuid.UUID) ([]queries.EditVote, error) { return s.queries.GetEditVotesByEditIDs(ctx, ids) },
		func(vote queries.EditVote) uuid.UUID { return vote.EditID },
		converter.EditVoteToModel,
	)
}

func (s *Edit) Delete(ctx context.Context, id uuid.UUID) (bool, error) {
	err := s.queries.DeleteEdit(ctx, id)
	if err != nil {
		return false, err
	}
	return true, nil
}

// DeleteWithAudit deletes a closed edit and creates an audit record
func (s *Edit) DeleteWithAudit(ctx context.Context, input models.DeleteEditInput) error {
	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return fmt.Errorf("no authenticated user found")
	}

	return s.withTxn(ctx, func(tx *queries.Queries) error {
		// Fetch the edit to verify it exists and is closed
		dbEdit, err := tx.FindEdit(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		// Verify edit is closed
		if dbEdit.ClosedAt == nil {
			return ErrPendingEdit
		}

		// Only create audit log if retention is enabled (> 0 days)
		retentionDays := config.GetModAuditRetentionDays()
		if retentionDays > 0 {
			auditData := struct {
				queries.Edit
				Data      json.RawMessage `json:"data"`
				DeletedBy uuid.UUID       `json:"deleted_by"`
				DeletedAt time.Time       `json:"deleted_at"`
			}{
				Edit:      dbEdit,
				Data:      dbEdit.Data,
				DeletedBy: currentUser.ID,
				DeletedAt: time.Now(),
			}

			// Marshal audit data to JSON
			auditDataJSON, err := json.Marshal(auditData)
			if err != nil {
				return fmt.Errorf("failed to marshal audit data: %w", err)
			}

			// Create mod_audit record
			auditID, err := uuid.NewV7()
			if err != nil {
				return fmt.Errorf("failed to generate audit ID: %w", err)
			}

			_, err = tx.CreateModAudit(ctx, queries.CreateModAuditParams{
				ID:         auditID,
				Action:     queries.ModAuditActionEDITDELETE,
				UserID:     uuid.NullUUID{UUID: currentUser.ID, Valid: true},
				TargetID:   dbEdit.ID,
				TargetType: "EDIT",
				Data:       auditDataJSON,
				Reason:     &input.Reason,
			})
			if err != nil {
				return fmt.Errorf("failed to create audit record: %w", err)
			}
		}

		if err := tx.DeleteNotificationsByEditComments(ctx, input.ID); err != nil {
			return fmt.Errorf("failed to delete comment notifications for edit: %w", err)
		}

		if err := tx.DeleteNotificationsByTargetID(ctx, input.ID); err != nil {
			return fmt.Errorf("failed to delete notifications for edit: %w", err)
		}

		// Delete the edit (cascades to comments and votes)
		if err := tx.DeleteEdit(ctx, input.ID); err != nil {
			return fmt.Errorf("failed to delete edit: %w", err)
		}

		return nil
	})
}

// AmendEdit amends a closed edit by removing specified fields/items from the edit data
func (s *Edit) AmendEdit(ctx context.Context, input models.AmendEditInput) (*models.Edit, error) {
	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return nil, fmt.Errorf("no authenticated user found")
	}

	if len(input.RemoveFields) == 0 && len(input.RemoveAddedItems) == 0 && len(input.RemoveRemovedItems) == 0 {
		return nil, ErrNoChangesToAmend
	}

	var updatedEdit *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		dbEdit, err := tx.FindEdit(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		if dbEdit.ClosedAt == nil {
			return ErrAmendPendingEdit
		}

		var editData map[string]any
		if err := json.Unmarshal(dbEdit.Data, &editData); err != nil {
			return fmt.Errorf("failed to parse edit data: %w", err)
		}

		newData, _ := editData["new_data"].(map[string]any)
		oldData, _ := editData["old_data"].(map[string]any)
		removedData := make(map[string]any)

		// Remove scalar fields
		for _, field := range input.RemoveFields {
			if val, exists := newData[field]; exists {
				removedData[field] = val
				delete(newData, field)
			}
			delete(oldData, field)
		}

		// Remove array items
		for _, removal := range input.RemoveAddedItems {
			removeArrayItems(newData, "added_"+removal.Field, removal.Indices, removedData)
		}
		for _, removal := range input.RemoveRemovedItems {
			removeArrayItems(newData, "removed_"+removal.Field, removal.Indices, removedData)
		}

		if len(newData) == 0 {
			return ErrAmendEmptyResult
		}

		updatedData, err := json.Marshal(editData)
		if err != nil {
			return fmt.Errorf("failed to marshal updated edit data: %w", err)
		}

		if config.GetModAuditRetentionDays() > 0 {
			if err := s.createAmendAudit(ctx, tx, dbEdit.ID, currentUser.ID, input.Reason, removedData); err != nil {
				return err
			}
		}

		dbEdit, err = tx.UpdateEditData(ctx, queries.UpdateEditDataParams{
			ID:   input.ID,
			Data: updatedData,
		})
		if err != nil {
			return fmt.Errorf("failed to update edit data: %w", err)
		}

		updatedEdit = converter.EditToModelPtr(dbEdit)
		return nil
	})

	return updatedEdit, err
}

func (s *Edit) createAmendAudit(ctx context.Context, tx *queries.Queries, editID, userID uuid.UUID, reason string, removedData map[string]any) error {
	removedDataJSON, err := json.Marshal(removedData)
	if err != nil {
		return fmt.Errorf("failed to marshal removed data: %w", err)
	}

	auditDataJSON, err := json.Marshal(models.EditAmendmentAuditData{
		EditID:      editID,
		AmendedBy:   userID,
		AmendedAt:   time.Now(),
		RemovedData: removedDataJSON,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal audit data: %w", err)
	}

	auditID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("failed to generate audit ID: %w", err)
	}

	_, err = tx.CreateModAudit(ctx, queries.CreateModAuditParams{
		ID:         auditID,
		Action:     queries.ModAuditActionEDITAMENDMENT,
		UserID:     uuid.NullUUID{UUID: userID, Valid: true},
		TargetID:   editID,
		TargetType: "EDIT",
		Data:       auditDataJSON,
		Reason:     &reason,
	})
	if err != nil {
		return fmt.Errorf("failed to create audit record: %w", err)
	}
	return nil
}

// UpdateComment lets a moderator replace a comment's text, preserving the
// original in the moderation audit log.
func (s *Edit) UpdateComment(ctx context.Context, input models.UpdateEditCommentInput) (*models.EditComment, error) {
	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return nil, fmt.Errorf("no authenticated user found")
	}

	var updated *models.EditComment
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		comment, err := tx.FindEditComment(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrCommentNotFound)
		}

		if config.GetModAuditRetentionDays() > 0 {
			auditData, err := json.Marshal(models.EditCommentUpdateAuditData{
				CommentID:    comment.ID,
				EditID:       comment.EditID,
				UpdatedBy:    currentUser.ID,
				UpdatedAt:    time.Now(),
				PreviousText: comment.Text,
			})
			if err != nil {
				return fmt.Errorf("failed to marshal audit data: %w", err)
			}
			if err := s.createCommentAudit(ctx, tx, queries.ModAuditActionEDITCOMMENTUPDATE, comment.ID, currentUser.ID, input.Reason, auditData); err != nil {
				return err
			}
		}

		dbComment, err := tx.UpdateEditCommentText(ctx, queries.UpdateEditCommentTextParams{
			ID:   input.ID,
			Text: input.Comment,
		})
		if err != nil {
			return fmt.Errorf("failed to update comment: %w", err)
		}

		updated = converter.EditCommentToModelPtr(dbComment)
		return nil
	})

	return updated, err
}

// HideComment lets a moderator hide or unhide a comment from public view.
func (s *Edit) HideComment(ctx context.Context, input models.HideEditCommentInput) (*models.EditComment, error) {
	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return nil, fmt.Errorf("no authenticated user found")
	}

	var updated *models.EditComment
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		comment, err := tx.FindEditComment(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrCommentNotFound)
		}

		// The primary (submission) comment holds the edit's description and can't be hidden
		primaryID, err := tx.GetPrimaryEditCommentID(ctx, comment.EditID)
		if err != nil {
			return fmt.Errorf("failed to find primary comment: %w", err)
		}
		if primaryID == comment.ID {
			return ErrHidePrimaryComment
		}

		if config.GetModAuditRetentionDays() > 0 {
			auditData, err := json.Marshal(models.EditCommentHideAuditData{
				CommentID: comment.ID,
				EditID:    comment.EditID,
				ChangedBy: currentUser.ID,
				ChangedAt: time.Now(),
				Hidden:    input.Hidden,
			})
			if err != nil {
				return fmt.Errorf("failed to marshal audit data: %w", err)
			}
			if err := s.createCommentAudit(ctx, tx, queries.ModAuditActionEDITCOMMENTHIDE, comment.ID, currentUser.ID, input.Reason, auditData); err != nil {
				return err
			}
		}

		dbComment, err := tx.SetEditCommentHidden(ctx, queries.SetEditCommentHiddenParams{
			ID:       input.ID,
			IsHidden: input.Hidden,
		})
		if err != nil {
			return fmt.Errorf("failed to update comment: %w", err)
		}

		updated = converter.EditCommentToModelPtr(dbComment)
		return nil
	})

	return updated, err
}

func (s *Edit) createCommentAudit(ctx context.Context, tx *queries.Queries, action queries.ModAuditAction, commentID, userID uuid.UUID, reason *string, auditData []byte) error {
	auditID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("failed to generate audit ID: %w", err)
	}

	_, err = tx.CreateModAudit(ctx, queries.CreateModAuditParams{
		ID:         auditID,
		Action:     action,
		UserID:     uuid.NullUUID{UUID: userID, Valid: true},
		TargetID:   commentID,
		TargetType: "EDIT_COMMENT",
		Data:       auditData,
		Reason:     reason,
	})
	if err != nil {
		return fmt.Errorf("failed to create audit record: %w", err)
	}
	return nil
}

func removeArrayItems(data map[string]any, field string, indices []int, removed map[string]any) {
	arr, ok := data[field].([]any)
	if !ok {
		return
	}

	// Collect removed items
	var removedItems []any
	for _, idx := range indices {
		if idx >= 0 && idx < len(arr) {
			removedItems = append(removedItems, arr[idx])
		}
	}
	if len(removedItems) > 0 {
		removed[field] = removedItems
	}

	// Sort descending and remove
	slices.SortFunc(indices, func(a, b int) int { return b - a })
	for _, idx := range indices {
		if idx >= 0 && idx < len(arr) {
			arr = slices.Delete(arr, idx, idx+1)
		}
	}

	if len(arr) == 0 {
		delete(data, field)
	} else {
		data[field] = arr
	}
}

func (s *Edit) GetEditTarget(ctx context.Context, id uuid.UUID) (models.EditTarget, error) {
	res, err := s.queries.GetEditTargetID(ctx, id)
	if err != nil {
		return nil, err
	}

	if res.ID.IsNil() {
		return nil, fmt.Errorf("target id not found")
	}

	switch res.TargetType {
	case models.TargetTypeEnumTag.String():
		tag, err := s.queries.FindTag(ctx, res.ID)
		if err != nil {
			return nil, errutil.ReplaceNotFound(err, ErrEntityNotFound)
		}
		return converter.TagToModelPtr(tag), nil
	case models.TargetTypeEnumPerformer.String():
		performer, err := s.queries.FindPerformer(ctx, res.ID)
		if err != nil {
			return nil, errutil.ReplaceNotFound(err, ErrEntityNotFound)
		}
		return converter.PerformerToModelPtr(performer), nil
	case models.TargetTypeEnumStudio.String():
		studio, err := s.queries.FindStudio(ctx, res.ID)
		if err != nil {
			return nil, errutil.ReplaceNotFound(err, ErrEntityNotFound)
		}
		return converter.StudioToModelPtr(studio), nil
	case models.TargetTypeEnumScene.String():
		scene, err := s.queries.FindScene(ctx, res.ID)
		if err != nil {
			return nil, errutil.ReplaceNotFound(err, ErrEntityNotFound)
		}
		return converter.SceneToModelPtr(scene), nil
	default:
		return nil, errors.New("not implemented")
	}
}

func (s *Edit) GetMergeSources(ctx context.Context, mergeIDs []uuid.UUID, targetType string) ([]models.EditTarget, error) {
	mergeSources := []models.EditTarget{}
	switch targetType {
	case models.TargetTypeEnumTag.String():
		tags, err := s.queries.FindTagsByIds(ctx, mergeIDs)
		if err != nil {
			return nil, err
		}
		for _, tag := range tags {
			mergeSources = append(mergeSources, converter.TagToModelPtr(tag))
		}
	case models.TargetTypeEnumPerformer.String():
		performers, err := s.queries.FindPerformersByIds(ctx, mergeIDs)
		if err != nil {
			return nil, err
		}
		for _, performer := range performers {
			mergeSources = append(mergeSources, converter.PerformerToModelPtr(performer))
		}
	case models.TargetTypeEnumStudio.String():
		studios, err := s.queries.GetStudios(ctx, mergeIDs)
		if err != nil {
			return nil, err
		}
		for _, studio := range studios {
			mergeSources = append(mergeSources, converter.StudioToModelPtr(studio))
		}
	case models.TargetTypeEnumScene.String():
		scenes, err := s.queries.GetScenes(ctx, mergeIDs)
		if err != nil {
			return nil, err
		}
		for _, scene := range scenes {
			mergeSources = append(mergeSources, converter.SceneToModelPtr(scene))
		}
	default:
		return nil, errors.New("not implemented")
	}

	return mergeSources, nil
}

func (s *Edit) GetMergedURLs(ctx context.Context, id uuid.UUID) ([]models.URL, error) {
	res, err := s.queries.GetMergedURLsForEdit(ctx, id)
	if err != nil {
		return nil, err
	}

	var urls []models.URL
	for _, url := range res {
		u := models.URL{URL: url.Url, SiteID: url.SiteID}
		urls = append(urls, u)
	}
	return urls, nil
}

func (s *Edit) GetMergedImages(ctx context.Context, id uuid.UUID) ([]models.Image, error) {
	res, err := s.queries.GetImagesForEdit(ctx, id)
	if err != nil {
		return nil, err
	}

	return converter.ImagesToModels(res), nil
}

func (s *Edit) GetMergedPerformerAliases(ctx context.Context, id uuid.UUID) ([]string, error) {
	return s.queries.GetEditPerformerAliases(ctx, id)
}

func (s *Edit) GetMergedTagAliases(ctx context.Context, id uuid.UUID) ([]string, error) {
	return s.queries.GetMergedTagAliasesForEdit(ctx, id)
}

func (s *Edit) GetMergedStudioAliases(ctx context.Context, id uuid.UUID) ([]string, error) {
	return s.queries.GetMergedStudioAliasesForEdit(ctx, id)
}

func (s *Edit) GetMergedPerformerTattoos(ctx context.Context, id uuid.UUID) ([]models.BodyModification, error) {
	res, err := s.queries.GetEditPerformerTattoos(ctx, id)
	if err != nil {
		return nil, err
	}

	var mods []models.BodyModification
	for _, mod := range res {
		location := ""
		if mod.Location != nil {
			location = *mod.Location
		}
		bodyMod := models.BodyModification{
			Location:    location,
			Description: mod.Description,
		}
		mods = append(mods, bodyMod)
	}
	return mods, err
}

func (s *Edit) GetMergedPerformerPiercings(ctx context.Context, id uuid.UUID) ([]models.BodyModification, error) {
	res, err := s.queries.GetEditPerformerPiercings(ctx, id)
	if err != nil {
		return nil, err
	}

	var mods []models.BodyModification
	for _, mod := range res {
		location := ""
		if mod.Location != nil {
			location = *mod.Location
		}
		bodyMod := models.BodyModification{
			Location:    location,
			Description: mod.Description,
		}
		mods = append(mods, bodyMod)
	}
	return mods, err
}

func (s *Edit) GetMergedTags(ctx context.Context, id uuid.UUID) ([]models.Tag, error) {
	tags, err := s.queries.GetMergedTagsForEdit(ctx, id)
	if err != nil {
		return nil, err
	}
	return converter.TagsToModels(tags), nil
}

func (s *Edit) GetMergedPerformers(ctx context.Context, id uuid.UUID) ([]models.PerformerAppearance, error) {
	performers, err := s.queries.GetMergedPerformersForEdit(ctx, id)
	if err != nil {
		return nil, err
	}

	var result []models.PerformerAppearance
	for _, performer := range performers {
		convertedPerformer := converter.PerformerToModelPtr(performer.Performer)

		result = append(result, models.PerformerAppearance{
			Performer: convertedPerformer,
			As:        performer.As,
		})
	}
	return result, nil
}

func (s *Edit) FindByPerformerID(ctx context.Context, performerID uuid.UUID) ([]models.Edit, error) {
	edits, err := s.queries.GetEditsByPerformer(ctx, performerID)
	if err != nil {
		return nil, err
	}

	var modelEdits []models.Edit
	for _, edit := range edits {
		modelEdits = append(modelEdits, converter.EditToModel(edit))
	}

	return modelEdits, nil
}

func (s *Edit) FindByStudioID(ctx context.Context, studioID uuid.UUID) ([]models.Edit, error) {
	edits, err := s.queries.GetEditsByStudio(ctx, studioID)
	if err != nil {
		return nil, err
	}

	var modelEdits []models.Edit
	for _, edit := range edits {
		modelEdits = append(modelEdits, converter.EditToModel(edit))
	}

	return modelEdits, nil
}

func (s *Edit) FindByTagID(ctx context.Context, tagID uuid.UUID) ([]models.Edit, error) {
	edits, err := s.queries.GetEditsByTag(ctx, tagID)
	if err != nil {
		return nil, err
	}

	var modelEdits []models.Edit
	for _, edit := range edits {
		modelEdits = append(modelEdits, converter.EditToModel(edit))
	}

	return modelEdits, nil
}

// Dataloader for edits for multiple scenes
func (s *Edit) LoadEditsBySceneIds(ctx context.Context, ids []uuid.UUID) ([][]models.Edit, []error) {
	// The query sorts globally, so each group stays in created_at DESC order.
	return loadutil.Many(ids,
		func(ids []uuid.UUID) ([]queries.GetEditsBySceneIdsRow, error) {
			return s.queries.GetEditsBySceneIds(ctx, ids)
		},
		func(row queries.GetEditsBySceneIdsRow) uuid.UUID { return row.SceneID },
		func(row queries.GetEditsBySceneIdsRow) models.Edit { return converter.EditToModel(row.Edit) },
	)

}

func (s *Edit) CreateSceneEdit(ctx context.Context, input models.SceneEditInput) (*models.Edit, error) {
	UUID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}

	currentUser := auth.GetCurrentUser(ctx)
	if err := validateBotEdit(ctx, input.Edit); err != nil {
		return nil, err
	}

	newEdit := models.NewEdit(UUID, currentUser.ID, models.TargetTypeEnumScene, input.Edit)

	// For scene create, check if draft exist if draft is required
	if config.GetRequireSceneDraft() && input.Edit.Operation == models.OperationEnumCreate {
		if input.Details != nil && input.Details.DraftID != nil {
			draft, err := s.queries.FindDraft(ctx, *input.Details.DraftID)
			if err != nil {
				return nil, errutil.ReplaceNotFound(err, ErrSceneDraftRequired)
			}
			if draft.UserID != currentUser.ID {
				return nil, ErrSceneDraftRequired
			}
		} else {
			return nil, ErrSceneDraftRequired
		}
	}

	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		p := Scene(ctx, tx, newEdit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs, false); err != nil {
			return err
		}

		newEdit, err = p.CreateEdit()
		if err != nil {
			return err
		}

		if err := p.CreateJoin(input); err != nil {
			return err
		}

		if input.Details != nil && input.Details.DraftID != nil {
			if err := destroySubmittedDraft(ctx, tx, *input.Details.DraftID, currentUser.ID); err != nil {
				return err
			}
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return newEdit, err
}

func (s *Edit) UpdateSceneEdit(ctx context.Context, id uuid.UUID, input models.SceneEditInput) (*models.Edit, error) {
	currentUser := auth.GetCurrentUser(ctx)

	var edit *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		dbEdit, err := tx.FindEditForUpdate(ctx, id)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		edit = converter.EditToModelPtr(dbEdit)
		if err = validateEditUpdate(*edit, currentUser.ID); err != nil {
			return err
		}

		p := Scene(ctx, tx, edit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs, true); err != nil {
			return err
		}

		edit, err = p.UpdateEdit()
		if err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return edit, err
}

func (s *Edit) CreateStudioEdit(ctx context.Context, input models.StudioEditInput) (*models.Edit, error) {
	UUID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}

	// create the edit
	currentUser := auth.GetCurrentUser(ctx)
	if err := validateBotEdit(ctx, input.Edit); err != nil {
		return nil, err
	}

	newEdit := models.NewEdit(UUID, currentUser.ID, models.TargetTypeEnumStudio, input.Edit)

	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		p := Studio(ctx, tx, newEdit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs); err != nil {
			return err
		}

		newEdit, err = p.CreateEdit()
		if err != nil {
			return err
		}

		if err := p.CreateJoin(input); err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return newEdit, err
}

func (s *Edit) UpdateStudioEdit(ctx context.Context, id uuid.UUID, input models.StudioEditInput) (*models.Edit, error) {
	currentUser := auth.GetCurrentUser(ctx)

	var edit *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		dbEdit, err := tx.FindEditForUpdate(ctx, id)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		edit = converter.EditToModelPtr(dbEdit)
		if err = validateEditUpdate(*edit, currentUser.ID); err != nil {
			return err
		}

		p := Studio(ctx, tx, edit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs); err != nil {
			return err
		}

		edit, err = p.UpdateEdit()
		if err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return edit, err
}

func (s *Edit) CreateTagEdit(ctx context.Context, input models.TagEditInput) (*models.Edit, error) {
	if config.GetRequireTagRole() {
		if err := auth.ValidateRole(ctx, models.RoleEnumEditTags); err != nil {
			return nil, err
		}
	}

	UUID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}

	// create the edit
	currentUser := auth.GetCurrentUser(ctx)
	if err := validateBotEdit(ctx, input.Edit); err != nil {
		return nil, err
	}

	newEdit := models.NewEdit(UUID, currentUser.ID, models.TargetTypeEnumTag, input.Edit)

	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		p := Tag(ctx, tx, newEdit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs); err != nil {
			return err
		}

		newEdit, err = p.CreateEdit()
		if err != nil {
			return err
		}

		if err := p.CreateJoin(input); err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return newEdit, err
}

func (s *Edit) UpdateTagEdit(ctx context.Context, id uuid.UUID, input models.TagEditInput) (*models.Edit, error) {
	currentUser := auth.GetCurrentUser(ctx)

	var edit *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		dbEdit, err := tx.FindEditForUpdate(ctx, id)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		edit = converter.EditToModelPtr(dbEdit)
		if err = validateEditUpdate(*edit, currentUser.ID); err != nil {
			return err
		}

		p := Tag(ctx, tx, edit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs); err != nil {
			return err
		}

		edit, err = p.UpdateEdit()
		if err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return edit, err
}

func (s *Edit) CreatePerformerEdit(ctx context.Context, input models.PerformerEditInput) (*models.Edit, error) {
	UUID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}

	// create the edit
	currentUser := auth.GetCurrentUser(ctx)
	if err := validateBotEdit(ctx, input.Edit); err != nil {
		return nil, err
	}

	newEdit := models.NewEdit(UUID, currentUser.ID, models.TargetTypeEnumPerformer, input.Edit)

	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		p := Performer(ctx, tx, newEdit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs, false); err != nil {
			return err
		}

		newEdit, err = p.CreateEdit()
		if err != nil {
			return err
		}

		if err := p.CreateJoin(input); err != nil {
			return err
		}

		if input.Details != nil && input.Details.DraftID != nil {
			if err := destroySubmittedDraft(ctx, tx, *input.Details.DraftID, currentUser.ID); err != nil {
				return err
			}
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return newEdit, err
}

func (s *Edit) UpdatePerformerEdit(ctx context.Context, id uuid.UUID, input models.PerformerEditInput) (*models.Edit, error) {
	currentUser := auth.GetCurrentUser(ctx)

	var edit *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		dbEdit, err := tx.FindEditForUpdate(ctx, id)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}

		edit = converter.EditToModelPtr(dbEdit)
		if err = validateEditUpdate(*edit, currentUser.ID); err != nil {
			return err
		}

		p := Performer(ctx, tx, edit)
		inputArgs := utils.Arguments(ctx).Field("input")
		if err := p.Edit(input, inputArgs, true); err != nil {
			return err
		}

		edit, err = p.UpdateEdit()
		if err != nil {
			return err
		}

		return p.CreateComment(currentUser.ID, input.Edit.Comment)
	})

	return edit, err
}

func (s *Edit) CreateComment(ctx context.Context, input models.EditCommentInput) (*models.Edit, *models.EditComment, error) {
	edit, err := s.queries.FindEdit(ctx, input.ID)
	if err != nil {
		return nil, nil, errutil.ReplaceNotFound(err, ErrEditNotFound)
	}

	var comment *models.EditComment
	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		currentUser := auth.GetCurrentUser(ctx)
		text, err := linkCommentEntities(ctx, tx, input.Comment)
		if err != nil {
			return err
		}
		params, err := converter.CreateEditCommentParams(edit.ID, currentUser.ID, text)
		if err != nil {
			return err
		}
		dbComment, err := tx.CreateEditComment(ctx, params)
		if err != nil {
			return err
		}
		comment = converter.EditCommentToModelPtr(dbComment)
		return nil
	})

	return converter.EditToModelPtr(edit), comment, err
}

func validateBotEdit(ctx context.Context, input *models.EditInput) error {
	if input.Bot != nil && *input.Bot {
		if err := auth.ValidateBot(ctx); err != nil {
			return ErrUnauthorizedBot
		}
	}

	return nil
}

func validateEditUpdate(edit models.Edit, userID uuid.UUID) error {
	if edit.UserID.UUID != userID {
		return ErrUnauthorizedUpdate
	}

	if edit.ClosedAt != nil || edit.Status != models.VoteStatusEnumPending.String() {
		return ErrUpdateClosedEdit
	}

	if edit.UpdateCount >= config.GetEditUpdateLimit() {
		return ErrUpdateLimit
	}

	return nil
}

type editTally struct {
	Accept            int
	Reject            int
	Destructive       bool
	MinPeriodElapsed  bool
	FullPeriodElapsed bool
}

// Shared by vote casting and the cron sweep so the two can't disagree on what closes an edit.
func decideEdit(tally editTally) models.VoteStatusEnum {
	threshold := config.GetVoteApplicationThreshold()

	// Destructive edits stay open for a minimum period however the votes fall.
	if threshold > 0 && (tally.MinPeriodElapsed || !tally.Destructive) {
		if tally.Accept >= threshold && tally.Reject == 0 {
			return models.VoteStatusEnumAccepted
		}
		if tally.Reject >= threshold && tally.Accept == 0 {
			return models.VoteStatusEnumRejected
		}
	}

	if tally.FullPeriodElapsed {
		if tally.Accept-tally.Reject >= netVoteThreshold(tally.Destructive) {
			return models.VoteStatusEnumAccepted
		}
		return models.VoteStatusEnumRejected
	}

	return models.VoteStatusEnumPending
}

// Require at least +1 votes to pass destructive edits
func netVoteThreshold(destructive bool) int {
	if destructive {
		return 1
	}
	return 0
}

// Passing reports whether the edit closes as accepted on the votes cast so far.
func (s *Edit) Passing(edit *models.Edit) bool {
	return edit.VoteCount >= netVoteThreshold(edit.IsDestructive())
}

func countVotes(votes []models.EditVote) (accept int, reject int) {
	for _, vote := range votes {
		switch vote.Vote {
		case models.VoteTypeEnumAccept.String():
			accept++
		case models.VoteTypeEnumReject.String():
			reject++
		}
	}

	return accept, reject
}

// An amended edit restarts its voting period.
func editOpenedAt(edit *models.Edit) time.Time {
	if edit.UpdatedAt != nil {
		return *edit.UpdatedAt
	}
	return edit.CreatedAt
}

// ExpiryTime is when the edit closes if no further votes are cast.
func (s *Edit) ExpiryTime(edit *models.Edit, votes []models.EditVote) *time.Time {
	duration := config.GetVotingPeriod()

	if edit.IsDestructive() {
		accept, reject := countVotes(votes)

		threshold := config.GetVoteApplicationThreshold()
		unanimous := (accept >= threshold && reject == 0) || (reject >= threshold && accept == 0)
		if threshold > 0 && unanimous {
			duration = config.GetMinDestructiveVotingPeriod()
		}
	}

	expiry := editOpenedAt(edit).Add(time.Second * time.Duration(duration))
	return &expiry
}

func resolveEditStatus(ctx context.Context, tx *queries.Queries, edit *models.Edit) (models.VoteStatusEnum, error) {
	tally, err := tx.GetEditVoteTally(ctx, edit.ID)
	if err != nil {
		return models.VoteStatusEnumPending, err
	}

	elapsed := tally.CheckedAt.Sub(editOpenedAt(edit))

	return decideEdit(editTally{
		Accept:            int(tally.AcceptCount),
		Reject:            int(tally.RejectCount),
		Destructive:       edit.IsDestructive(),
		MinPeriodElapsed:  elapsed >= time.Duration(config.GetMinDestructiveVotingPeriod())*time.Second,
		FullPeriodElapsed: elapsed >= time.Duration(config.GetVotingPeriod())*time.Second,
	}), nil
}

func (s *Edit) FindPendingPerformerCreation(ctx context.Context, input models.QueryExistingPerformerInput) ([]models.Edit, error) {
	dbEdits, err := s.queries.FindPendingPerformerCreation(ctx, queries.FindPendingPerformerCreationParams{
		Name: input.Name,
		Urls: input.Urls,
	})

	var edits []models.Edit
	for _, edit := range dbEdits {
		edits = append(edits, converter.EditToModel(edit))
	}

	return edits, err
}

func (s *Edit) FindPendingSceneCreation(ctx context.Context, input models.QueryExistingSceneInput) ([]models.Edit, error) {
	var studioID uuid.NullUUID
	var hashes []string

	if input.StudioID != nil {
		studioID = uuid.NullUUID{UUID: *input.StudioID, Valid: true}
	}
	for _, fp := range input.Fingerprints {
		hashes = append(hashes, fp.Hash.Hex())
	}

	rows, err := s.queries.FindPendingSceneCreation(ctx, queries.FindPendingSceneCreationParams{
		Title:    input.Title,
		StudioID: studioID,
		Hashes:   hashes,
	})
	return converter.EditsToModels(rows), err
}

func (s *Edit) CloseCompleted(ctx context.Context) ([]*models.Edit, error) {
	rows, err := s.queries.FindCompletedEdits(ctx, queries.FindCompletedEditsParams{
		VotingPeriod:        config.GetVotingPeriod(),
		MinimumVotingPeriod: config.GetMinDestructiveVotingPeriod(),
	})
	if err != nil {
		return nil, err
	}

	var closedEdits []*models.Edit
	var errs []error
	for _, row := range rows {
		e := converter.EditToModel(row.Edit)

		if decideEdit(editTally{
			Accept:            int(row.AcceptCount),
			Reject:            int(row.RejectCount),
			Destructive:       e.IsDestructive(),
			MinPeriodElapsed:  row.MinPeriodElapsed,
			FullPeriodElapsed: row.FullPeriodElapsed,
		}) == models.VoteStatusEnumPending {
			continue
		}

		// The sweep is only a shortlist. Votes or the edit itself can change
		// before we get the lock, and another request may have closed it.
		closedEdit, err := s.processEdit(ctx, e.ID, func(tx *queries.Queries, edit *models.Edit) (models.VoteStatusEnum, error) {
			return resolveEditStatus(ctx, tx, edit)
		})
		if errors.Is(err, ErrEditAlreadyApplied) || errors.Is(err, ErrInvalidVoteStatus) {
			continue
		}
		// One failure must not block the rest of the queue on every subsequent run.
		if err != nil {
			logger.Errorf("Failed to close edit %s: %v", e.ID, err)
			errs = append(errs, err)
			continue
		}

		if closedEdit.Status != models.VoteStatusEnumPending.String() {
			closedEdits = append(closedEdits, closedEdit)
		}
	}

	logger.Debugf("Closed %d of %d candidate edits", len(closedEdits), len(rows))
	return closedEdits, errors.Join(errs...)
}

func (s *Edit) PromoteUserVoteRights(ctx context.Context, userID uuid.UUID, threshold int) error {
	user, err := s.queries.FindUser(ctx, userID)
	if err != nil {
		return err
	}

	dbRoles, err := s.queries.GetUserRoles(ctx, userID)
	if err != nil {
		return err
	}
	roles := converter.StringsToRoleEnums(dbRoles)

	hasVote := false
	for _, role := range roles {
		if role == models.RoleEnumReadOnly {
			return nil
		}
		if role.Implies(models.RoleEnumVote) {
			hasVote = true
		}
	}

	if !hasVote {
		editCount, err := s.queries.CountUserEditsByStatus(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
		if err != nil {
			return err
		}

		accepted := 0
		for _, row := range editCount {
			if row.Status == models.VoteStatusEnumAccepted.String() || row.Status == models.VoteStatusEnumImmediateAccepted.String() {
				accepted += int(row.Count)
			}
		}

		if accepted >= threshold {
			_, err := s.queries.CreateUserRoles(ctx, []queries.CreateUserRolesParams{
				{
					UserID: user.ID,
					Role:   models.RoleEnumVote.String(),
				},
			})
			return err
		}
	}

	return nil
}

// Dataloader methods

func (s *Edit) LoadIds(ctx context.Context, ids []uuid.UUID) ([]*models.Edit, []error) {
	return loadutil.One(ids,
		func(ids []uuid.UUID) ([]queries.Edit, error) { return s.queries.GetEditsByIds(ctx, ids) },
		func(edit queries.Edit) uuid.UUID { return edit.ID },
		converter.EditToModelPtr,
	)
}

func (s *Edit) LoadCommentsByIds(ctx context.Context, ids []uuid.UUID) ([]*models.EditComment, []error) {
	return loadutil.One(ids,
		func(ids []uuid.UUID) ([]queries.EditComment, error) { return s.queries.GetEditCommentsByIds(ctx, ids) },
		func(comment queries.EditComment) uuid.UUID { return comment.ID },
		converter.EditCommentToModelPtr,
	)
}
