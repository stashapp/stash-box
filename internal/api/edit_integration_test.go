//go:build integration

package api_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type editTestRunner struct {
	testRunner
}

func createEditTestRunner(t *testing.T) *editTestRunner {
	return &editTestRunner{
		testRunner: *asAdmin(t),
	}
}

func (s *editTestRunner) testAdminCancelEdit() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	editInput := models.CancelEditInput{
		ID: createdEdit.ID,
	}

	pt := createEditTestRunner(s.t)
	cancelEdit, err := s.resolver.Mutation().CancelEdit(pt.ctx, editInput)
	assert.NoError(s.t, err, "Admin failed to cancel edit: %s")
	s.verifyAdminCancelEdit(cancelEdit)
}

func (s *editTestRunner) verifyAdminCancelEdit(edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumCreate.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumImmediateRejected.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumTag.String(), edit)
	s.verifyEditApplication(false, edit)
}

func (s *editTestRunner) testOwnerCancelEdit() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	editInput := models.CancelEditInput{
		ID: createdEdit.ID,
	}
	cancelEdit, err := s.resolver.Mutation().CancelEdit(s.ctx, editInput)
	assert.NoError(s.t, err)
	s.verifyOwnerCancelEdit(cancelEdit)
}

func (s *editTestRunner) verifyOwnerCancelEdit(edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumCreate.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumCanceled.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumTag.String(), edit)
	s.verifyEditApplication(false, edit)
}

func (s *editTestRunner) testEditComment() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	text := "some comment text"
	editInput := models.EditCommentInput{
		ID:      createdEdit.ID,
		Comment: text,
	}
	editComment, err := s.resolver.Mutation().EditComment(s.ctx, editInput)
	assert.NoError(s.t, err)
	s.verifyEditComment(editComment, text)
}

func (s *editTestRunner) verifyEditComment(edit *models.Edit, comment string) {
	comments, _ := s.resolver.Edit().Comments(s.ctx, edit)
	assert.True(s.t, len(comments) == 1)
	assert.Equal(s.t, comments[0].Text, comment)
}

func (s *editTestRunner) testVotePermissionsPromotion() {
	createdUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumEdit})
	assert.NoError(s.t, err)

	for i := 1; i <= 10; i++ {
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))
		createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextRoles, userDB.adminRoles)
		_, err = s.approveEdit(createdEdit.ID)
		assert.NoError(s.t, err)
	}
	s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))

	userID := createdUser.ID
	user, err := s.resolver.Query().FindUser(s.ctx, &userID, nil)
	assert.NoError(s.t, err)

	s.verifyUserRolePromotion(user)
}

func (s *editTestRunner) verifyUserRolePromotion(user *models.User) {
	assert.Eventually(s.t, func() bool {
		s.newRequest()
		roles, _ := s.resolver.User().Roles(s.ctx, user)
		return slices.Contains(roles, models.RoleEnumVote)
	}, 5*time.Second, 25*time.Millisecond, "user was not promoted to Vote role")
}

func (s *editTestRunner) testPositiveEditVoteApplication() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	for i := 1; i <= 3; i++ {
		createdUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))
		votedEdit, err := s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
			ID:   createdEdit.ID,
			Vote: models.VoteTypeEnumAccept,
		})
		assert.NoError(s.t, err)

		// Verify vote_count is updated correctly after each vote
		if i < 3 {
			// First two votes should not trigger auto-apply
			assert.Equal(s.t, i, votedEdit.VoteCount, "Vote count should be %d after %d accept votes", i, i)
		}
	}

	updatedEdit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)

	s.verifyEditApplied(updatedEdit)
}

func (s *editTestRunner) verifyEditApplied(edit *models.Edit) {
	s.verifyEditStatus(models.VoteStatusEnumAccepted.String(), edit)
}

func (s *editTestRunner) verifyEditRejected(edit *models.Edit) {
	s.verifyEditStatus(models.VoteStatusEnumRejected.String(), edit)
}

