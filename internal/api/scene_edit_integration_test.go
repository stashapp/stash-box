//go:build integration

package api_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dbtest "github.com/stashapp/stash-box/internal/database/testutil"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/edit"
)

type sceneEditTestRunner struct {
	testRunner
}

func createSceneEditTestRunner(t *testing.T) *sceneEditTestRunner {
	return &sceneEditTestRunner{
		testRunner: *asAdmin(t),
	}
}

func (s *sceneEditTestRunner) testCreateSceneEdit() {
	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()

	edit, err := s.createTestSceneEdit(models.OperationEnumCreate, sceneEditDetailsInput, nil)
	assert.NoError(s.t, err)
	s.verifyCreatedSceneEdit(*sceneEditDetailsInput, edit)
}

func (s *sceneEditTestRunner) verifyCreatedSceneEdit(input models.SceneEditDetailsInput, edit *models.Edit) {
	assert.True(s.t, edit.ID != uuid.Nil, "Expected created edit id to be non-zero")

	s.verifyEditOperation(models.OperationEnumCreate.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumPending.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(false, edit)

	s.verifySceneEditDetails(input, edit)
}

func (s *sceneEditTestRunner) testFindEditById() {
	createdEdit, err := s.createTestSceneEdit(models.OperationEnumCreate, nil, nil)
	assert.NoError(s.t, err)

	edit, err := s.resolver.Query().FindEdit(s.ctx, createdEdit.ID)
	assert.NoError(s.t, err)
	assert.NotNil(s.t, edit, "Did not find edit by id")
}

func (s *sceneEditTestRunner) testModifySceneEdit() {
	existingTitle := "sceneName"
	existingDetails := "sceneDetails"
	existingProductionDate := "2020-03-01"

	sceneCreateInput := models.SceneCreateInput{
		Title:          &existingTitle,
		Details:        &existingDetails,
		Date:           "2020-03-02",
		ProductionDate: &existingProductionDate,
	}
	createdScene, err := s.createTestScene(&sceneCreateInput)
	assert.NoError(s.t, err)

	sceneEditDetailsInput := s.createSceneEditDetailsInput()
	id := createdScene.UUID()
	editInput := models.EditInput{
		Operation: models.OperationEnumModify,
		ID:        &id,
	}

	createdUpdateEdit, err := s.createTestSceneEdit(models.OperationEnumModify, sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	s.verifyUpdatedSceneEdit(createdScene, *sceneEditDetailsInput, createdUpdateEdit)
}

func (s *sceneEditTestRunner) verifyUpdatedSceneEdit(originalScene *sceneOutput, input models.SceneEditDetailsInput, edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumModify.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumPending.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(false, edit)

	s.verifySceneEditDetails(input, edit)
}

func (s *sceneEditTestRunner) verifySceneEditDetails(input models.SceneEditDetailsInput, edit *models.Edit) {
	sceneDetails := s.getEditSceneDetails(edit)

	c := fieldComparator{r: &s.testRunner}
	c.strPtrStrPtr(input.Title, sceneDetails.Title, "Title")
	c.strPtrStrPtr(input.Details, sceneDetails.Details, "Details")
	c.strPtrStrPtr(input.Director, sceneDetails.Director, "Director")
	c.strPtrStrPtr(input.Code, sceneDetails.Code, "Code")
	c.uuidPtrUUIDPtr(input.StudioID, sceneDetails.StudioID, "StudioID")
	c.intPtrIntPtr(input.Duration, sceneDetails.Duration, "Duration")
	c.strPtrStrPtr(input.Date, sceneDetails.Date, "Date")
	c.strPtrStrPtr(input.ProductionDate, sceneDetails.ProductionDate, "ProductionDate")

	assert.Equal(s.t, input.Urls, sceneDetails.AddedUrls)
	assert.Equal(s.t, input.ImageIds, sceneDetails.AddedImages)
	assert.Equal(s.t, input.TagIds, sceneDetails.AddedTags)

	if !comparePerformersInput(input.Performers, sceneDetails.AddedPerformers) {
		s.fieldMismatch(input.Performers, sceneDetails.AddedPerformers, "Performers")
	}
}

func (s *sceneEditTestRunner) verifySceneEdit(input models.SceneEditDetailsInput, scene *models.Scene) {
	resolver := s.resolver.Scene()

	c := fieldComparator{r: &s.testRunner}
	c.strPtrStrPtr(input.Title, scene.Title, "Title")
	c.strPtrStrPtr(input.Details, scene.Details, "Details")
	c.strPtrStrPtr(input.Director, scene.Director, "Director")
	c.strPtrStrPtr(input.Code, scene.Code, "Code")
	c.uuidPtrNullUUID(input.StudioID, scene.StudioID, "StudioID")
	c.intPtrIntPtr(input.Duration, scene.Duration, "Duration")
	c.strPtrStrPtr(input.Date, scene.Date, "Date")
	c.strPtrStrPtr(input.ProductionDate, scene.ProductionDate, "ProductionDate")

	urls, _ := resolver.Urls(s.ctx, scene)
	assert.Equal(s.t, input.Urls, urls)

	images, _ := resolver.Images(s.ctx, scene)
	var imageIds []uuid.UUID
	for _, image := range images {
		imageIds = append(imageIds, image.ID)
	}
	assert.Equal(s.t, input.ImageIds, imageIds)

	tags, _ := resolver.Tags(s.ctx, scene)

	var tagIdObjs []idObject
	for _, t := range tags {
		tagIdObjs = append(tagIdObjs, idObject{ID: t.ID.String()})
	}

	if !compareTags(input.TagIds, tagIdObjs) {
		s.fieldMismatch(input.TagIds, tags, "Tags")
	}

	performers, _ := resolver.Performers(s.ctx, scene)
	var performerIdObjs []performerAppearance
	for _, p := range performers {
		performerIdObjs = append(performerIdObjs, performerAppearance{
			Performer: &idObject{
				ID: p.Performer.ID.String(),
			},
			As: p.As,
		})
	}

	if !comparePerformers(input.Performers, performerIdObjs) {
		s.fieldMismatch(input.Performers, performers, "Performers")
	}
}

func (s *sceneEditTestRunner) testDestroySceneEdit() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	sceneID := createdScene.UUID()

	sceneEditDetailsInput := models.SceneEditDetailsInput{}
	editInput := models.EditInput{
		Operation: models.OperationEnumDestroy,
		ID:        &sceneID,
	}
	destroyEdit, err := s.createTestSceneEdit(models.OperationEnumDestroy, &sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	s.verifyDestroySceneEdit(sceneID, destroyEdit)
}

func (s *sceneEditTestRunner) verifyDestroySceneEdit(sceneID uuid.UUID, edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumDestroy.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumPending.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(false, edit)

	editTarget := s.getEditSceneTarget(edit)
	assert.Equal(s.t, sceneID, editTarget.ID)
}

func (s *sceneEditTestRunner) testMergeSceneEdit() {
	existingName := "sceneName2"
	existingProductionDate := "2020-03-01"
	sceneCreateInput := models.SceneCreateInput{
		Title:          &existingName,
		Date:           "2020-03-02",
		ProductionDate: &existingProductionDate,
	}
	createdPrimaryScene, err := s.createTestScene(&sceneCreateInput)
	assert.NoError(s.t, err)

	createdMergeScene, err := s.createTestScene(nil)

	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()
	id := createdPrimaryScene.UUID()
	mergeSources := []uuid.UUID{createdMergeScene.UUID()}
	editInput := models.EditInput{
		Operation:      models.OperationEnumMerge,
		ID:             &id,
		MergeSourceIds: mergeSources,
	}

	createdMergeEdit, err := s.createTestSceneEdit(models.OperationEnumMerge, sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	s.verifyMergeSceneEdit(createdPrimaryScene, *sceneEditDetailsInput, createdMergeEdit, mergeSources)
}

func (s *sceneEditTestRunner) verifyMergeSceneEdit(originalScene *sceneOutput, input models.SceneEditDetailsInput, edit *models.Edit, inputMergeSources []uuid.UUID) {
	s.verifyEditOperation(models.OperationEnumMerge.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumPending.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(false, edit)

	s.verifySceneEditDetails(input, edit)

	var mergeSources []uuid.UUID
	merges, _ := s.resolver.Edit().MergeSources(s.ctx, edit)
	for i := range merges {
		merge := merges[i].(*models.Scene)
		mergeSources = append(mergeSources, merge.ID)
	}
	assert.Equal(s.t, inputMergeSources, mergeSources)
}

func (s *sceneEditTestRunner) testApplyCreateSceneEdit() {
	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()
	edit, err := s.createTestSceneEdit(models.OperationEnumCreate, sceneEditDetailsInput, nil)
	appliedEdit, err := s.approveEdit(edit.ID)
	assert.NoError(s.t, err)
	s.verifyAppliedSceneCreateEdit(*sceneEditDetailsInput, appliedEdit)
}

func (s *sceneEditTestRunner) verifyAppliedSceneCreateEdit(input models.SceneEditDetailsInput, edit *models.Edit) {
	assert.True(s.t, edit.ID != uuid.Nil)

	s.verifyEditOperation(models.OperationEnumCreate.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumImmediateAccepted.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(true, edit)

	scene := s.getEditSceneTarget(edit)
	s.verifySceneEdit(input, scene)
}

func (s *sceneEditTestRunner) testApplyModifySceneEdit() {
	title := "sceneName3"
	productionDate := "2020-03-01"
	site, err := s.createTestSite(nil)
	assert.NoError(s.t, err)

	sceneCreateInput := models.SceneCreateInput{
		Title: &title,
		Urls: []models.URL{
			{
				URL:    "http://example.org/asd",
				SiteID: site.ID,
			},
		},
		Date:           "2020-03-02",
		ProductionDate: &productionDate,
	}
	createdScene, err := s.createTestScene(&sceneCreateInput)
	assert.NoError(s.t, err)

	// Create edit that replaces all metadata for the scene
	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()
	id := createdScene.UUID()
	editInput := models.EditInput{
		Operation: models.OperationEnumModify,
		ID:        &id,
	}

	createdUpdateEdit, err := s.createTestSceneEdit(models.OperationEnumModify, sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	appliedEdit, err := s.approveEdit(createdUpdateEdit.ID)
	assert.NoError(s.t, err)

	modifiedScene, _ := s.resolver.Query().FindScene(s.ctx, id)
	s.verifyApplyModifySceneEdit(*sceneEditDetailsInput, modifiedScene, appliedEdit)
}

func (s *sceneEditTestRunner) verifyApplyModifySceneEdit(input models.SceneEditDetailsInput, updatedScene *models.Scene, edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumModify.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumImmediateAccepted.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(true, edit)

	s.verifySceneEdit(input, updatedScene)
}

func (s *sceneEditTestRunner) testApplyModifyUnsetSceneEdit() {
	sceneData := s.createFullSceneCreateInput()
	createdScene, err := s.createTestScene(sceneData)
	assert.NoError(s.t, err)

	id := createdScene.UUID()

	var resp struct {
		SceneEdit struct {
			ID string
		}
	}

	s.client.MustPost(fmt.Sprintf(`
		mutation {
			sceneEdit(input: {
				edit: {id: "%v", operation: MODIFY}
				details: { urls: [], director: null }
			}) {
				id
			}
		}
	`, id), &resp)

	edit, _ := s.approveEdit(uuid.FromStringOrNil(resp.SceneEdit.ID))
	s.verifyAppliedSceneEdit(edit)

	var scene struct {
		FindScene struct {
			Director string
			URLs     []models.URL
			Tags     []models.Tag
		}
	}

	s.client.MustPost(fmt.Sprintf(`
		query {
			findScene(id: "%v") {
				director
				urls {
					url
				}
				tags {
				  id
				}
			}
		}
	`, id), &scene)

	assert.Equal(s.t, scene.FindScene.Director, "")
	assert.True(s.t, len(scene.FindScene.URLs) == 0)
	assert.True(s.t, len(scene.FindScene.Tags) == len(sceneData.TagIds))
}

func (s *sceneEditTestRunner) testApplyDestroySceneEdit() {
	// Create a scene with an image and a fingerprint
	image, err := s.createTestImage(600, 400)
	assert.NoError(s.t, err)

	sceneInput := &models.SceneCreateInput{
		Date:     "2020-03-02",
		ImageIds: []uuid.UUID{image.ID},
		Fingerprints: []models.FingerprintEditInput{
			s.generateSceneFingerprint(nil),
		},
	}
	createdScene, err := s.createTestScene(sceneInput)
	assert.NoError(s.t, err)

	sceneID := createdScene.UUID()

	sceneEditDetailsInput := models.SceneEditDetailsInput{}
	editInput := models.EditInput{
		Operation: models.OperationEnumDestroy,
		ID:        &sceneID,
	}
	destroyEdit, err := s.createTestSceneEdit(models.OperationEnumDestroy, &sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)
	appliedEdit, err := s.approveEdit(destroyEdit.ID)
	assert.NoError(s.t, err)

	destroyedScene, _ := s.resolver.Query().FindScene(s.ctx, sceneID)
	s.verifyApplyDestroySceneEdit(destroyedScene, appliedEdit)
}

func (s *sceneEditTestRunner) verifyApplyDestroySceneEdit(destroyedScene *models.Scene, edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumDestroy.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumImmediateAccepted.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(true, edit)

	assert.Equal(s.t, destroyedScene.Deleted, true)

	images, err := s.resolver.Scene().Images(s.ctx, destroyedScene)
	assert.NoError(s.t, err)
	assert.Empty(s.t, images, "destroyed scene should have no images")

	fingerprints, err := s.resolver.Scene().Fingerprints(s.ctx, destroyedScene, nil)
	assert.NoError(s.t, err)
	assert.Empty(s.t, fingerprints, "destroyed scene should have no fingerprints")
}

func (s *sceneEditTestRunner) testApplyMergeSceneEdit() {
	mergeSource1, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	mergeSource2, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	mergeTarget, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()
	mergeSources := []uuid.UUID{
		mergeSource1.UUID(),
		mergeSource2.UUID(),
	}

	id := mergeTarget.UUID()
	editInput := models.EditInput{
		Operation:      models.OperationEnumMerge,
		ID:             &id,
		MergeSourceIds: mergeSources,
	}

	mergeEdit, err := s.createTestSceneEdit(models.OperationEnumMerge, sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	appliedMerge, err := s.approveEdit(mergeEdit.ID)
	assert.NoError(s.t, err)

	s.verifyAppliedMergeSceneEdit(*sceneEditDetailsInput, appliedMerge)
}

func TestSceneMergeRedirectsAndFingerprints(t *testing.T) {
	s := createSceneEditTestRunner(t)
	source, err := s.createTestScene(nil)
	require.NoError(t, err)
	target, err := s.createTestScene(nil)
	require.NoError(t, err)
	final, err := s.createTestScene(nil)
	require.NoError(t, err)

	// The target already has this user's vote for one fingerprint.
	shared := target.Fingerprints[0]
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: source.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      shared.FingerprintHash(),
			Algorithm: shared.Algorithm,
			Duration:  shared.Duration + 1,
		},
	})
	require.NoError(t, err)

	unique := source.Fingerprints[0]
	reporter, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumEdit})
	require.NoError(t, err)
	other := createTestRunner(t, reporter, []models.RoleEnum{models.RoleEnumEdit})
	report := models.FingerprintSubmissionTypeInvalid
	_, err = other.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: source.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      unique.FingerprintHash(),
			Algorithm: unique.Algorithm,
			Duration:  unique.Duration,
		},
		Vote: &report,
	})
	require.NoError(t, err)

	merge := func(from, into uuid.UUID) {
		t.Helper()
		edit, err := s.createTestSceneEdit(models.OperationEnumMerge, nil, &models.EditInput{
			Operation:      models.OperationEnumMerge,
			ID:             &into,
			MergeSourceIds: []uuid.UUID{from},
		})
		require.NoError(t, err)
		_, err = s.approveEdit(edit.ID)
		require.NoError(t, err)
	}
	merge(source.UUID(), target.UUID())
	merge(target.UUID(), final.UUID())

	resolved, err := s.client.findScene(source.UUID())
	require.NoError(t, err)
	require.NotNil(t, resolved)
	assert.Equal(t, final.ID, resolved.ID)
	require.Len(t, resolved.Fingerprints, 3)
	byHash := make(map[string]fingerprint)
	for _, fp := range resolved.Fingerprints {
		byHash[fp.Hash] = fp
	}
	assert.Equal(t, 1, byHash[shared.Hash].Submissions)
	assert.Equal(t, shared.Duration, byHash[shared.Hash].Duration)
	assert.Equal(t, 1, byHash[unique.Hash].Submissions)
	assert.Equal(t, 1, byHash[unique.Hash].Reports)
	assert.Equal(t, unique.Created, byHash[unique.Hash].Created)

	scenes, err := s.client.findScenes([]uuid.UUID{target.UUID(), uuid.Nil, source.UUID(), final.UUID()})
	require.NoError(t, err)
	require.Len(t, scenes, 4)
	assert.Nil(t, scenes[1])
	for _, i := range []int{0, 2, 3} {
		require.NotNil(t, scenes[i])
		assert.Equal(t, final.ID, scenes[i].ID)
	}

	matches, err := s.client.findScenesBySceneFingerprints([][]models.FingerprintQueryInput{{
		{Hash: unique.FingerprintHash(), Algorithm: unique.Algorithm},
	}})
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.Len(t, matches[0], 1)
	assert.Equal(t, final.ID, matches[0][0].ID)

	// A stale form must not create an edit against an already merged ID.
	for _, ids := range [][2]uuid.UUID{{source.UUID(), final.UUID()}, {final.UUID(), source.UUID()}} {
		_, err := s.resolver.Mutation().SceneEdit(s.ctx, models.SceneEditInput{
			Edit: &models.EditInput{
				Operation:      models.OperationEnumMerge,
				ID:             &ids[0],
				MergeSourceIds: []uuid.UUID{ids[1]},
			},
			Details: &models.SceneEditDetailsInput{},
		})
		assert.ErrorIs(t, err, edit.ErrEntityDeleted)
	}
}

