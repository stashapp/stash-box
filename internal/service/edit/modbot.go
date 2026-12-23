package edit

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/models/validator"
	"github.com/stashapp/stash-box/internal/queries"
)

const modUserName = "StashBot"

func commentOnFailure(ctx context.Context, tx *queries.Queries, edit *models.Edit, cause error) error {
	modUser, err := tx.FindUserByName(ctx, modUserName)
	if err != nil {
		return fmt.Errorf("mod user not found: %w", err)
	}
	commentID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	text := "###### Edit application failed: ######\n"
	var prereqErr *validator.ErrEditPrerequisiteFailed
	if errors.As(cause, &prereqErr) {
		text += fmt.Sprintf("Prerequisite failed: %v", cause)
	} else {
		text += fmt.Sprintf("Unknown Error: %v", cause)
	}
	comment := models.NewEditComment(commentID, modUser.ID, edit, text)
	_, err = tx.CreateEditComment(ctx, converter.EditCommentToCreateParams(*comment))
	return err
}