func (s *editTestRunner) testNegativeEditVoteApplication() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	for i := 1; i <= 3; i++ {
		createdUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))
		votedEdit, err := s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
			ID:   createdEdit.ID,
			Vote: models.VoteTypeEnumReject,
		})
		assert.NoError(s.t, err)

		// Verify vote_count is updated correctly after each vote
		if i < 3 {
			// First two votes should not trigger auto-reject
			assert.Equal(s.t, -i, votedEdit.VoteCount, "Vote count should be -%d after %d reject votes", i, i)
		}
	}

	updatedEdit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)

	s.verifyEditRejected(updatedEdit)
}

func (s *editTestRunner) testEditVoteNotApplying() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	for i := 1; i <= 3; i++ {
		createdUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))

		vote := models.VoteTypeEnumAccept
		if i == 3 {
			vote = models.VoteTypeEnumReject
		}
		votedEdit, err := s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
			ID:   createdEdit.ID,
			Vote: vote,
		})
		assert.NoError(s.t, err)

		// Verify vote_count is updated correctly after each vote
		expectedCount := i
		if i == 3 {
			// After 2 accepts and 1 reject: 2 - 1 = 1
			expectedCount = 1
		}
		assert.Equal(s.t, expectedCount, votedEdit.VoteCount, "Vote count should be %d after vote %d", expectedCount, i)
	}

	updatedEdit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)

	s.verifyEditPending(updatedEdit)
	// Final verification of vote_count
	assert.Equal(s.t, 1, updatedEdit.VoteCount, "Final vote count should be 1 (2 accepts - 1 reject)")
}

func (s *editTestRunner) verifyEditPending(edit *models.Edit) {
	s.verifyEditStatus(models.VoteStatusEnumPending.String(), edit)
}

func (s *editTestRunner) testDestructiveEditsNotAutoApplied() {
	createdTag, err := s.createTestTag(nil)
	assert.NoError(s.t, err)

	id := createdTag.UUID()
	input := models.EditInput{
		ID:        &id,
		Operation: models.OperationEnumDestroy,
	}
	createdEdit, err := s.createTestTagEdit(models.OperationEnumDestroy, nil, &input)
	assert.NoError(s.t, err)

	for i := 1; i <= 3; i++ {
		createdUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(createdUser))
		_, err = s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
			ID:   createdEdit.ID,
			Vote: models.VoteTypeEnumAccept,
		})
		assert.NoError(s.t, err)
	}

	updatedEdit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)

	s.verifyEditPending(updatedEdit)
}

func (s *editTestRunner) testVoteOwnedEditsDisallowed() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	_, err = s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
		ID:   createdEdit.ID,
		Vote: models.VoteTypeEnumAccept,
	})
	assert.ErrorIs(s.t, err, auth.ErrUnauthorized)
}

func TestAdminCancelEdit(t *testing.T) {
	pt := &editTestRunner{
		testRunner: *asEdit(t),
	}
	pt.testAdminCancelEdit()
}

func TestOwnerCancelEdit(t *testing.T) {
	pt := &editTestRunner{
		testRunner: *asEdit(t),
	}
	pt.testOwnerCancelEdit()
}

func TestEditComment(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testEditComment()
}

func TestVotePermissionsPromotion(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testVotePermissionsPromotion()
}

func (s *editTestRunner) testDeletedVotersRetainVotes() {
	createdEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	// Two users vote on the same edit, then both are deleted. Their votes must
	// survive with user_id set to NULL, which also exercises multiple NULL
	// user_ids coexisting on a single edit.
	var voterIDs []uuid.UUID
	for range 2 {
		voter, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		voterIDs = append(voterIDs, voter.ID)

		ctx := context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(voter))
		_, err = s.resolver.Mutation().EditVote(ctx, models.EditVoteInput{
			ID:   createdEdit.ID,
			Vote: models.VoteTypeEnumAccept,
		})
		assert.NoError(s.t, err)
	}

	edit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)
	assert.Equal(s.t, 2, edit.VoteCount, "Expected 2 votes before deletion")

	for _, id := range voterIDs {
		destroyed, err := s.resolver.Mutation().UserDestroy(s.ctx, models.UserDestroyInput{ID: id})
		assert.NoError(s.t, err, "Error destroying voter")
		assert.True(s.t, destroyed, "Voter was not destroyed")
	}

	edit, err = s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)
	assert.Equal(s.t, 2, edit.VoteCount, "Vote count should be retained after voters deleted")

	votes, err := s.resolver.Edit().Votes(s.ctx, edit)
	assert.NoError(s.t, err)
	assert.Len(s.t, votes, 2, "Both votes should be retained")
	for _, vote := range votes {
		assert.False(s.t, vote.UserID.Valid, "Retained vote should have no user")
	}
}