func (s *sceneEditTestRunner) verifyAppliedMergeSceneEdit(input models.SceneEditDetailsInput, edit *models.Edit) {
	s.verifyEditOperation(models.OperationEnumMerge.String(), edit)
	s.verifyEditStatus(models.VoteStatusEnumImmediateAccepted.String(), edit)
	s.verifyEditTargetType(models.TargetTypeEnumScene.String(), edit)
	s.verifyEditApplication(true, edit)

	s.verifySceneEditDetails(input, edit)

	merges, _ := s.resolver.Edit().MergeSources(s.ctx, edit)
	for i := range merges {
		scene := merges[i].(*models.Scene)
		assert.Equal(s.t, scene.Deleted, true)
	}
}

func (s *sceneEditTestRunner) testQueryExistingScene() {
	studio, err := s.createTestStudio(nil)
	assert.NoError(s.t, err)
	sceneEditDetailsInput := s.createFullSceneEditDetailsInput()
	sceneEditDetailsInput.Fingerprints = []models.FingerprintInput{{
		Hash:      models.FingerprintHash(0xa5d),
		Algorithm: models.FingerprintAlgorithmPhash,
		Duration:  123,
	}}
	studioID := studio.UUID()
	sceneEditDetailsInput.StudioID = &studioID

	edit, err := s.createTestSceneEdit(models.OperationEnumCreate, sceneEditDetailsInput, nil)
	assert.NoError(s.t, err)

	var resp struct {
		QueryExistingScene struct {
			Edits []struct {
				ID string
			}
		}
	}

	s.client.MustPost(fmt.Sprintf(`
		query {
			queryExistingScene(input: {
				title: "%v"
				studio_id: "%v"
				fingerprints: [{
				  duration: 123
					hash: "%v"
					algorithm: %v
				}]
			}) {
			  edits {
					id
				}
			}
		}
	`, *sceneEditDetailsInput.Title, sceneEditDetailsInput.StudioID, sceneEditDetailsInput.Fingerprints[0].Hash, sceneEditDetailsInput.Fingerprints[0].Algorithm), &resp)
	assert.True(s.t, len(resp.QueryExistingScene.Edits) > 0)

	_, err = s.resolver.Mutation().CancelEdit(s.ctx, models.CancelEditInput{
		ID: edit.ID,
	})
	assert.NoError(s.t, err)

	s.client.MustPost(fmt.Sprintf(`
		query {
			queryExistingScene(input: {
				title: "%v"
				studio_id: "%v"
				fingerprints: [{
				  duration: 123
					hash: "%v"
					algorithm: %v
				}]
			}) {
			  edits {
					id
				}
			}
		}
	`, *sceneEditDetailsInput.Title, sceneEditDetailsInput.StudioID, sceneEditDetailsInput.Fingerprints[0].Hash, sceneEditDetailsInput.Fingerprints[0].Algorithm), &resp)
	assert.True(s.t, len(resp.QueryExistingScene.Edits) == 0)
}

