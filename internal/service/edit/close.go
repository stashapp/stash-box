package edit

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stashapp/stash-box/pkg/logger"
)

func (s *Edit) CreateVote(ctx context.Context, input models.EditVoteInput) (*models.Edit, error) {
	result, err := s.processEdit(ctx, input.ID, func(tx *queries.Queries, edit *models.Edit) (models.VoteStatusEnum, error) {
		if auth.ValidateOwner(ctx, edit.UserID.UUID) == nil {
			return "", auth.ErrUnauthorized
		}
		if err := recordVote(ctx, tx, edit.ID, input.Vote); err != nil {
			return "", err
		}
		return resolveEditStatus(ctx, tx, edit)
	})
	if errors.Is(err, ErrEditAlreadyApplied) || errors.Is(err, ErrInvalidVoteStatus) {
		return nil, ErrClosedEdit
	}
	return result, err
}

func (s *Edit) Cancel(ctx context.Context, input models.CancelEditInput) (*models.Edit, error) {
	return s.processEdit(ctx, input.ID, func(tx *queries.Queries, edit *models.Edit) (models.VoteStatusEnum, error) {
		if auth.ValidateOwner(ctx, edit.UserID.UUID) == nil {
			return models.VoteStatusEnumCanceled, nil
		}
		if err := auth.ValidateRole(ctx, models.RoleEnumModerate); err != nil {
			return "", err
		}
		return models.VoteStatusEnumImmediateRejected, recordVote(ctx, tx, edit.ID, models.VoteTypeEnumImmediateReject)
	})
}

func (s *Edit) Apply(ctx context.Context, input models.ApproveEditInput) (*models.Edit, error) {
	return s.processEdit(ctx, input.ID, func(tx *queries.Queries, edit *models.Edit) (models.VoteStatusEnum, error) {
		return models.VoteStatusEnumImmediateAccepted, recordVote(ctx, tx, edit.ID, models.VoteTypeEnumImmediateAccept)
	})
}

// ApplyEdit applies a pending edit without casting a vote.
func (s *Edit) ApplyEdit(ctx context.Context, id uuid.UUID, immediate bool) (*models.Edit, error) {
	return s.processEdit(ctx, id, func(*queries.Queries, *models.Edit) (models.VoteStatusEnum, error) {
		if immediate {
			return models.VoteStatusEnumImmediateAccepted, nil
		}
		return models.VoteStatusEnumAccepted, nil
	})
}

// CloseEdit rejects or cancels a pending edit without casting a vote.
func (s *Edit) CloseEdit(ctx context.Context, id uuid.UUID, status models.VoteStatusEnum) (*models.Edit, error) {
	return s.processEdit(ctx, id, func(*queries.Queries, *models.Edit) (models.VoteStatusEnum, error) {
		switch status {
		case models.VoteStatusEnumRejected, models.VoteStatusEnumImmediateRejected, models.VoteStatusEnumCanceled:
			return status, nil
		default:
			return "", fmt.Errorf("tried to close with invalid status: %s", status)
		}
	})
}

func recordVote(ctx context.Context, tx *queries.Queries, editID uuid.UUID, vote models.VoteTypeEnum) error {
	return tx.CreateEditVote(ctx, queries.CreateEditVoteParams{
		UserID: uuid.NullUUID{UUID: auth.GetCurrentUser(ctx).ID, Valid: true},
		EditID: editID,
		Vote:   vote.String(),
	})
}

type editDecision func(*queries.Queries, *models.Edit) (models.VoteStatusEnum, error)

// processEdit serializes votes, moderation and cron on the edit row. Keep the
// lock until both the target changes and the final status have committed.
func (s *Edit) processEdit(ctx context.Context, id uuid.UUID, decide editDecision) (*models.Edit, error) {
	var result *models.Edit
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		row, err := tx.FindEditForUpdate(ctx, id)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrEditNotFound)
		}
		edit := converter.EditToModelPtr(row)
		if err := validateEditPresence(edit); err != nil {
			return err
		}
		if err := validateEditPrerequisites(edit); err != nil {
			return err
		}

		status, err := decide(tx, edit)
		if err != nil {
			return err
		}
		if status == models.VoteStatusEnumPending {
			// The vote trigger updates the tally without restarting the voting period.
			row, err = tx.FindEdit(ctx, id)
		} else {
			if err := finishEdit(ctx, tx, edit, status); err != nil {
				return err
			}
			row, err = tx.ClosePendingEdit(ctx, queries.ClosePendingEditParams{
				ID:       id,
				Status:   edit.Status,
				Applied:  edit.Applied,
				ClosedAt: edit.ClosedAt,
			})
		}
		if err != nil {
			return err
		}
		result = converter.EditToModelPtr(row)
		return nil
	})
	if err != nil {
		return nil, err
	}

	if threshold := config.GetVotePromotionThreshold(); result.Applied && result.UserID.Valid && threshold != nil {
		go func(userID uuid.UUID, threshold int) {
			if err := s.PromoteUserVoteRights(context.Background(), userID, threshold); err != nil {
				logger.Errorf("Failed to promote user vote rights: %v", err)
			}
		}(result.UserID.UUID, *threshold)
	}
	return result, nil
}

func finishEdit(ctx context.Context, tx *queries.Queries, edit *models.Edit, status models.VoteStatusEnum) error {
	switch status {
	case models.VoteStatusEnumAccepted, models.VoteStatusEnumImmediateAccepted:
		// A failed SQL statement aborts the transaction. Roll back only the
		// application so we keep the lock and can record the failure atomically.
		if _, err := tx.DB().Exec(ctx, "SAVEPOINT apply_edit"); err != nil {
			return err
		}
		if err := applyTarget(ctx, tx, edit); err != nil {
			if _, rollbackErr := tx.DB().Exec(ctx, "ROLLBACK TO SAVEPOINT apply_edit"); rollbackErr != nil {
				return errors.Join(err, rollbackErr)
			}
			edit.Fail()
			return commentOnFailure(ctx, tx, edit, err)
		}
		if status == models.VoteStatusEnumImmediateAccepted {
			edit.ImmediateAccept()
		} else {
			edit.Accept()
		}
	case models.VoteStatusEnumImmediateRejected:
		edit.ImmediateReject()
	case models.VoteStatusEnumRejected:
		edit.Reject()
	case models.VoteStatusEnumCanceled:
		edit.Cancel()
	default:
		return fmt.Errorf("tried to close with invalid status: %s", status)
	}
	return nil
}

func applyTarget(ctx context.Context, tx *queries.Queries, edit *models.Edit) error {
	switch models.TargetTypeEnum(edit.TargetType) {
	case models.TargetTypeEnumTag:
		return Tag(ctx, tx, edit).apply()
	case models.TargetTypeEnumPerformer:
		return Performer(ctx, tx, edit).apply()
	case models.TargetTypeEnumStudio:
		return Studio(ctx, tx, edit).apply()
	case models.TargetTypeEnumScene:
		return Scene(ctx, tx, edit).apply()
	default:
		return fmt.Errorf("unknown edit target type: %s", edit.TargetType)
	}
}