func TestPositiveEditVoteApplication(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testPositiveEditVoteApplication()
}

func TestNegativeEditVoteApplication(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testNegativeEditVoteApplication()
}

func TestEditVoteNotApplying(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testEditVoteNotApplying()
}

func TestDestructiveEditsNotAutoApplied(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testDestructiveEditsNotAutoApplied()
}

func TestDeletedVotersRetainVotes(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testDeletedVotersRetainVotes()
}

func TestVoteOwnedEditsDisallowed(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testVoteOwnedEditsDisallowed()
}

func (s *editTestRunner) testQueryEdits() {
	// Create test data: different types of edits with different statuses

	// Create pending performer edit
	_, err := s.createTestPerformerEdit(models.OperationEnumCreate, nil, nil, nil)
	assert.NoError(s.t, err)

	// Create pending scene edit
	_, err = s.createTestSceneEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	// Create pending studio edit
	studioEdit1, err := s.createTestStudioEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	// Create pending tag edit
	tagEdit1, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	// Create a modify edit for an existing performer
	existingPerformer, err := s.createTestPerformer(nil)
	assert.NoError(s.t, err)
	performerID := existingPerformer.UUID()
	performerModifyEdit, err := s.createTestPerformerEdit(models.OperationEnumModify, nil, &models.EditInput{
		Operation: models.OperationEnumModify,
		ID:        &performerID,
	}, nil)
	assert.NoError(s.t, err)

	// Apply one edit to have an applied edit
	appliedEdit, err := s.approveEdit(tagEdit1.ID)
	assert.NoError(s.t, err)

	// Cancel one edit to have a canceled edit
	_, err = s.resolver.Mutation().CancelEdit(s.ctx, models.CancelEditInput{
		ID: studioEdit1.ID,
	})
	assert.NoError(s.t, err)

	// Test 1: Query all pending edits
	result, err := s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Status:    &[]models.VoteStatusEnum{models.VoteStatusEnumPending}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err := s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)
	count, err := s.resolver.QueryEditsResultType().Count(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, count >= 3, "Should have at least 3 pending edits")
	assert.True(s.t, len(editsResult) >= 3, "Should return at least 3 pending edits")

	// Verify all returned edits are pending
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Status, models.VoteStatusEnumPending.String(), "All returned edits should be pending")
	}

	// Test 2: Query by target type (PERFORMER)
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		TargetType: &[]models.TargetTypeEnum{models.TargetTypeEnumPerformer}[0],
		Page:       1,
		PerPage:    25,
		Direction:  models.SortDirectionEnumDesc,
		Sort:       models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 2, "Should have at least 2 performer edits")
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.TargetType, models.TargetTypeEnumPerformer.String(), "All returned edits should be performer type")
	}

	// Test 3: Query by operation (CREATE)
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Operation: &[]models.OperationEnum{models.OperationEnumCreate}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 4, "Should have at least 4 create edits")
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Operation, models.OperationEnumCreate.String(), "All returned edits should be CREATE operation")
	}

	// Test 4: Query by operation (MODIFY)
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Operation: &[]models.OperationEnum{models.OperationEnumModify}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 1, "Should have at least 1 modify edit")
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Operation, models.OperationEnumModify.String(), "All returned edits should be MODIFY operation")
	}

	// Test 5: Query by applied status (applied=true)
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Applied:   &[]bool{true}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 1, "Should have at least 1 applied edit")

	// Verify the applied edit is in the results
	foundApplied := false
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Applied, true, "All returned edits should be applied")
		if edit.ID == appliedEdit.ID {
			foundApplied = true
		}
	}
	assert.True(s.t, foundApplied, "Should find the applied edit we created")

	// Test 6: Query by applied status (applied=false)
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Applied:   &[]bool{false}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 3, "Should have at least 3 unapplied edits")
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Applied, false, "All returned edits should be unapplied")
	}

	// Test 7: Query by specific target ID
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		TargetType: &[]models.TargetTypeEnum{models.TargetTypeEnumPerformer}[0],
		TargetID:   &performerID,
		Page:       1,
		PerPage:    25,
		Direction:  models.SortDirectionEnumDesc,
		Sort:       models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 1, "Should have at least 1 edit for the target")
	foundModifyEdit := false
	for _, edit := range editsResult {
		if edit.ID == performerModifyEdit.ID {
			foundModifyEdit = true
		}
	}
	assert.True(s.t, foundModifyEdit, "Should find the modify edit for the specific performer")

	// Test 8: Query by user ID
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		UserID:    &userDB.admin.ID,
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 4, "Should have at least 4 edits by the current user")
	for _, edit := range editsResult {
		user, _ := s.resolver.Edit().User(s.ctx, &edit)
		assert.Equal(s.t, user.ID, userDB.admin.ID, "All returned edits should be by the specified user")
	}

	// Test 9: Test pagination
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Page:      1,
		PerPage:   2,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)
	count, err = s.resolver.QueryEditsResultType().Count(s.ctx, result)
	assert.NoError(s.t, err)

	assert.Equal(s.t, len(editsResult), 2, "Should return exactly 2 edits with per_page=2")
	assert.True(s.t, count >= 4, "Total count should be at least 4")

	// Test 10: Test sorting by CREATED_AT ascending
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Status:    &[]models.VoteStatusEnum{models.VoteStatusEnumPending}[0],
		Page:      1,
		PerPage:   10,
		Direction: models.SortDirectionEnumAsc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	if len(editsResult) >= 2 {
		// Verify ascending order
		for i := 0; i < len(editsResult)-1; i++ {
			assert.True(s.t, !editsResult[i].CreatedAt.After(editsResult[i+1].CreatedAt),
				"Edits should be sorted by created_at in ascending order")
		}
	}

	// Test 11: Query canceled edits
	result, err = s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Status:    &[]models.VoteStatusEnum{models.VoteStatusEnumCanceled}[0],
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResult, err = s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)

	assert.True(s.t, len(editsResult) >= 1, "Should have at least 1 canceled edit")
	for _, edit := range editsResult {
		assert.Equal(s.t, edit.Status, models.VoteStatusEnumCanceled.String(), "All returned edits should be canceled")
	}
}

