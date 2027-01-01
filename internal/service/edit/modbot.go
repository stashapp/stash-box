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
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stashapp/stash-box/pkg/logger"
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
	text := failureComment(ctx, edit.ID, cause)
	comment := models.NewEditComment(commentID, modUser.ID, edit, text)
	_, err = tx.CreateEditComment(ctx, converter.EditCommentToCreateParams(*comment))
	return err
}

func failureComment(ctx context.Context, id uuid.UUID, cause error) string {
	const header = "###### Edit application failed: ######\n"
	if prerequisite, ok := errors.AsType[*validator.ErrEditPrerequisiteFailed](cause); ok {
		return header + "Prerequisite failed: " + prerequisite.Error()
	}
	if message, ok := errutil.PublicMessage(cause); ok {
		return header + message
	}
	logger.InternalError(logger.WithContext(ctx).WithField("edit.id", id.String()), cause, "Edit application failed")
	return header + "An internal error occurred."
}
