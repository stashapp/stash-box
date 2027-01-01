//go:build integration

package api_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/config"
	dbtest "github.com/stashapp/stash-box/internal/database/testutil"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/edit"
)

func pendingDraftScene(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	owner := asEdit(t)
	draft, err := dbtest.Factory().Draft().SubmitScene(owner.ctx, models.SceneDraftInput{}, nil)
	require.NoError(t, err)
	details := owner.createSceneEditDetailsInput()
	details.DraftID = draft.ID
	created, err := owner.createTestSceneEdit(models.OperationEnumCreate, details, nil)
	require.NoError(t, err)
	return created.ID, *draft.ID
}

func TestConcurrentVotesApplyDraftSceneOnce(t *testing.T) {
	id, sceneID := pendingDraftScene(t)
	admin := asAdmin(t)
	svc := dbtest.Factory().Edit()
	input := models.EditVoteInput{ID: id, Vote: models.VoteTypeEnumAccept}
	for range config.GetVoteApplicationThreshold() - 1 {
		user, err := admin.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		require.NoError(t, err)
		_, err = svc.CreateVote(context.WithValue(admin.ctx, auth.ContextUser, auth.FromUser(user)), input)
		require.NoError(t, err)
	}

	// Both voters enter their transactions before either reads the pending edit.
	var ready sync.WaitGroup
	ready.Add(2)
	racing := edit.NewEdit(queries.New(dbtest.Pool()), func(ctx context.Context, fn func(*queries.Queries) error) error {
		return pgx.BeginFunc(ctx, dbtest.Pool(), func(tx pgx.Tx) error {
			ready.Done()
			ready.Wait()
			return fn(queries.New(tx))
		})
	})
	results := make(chan error, 2)
	for _, ctx := range []context.Context{admin.ctx, asModerate(t).ctx} {
		go func() {
			_, err := racing.CreateVote(ctx, input)
			results <- err
		}()
	}
	first, second := <-results, <-results
	require.ElementsMatch(t, []error{nil, edit.ErrClosedEdit}, []error{first, second})

	// A late moderator action must not add a vote or overwrite acceptance.
	_, err := svc.Cancel(admin.ctx, models.CancelEditInput{ID: id})
	require.ErrorIs(t, err, edit.ErrEditAlreadyApplied)
	_, err = svc.Apply(admin.ctx, models.ApproveEditInput{ID: id})
	require.ErrorIs(t, err, edit.ErrEditAlreadyApplied)

	stored, err := svc.FindByID(admin.ctx, id)
	require.NoError(t, err)
	require.Equal(t, models.VoteStatusEnumAccepted.String(), stored.Status)
	require.True(t, stored.Applied)
	require.NotNil(t, stored.ClosedAt)
	require.Equal(t, config.GetVoteApplicationThreshold(), stored.VoteCount)
	votes, err := svc.GetVotes(admin.ctx, id)
	require.NoError(t, err)
	require.Len(t, votes, config.GetVoteApplicationThreshold())
	comments, err := svc.GetComments(admin.ctx, id)
	require.NoError(t, err)
	require.Empty(t, comments)
	target, err := queries.New(dbtest.Pool()).GetEditTargetID(admin.ctx, id)
	require.NoError(t, err)
	require.Equal(t, sceneID, target.ID)
}

func TestApplyAndCancelCannotBothCloseEdit(t *testing.T) {
	id, sceneID := pendingDraftScene(t)
	svc := dbtest.Factory().Edit()
	ctx := t.Context()
	applied := make(chan error, 1)
	go func() {
		_, err := svc.ApplyEdit(ctx, id, false)
		applied <- err
	}()
	_, cancelErr := svc.CloseEdit(ctx, id, models.VoteStatusEnumCanceled)
	applyErr := <-applied
	stored, err := svc.FindByID(ctx, id)
	require.NoError(t, err)
	_, sceneErr := queries.New(dbtest.Pool()).FindScene(ctx, sceneID)
	if cancelErr == nil {
		require.ErrorIs(t, applyErr, edit.ErrInvalidVoteStatus)
		require.Equal(t, models.VoteStatusEnumCanceled.String(), stored.Status)
		require.False(t, stored.Applied)
		require.ErrorIs(t, sceneErr, pgx.ErrNoRows)
	} else {
		require.ErrorIs(t, cancelErr, edit.ErrEditAlreadyApplied)
		require.NoError(t, applyErr)
		require.Equal(t, models.VoteStatusEnumAccepted.String(), stored.Status)
		require.True(t, stored.Applied)
		require.NoError(t, sceneErr)
	}
}