func TestQueryEdits(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testQueryEdits()
}

func (s *editTestRunner) testBotFlag() {
	// Test creating edit without bot flag (should default to false)
	normalEdit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)
	assert.False(s.t, normalEdit.Bot, "Edit without bot flag should have bot=false")

	// Test creating edit with bot flag set to true
	botTrue := true
	editWithBotTrue, err := s.createTestTagEdit(models.OperationEnumCreate, nil, &models.EditInput{
		Operation: models.OperationEnumCreate,
		Bot:       &botTrue,
	})
	assert.NoError(s.t, err)
	assert.True(s.t, editWithBotTrue.Bot, "Edit with bot=true should have bot=true")

	// Query for bot edits and verify we get exactly one
	resultBot, err := s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		IsBot:     &botTrue,
		Page:      1,
		PerPage:   25,
		Direction: models.SortDirectionEnumDesc,
		Sort:      models.EditSortEnumCreatedAt,
	})
	assert.NoError(s.t, err)

	editsResultBot, err := s.resolver.QueryEditsResultType().Edits(s.ctx, resultBot)
	assert.NoError(s.t, err)
	countBot, err := s.resolver.QueryEditsResultType().Count(s.ctx, resultBot)
	assert.NoError(s.t, err)

	assert.Equal(s.t, 1, countBot, "Should have exactly 1 bot edit")
	assert.Equal(s.t, 1, len(editsResultBot), "Should return exactly 1 bot edit")
	assert.Equal(s.t, editWithBotTrue.ID, editsResultBot[0].ID, "Returned bot edit should match the one we created")
	assert.True(s.t, editsResultBot[0].Bot, "Returned edit should have bot=true")
}