func (s *sceneEditTestRunner) testSceneEditUpdate() {
	// Create a pending edit
	sceneEditDetailsInput := s.createSceneEditDetailsInput()
	createdEdit, err := s.createTestSceneEdit(models.OperationEnumCreate, sceneEditDetailsInput, nil)
	assert.NoError(s.t, err)

	// Update the edit with new details
	newTitle := "Updated Title"
	updatedDetails := models.SceneEditDetailsInput{
		Title: &newTitle,
	}

	editID := createdEdit.ID
	updatedEdit, err := s.resolver.Mutation().SceneEditUpdate(s.ctx, createdEdit.ID, models.SceneEditInput{
		Edit:    &models.EditInput{ID: &editID},
		Details: &updatedDetails,
	})
	assert.NoError(s.t, err, "Error updating scene edit")

	// Verify the edit was updated
	assert.Equal(s.t, createdEdit.ID, updatedEdit.ID, "Edit ID should not change")
	assert.NotNil(s.t, updatedEdit, "Updated edit should not be nil")
}

func (s *sceneEditTestRunner) testSceneEditUpdateAfterAcceptance() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	sceneEditDetailsInput := s.createSceneEditDetailsInput()
	id := createdScene.UUID()
	editInput := models.EditInput{
		Operation: models.OperationEnumModify,
		ID:        &id,
	}

	createdEdit, err := s.createTestSceneEdit(models.OperationEnumModify, sceneEditDetailsInput, &editInput)
	assert.NoError(s.t, err)

	_, err = s.approveEdit(createdEdit.ID)
	assert.NoError(s.t, err)

	// Update submitted from a stale form, after the edit was accepted
	newTitle := "Updated After Acceptance"
	editID := createdEdit.ID
	_, err = s.resolver.Mutation().SceneEditUpdate(s.ctx, editID, models.SceneEditInput{
		Edit:    &models.EditInput{ID: &editID, Operation: models.OperationEnumModify},
		Details: &models.SceneEditDetailsInput{Title: &newTitle},
	})
	assert.ErrorContains(s.t, err, "only pending edits can be updated")

	// The accepted edit must remain untouched
	refetchedEdit, err := s.resolver.Query().FindEdit(s.ctx, editID)
	assert.NoError(s.t, err)
	s.verifyEditStatus(models.VoteStatusEnumImmediateAccepted.String(), refetchedEdit)
	s.verifyEditApplication(true, refetchedEdit)
	s.verifySceneEditDetails(*sceneEditDetailsInput, refetchedEdit)
}

func TestCreateSceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testCreateSceneEdit()
}

func TestModifySceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testModifySceneEdit()
}

func TestDestroySceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testDestroySceneEdit()
}

func TestMergeSceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testMergeSceneEdit()
}

func TestApplyCreateSceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testApplyCreateSceneEdit()
}

func TestApplyModifySceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testApplyModifySceneEdit()
}

func TestApplyModifyUnsetSceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testApplyModifyUnsetSceneEdit()
}

func TestApplyDestroySceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testApplyDestroySceneEdit()
}

func TestApplyMergeSceneEdit(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testApplyMergeSceneEdit()
}

func TestQueryExistingScene(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testQueryExistingScene()
}

func TestSceneEditUpdate(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testSceneEditUpdate()
}

func TestSceneEditUpdateAfterAcceptance(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testSceneEditUpdateAfterAcceptance()
}

func TestSceneEditDeletedImageReturnsNull(t *testing.T) {
	pt := createSceneEditTestRunner(t)
	pt.testSceneEditDeletedImageReturnsNull()
}

// testSceneEditDeletedImageReturnsNull verifies that an edit referencing an
// image that no longer exists (e.g. pruned as an orphan after the edit was
// created) returns a null entry in added_images, preserving the position of
// the deleted image so the frontend can render its deleted-image placeholder.
func (s *sceneEditTestRunner) testSceneEditDeletedImageReturnsNull() {
	// insert two images directly so they don't go through the image service
	// (which would stage a file download / need libvips)
	keptID := uuid.Must(uuid.NewV4())
	prunedID := uuid.Must(uuid.NewV4())
	keptURL := "http://example.org/kept.jpg"
	prunedURL := "http://example.org/pruned.jpg"
	imgSvc := dbtest.Factory().Image()
	err := imgSvc.WithTxn(func(q *queries.Queries) error {
		_, err := q.CreateImage(s.ctx, queries.CreateImageParams{
			ID: keptID, Url: &keptURL, Width: 100, Height: 100, Checksum: "kept-checksum",
		})
		if err != nil {
			return err
		}
		_, err = q.CreateImage(s.ctx, queries.CreateImageParams{
			ID: prunedID, Url: &prunedURL, Width: 100, Height: 100, Checksum: "pruned-checksum",
		})
		return err
	})
	assert.NoError(s.t, err)

	title := s.generateSceneName()
	input := models.SceneEditDetailsInput{
		Title:    &title,
		ImageIds: []uuid.UUID{keptID, prunedID},
	}
	edit, err := s.createTestSceneEdit(models.OperationEnumCreate, &input, nil)
	assert.NoError(s.t, err)

	// prune the image after the edit was created
	err = imgSvc.WithTxn(func(q *queries.Queries) error {
		return q.DeleteImage(s.ctx, prunedID)
	})
	assert.NoError(s.t, err)

	var resp struct {
		FindEdit struct {
			Details *struct {
				AddedImages []*idObject `json:"added_images"`
			} `json:"details"`
		} `json:"findEdit"`
	}
	q := fmt.Sprintf(`
		query {
			findEdit(id: "%s") {
				details {
					... on SceneEdit {
						added_images { id }
					}
				}
			}
		}`, edit.ID)

	err = s.client.Post(q, &resp)
	assert.NoError(s.t, err)
	if !assert.NotNil(s.t, resp.FindEdit.Details) {
		return
	}
	if !assert.Len(s.t, resp.FindEdit.Details.AddedImages, 2) {
		return
	}
	if !assert.NotNil(s.t, resp.FindEdit.Details.AddedImages[0]) {
		return
	}
	assert.Equal(s.t, keptID.String(), resp.FindEdit.Details.AddedImages[0].ID)
	assert.Nil(s.t, resp.FindEdit.Details.AddedImages[1])
}