func TestCronSkipsEditClosedByVote(t *testing.T) {
	id, _ := pendingDraftScene(t)
	pool := dbtest.Pool()
	_, err := pool.Exec(t.Context(), "UPDATE edits SET created_at = now() - interval '1 year' WHERE id = $1", id)
	require.NoError(t, err)

	// Cast the deciding vote between the sweep's candidate query and its lock.
	voter := asAdmin(t)
	voted := false
	sweep := edit.NewEdit(queries.New(pool), func(ctx context.Context, fn func(*queries.Queries) error) error {
		if !voted {
			voted = true
			result, err := dbtest.Factory().Edit().CreateVote(voter.ctx, models.EditVoteInput{ID: id, Vote: models.VoteTypeEnumAccept})
			require.NoError(t, err)
			require.True(t, result.Applied)
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(queries.New(tx)) })
	})
	closed, err := sweep.CloseCompleted(t.Context())
	require.NoError(t, err)
	require.True(t, voted)
	for _, item := range closed {
		require.NotEqual(t, id, item.ID, "cron would send a second notification")
	}
}

func TestApprovalRollsBackWithTransaction(t *testing.T) {
	id, sceneID := pendingDraftScene(t)
	admin := asAdmin(t)
	q := queries.New(dbtest.Pool())
	abort := errors.New("abort before commit")
	svc := edit.NewEdit(q, func(ctx context.Context, fn func(*queries.Queries) error) error {
		return pgx.BeginFunc(ctx, dbtest.Pool(), func(tx pgx.Tx) error {
			inside := queries.New(tx)
			if err := fn(inside); err != nil {
				return err
			}
			row, err := inside.FindEdit(admin.ctx, id)
			require.NoError(t, err)
			require.True(t, row.Applied)
			_, err = inside.FindScene(admin.ctx, sceneID)
			require.NoError(t, err)
			return abort
		})
	})

	input := models.ApproveEditInput{ID: id}
	_, err := svc.Apply(admin.ctx, input)
	require.ErrorIs(t, err, abort)
	_, err = q.FindScene(admin.ctx, sceneID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	stored, err := q.FindEdit(admin.ctx, id)
	require.NoError(t, err)
	require.Equal(t, models.VoteStatusEnumPending.String(), stored.Status)
	votes, err := q.GetEditVotes(admin.ctx, id)
	require.NoError(t, err)
	require.Empty(t, votes)
	retry, err := dbtest.Factory().Edit().Apply(admin.ctx, input)
	require.NoError(t, err)
	require.True(t, retry.Applied)
}

func TestFailedApplicationRollsBackTargetOnly(t *testing.T) {
	id, sceneID := pendingDraftScene(t)
	admin := asAdmin(t)
	svc := dbtest.Factory().Edit()
	q := queries.New(dbtest.Pool())
	// Inserting the scene succeeds, then its URL fails the site foreign key.
	row, err := svc.FindByID(admin.ctx, id)
	require.NoError(t, err)
	data, err := row.GetSceneData()
	require.NoError(t, err)
	require.Len(t, data.New.AddedUrls, 1)
	require.NoError(t, q.DeleteSite(admin.ctx, data.New.AddedUrls[0].SiteID))

	input := models.ApproveEditInput{ID: id}
	result, err := svc.Apply(admin.ctx, input)
	require.NoError(t, err)
	require.Equal(t, models.VoteStatusEnumFailed.String(), result.Status)
	require.False(t, result.Applied)
	require.NotNil(t, result.ClosedAt)
	_, err = q.FindScene(admin.ctx, sceneID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	_, err = svc.Apply(admin.ctx, input)
	require.ErrorIs(t, err, edit.ErrInvalidVoteStatus)
	comments, err := svc.GetComments(admin.ctx, id)
	require.NoError(t, err)
	require.Len(t, comments, 1)
	require.Equal(t, "###### Edit application failed: ######\nAn internal error occurred.", comments[0].Text)
}