func TestBotFlag(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testBotFlag()
}

// testQueryEditsCountWithVoteFilter pins the count against the one filter that
// joins, guarding the assumption that no filter fans out rows.
func (s *editTestRunner) testQueryEditsCountWithVoteFilter() {
	edits := make([]*models.Edit, 3)
	for i := range edits {
		edit, err := s.createTestTagEdit(models.OperationEnumCreate, nil, nil)
		assert.NoError(s.t, err)
		edits[i] = edit
	}

	// Two voters per edit, so a join that failed to scope to the current user
	// would double the count rather than pass unnoticed.
	for range 2 {
		voter, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumVote})
		assert.NoError(s.t, err)
		s.ctx = context.WithValue(s.ctx, auth.ContextUser, auth.FromUser(voter))

		for _, edit := range edits {
			_, err := s.resolver.Mutation().EditVote(s.ctx, models.EditVoteInput{
				ID:   edit.ID,
				Vote: models.VoteTypeEnumAccept,
			})
			assert.NoError(s.t, err)
		}
	}

	voted := models.UserVotedFilterEnumAccept
	result, err := s.resolver.Query().QueryEdits(s.ctx, models.EditQueryInput{
		Voted:   &voted,
		Page:    1,
		PerPage: 25,
	})
	assert.NoError(s.t, err)

	editsResult, err := s.resolver.QueryEditsResultType().Edits(s.ctx, result)
	assert.NoError(s.t, err)
	count, err := s.resolver.QueryEditsResultType().Count(s.ctx, result)
	assert.NoError(s.t, err)

	assert.Equal(s.t, len(edits), count, "Count should match the number of voted edits")
	assert.Equal(s.t, len(edits), len(editsResult))
}

func TestQueryEditsCountWithVoteFilter(t *testing.T) {
	pt := createEditTestRunner(t)
	pt.testQueryEditsCountWithVoteFilter()
}

func TestPendingEditAliases(t *testing.T) {
	s := asAdmin(t)
	studio, err := s.createTestStudio(&models.StudioCreateInput{
		Name: s.generateStudioName(), Aliases: []string{"studio kept", "studio removed"},
	})
	require.NoError(t, err)
	studioID := studio.UUID()
	studioDetails := models.StudioEditDetailsInput{Aliases: []string{"studio kept", "studio added"}}
	studioEdit, err := s.createTestStudioEdit(models.OperationEnumModify, &studioDetails, &models.EditInput{
		ID: &studioID, Operation: models.OperationEnumModify,
	})
	require.NoError(t, err)

	tag, err := s.createTestTag(&models.TagCreateInput{
		Name: s.generateTagName(), Aliases: []string{"tag kept", "tag removed"},
	})
	require.NoError(t, err)
	tagID := tag.UUID()
	tagDetails := models.TagEditDetailsInput{Aliases: []string{"tag kept", "tag added"}}
	tagEdit, err := s.createTestTagEdit(models.OperationEnumModify, &tagDetails, &models.EditInput{
		ID: &tagID, Operation: models.OperationEnumModify,
	})
	require.NoError(t, err)

	type editResult struct {
		Details struct {
			Aliases []string `json:"aliases"`
		} `json:"details"`
	}
	var resp struct {
		Studio editResult `json:"studio"`
		Tag    editResult `json:"tag"`
	}
	err = s.client.Post(fmt.Sprintf(`{
		studio: findEdit(id: "%s") { details { ... on StudioEdit { aliases } } }
		tag: findEdit(id: "%s") { details { ... on TagEdit { aliases } } }
	}`, studioEdit.ID, tagEdit.ID), &resp)
	require.NoError(t, err)
	assert.ElementsMatch(t, studioDetails.Aliases, resp.Studio.Details.Aliases)
	assert.ElementsMatch(t, tagDetails.Aliases, resp.Tag.Details.Aliases)
}
