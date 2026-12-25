//go:build integration

package api_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/dataloader"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sceneTestRunner struct {
	testRunner
}

func createSceneTestRunner(t *testing.T) *sceneTestRunner {
	return &sceneTestRunner{
		testRunner: *asAdmin(t),
	}
}

func (s *sceneTestRunner) testCreateScene() {
	title := "Title"
	details := "Details"
	date := "2003-02-01"
	production_date := "2003-03-09"

	performer, _ := s.createTestPerformer(nil)
	studio, _ := s.createTestStudio(nil)
	tag, _ := s.createTestTag(nil)
	site, _ := s.createTestSite(nil)

	performerID := performer.UUID()
	studioID := studio.UUID()
	tagID := tag.UUID()

	performerAlias := "alias"

	input := models.SceneCreateInput{
		Title:          &title,
		Details:        &details,
		Date:           date,
		ProductionDate: &production_date,
		Fingerprints: []models.FingerprintEditInput{
			s.generateSceneFingerprint(nil),
		},
		StudioID: &studioID,
		Performers: []models.PerformerAppearanceInput{
			{
				PerformerID: performerID,
				As:          &performerAlias,
			},
		},
		Urls: []models.URL{
			{
				URL:    "URL",
				SiteID: site.ID,
			},
		},
		TagIds: []uuid.UUID{
			tagID,
		},
	}

	scene, err := s.client.createScene(input)
	assert.NoError(s.t, err)

	s.verifyCreatedScene(input, scene)
}

func (s *sceneTestRunner) verifyCreatedScene(input models.SceneCreateInput, scene *sceneOutput) {
	// ensure basic attributes are set correctly
	assert.True(s.t, scene.ID != "", "Expected created scene id to be non-zero")

	assert.Equal(s.t, scene.Title, input.Title)
	assert.Equal(s.t, scene.Details, input.Details)

	s.compareSiteURLs(input.Urls, scene.Urls)

	assert.True(s.t, bothNil(scene.Date, input.Date) || (!oneNil(scene.Date, input.Date) && input.Date == *scene.Date))
	assert.True(s.t, bothNil(scene.ProductionDate, input.ProductionDate) || (!oneNil(scene.ProductionDate, input.ProductionDate) && *input.ProductionDate == *scene.ProductionDate))
	assert.True(s.t, compareFingerprints(input.Fingerprints, scene.Fingerprints))
	assert.True(s.t, comparePerformers(input.Performers, scene.Performers))
	assert.True(s.t, compareTags(input.TagIds, scene.Tags))
}

func (s *sceneTestRunner) testFindSceneById() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	scene, err := s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err)

	// ensure returned scene is not nil
	assert.NotNil(s.t, scene, "Did not find scene by id")

	// ensure values were set
	assert.Equal(s.t, *createdScene.Title, *scene.Title)
}

func (s *sceneTestRunner) testUpdateScene() {
	title := "Title"
	details := "Details"
	date := "2003-02-01"
	production_date := "2003-01-30"

	performer, _ := s.createTestPerformer(nil)
	studio, _ := s.createTestStudio(nil)
	tag, _ := s.createTestTag(nil)
	site, _ := s.createTestSite(nil)

	performerID := performer.UUID()
	studioID := studio.UUID()
	tagID := tag.UUID()

	performerAlias := "alias"

	input := models.SceneCreateInput{
		Title:          &title,
		Details:        &details,
		Date:           date,
		ProductionDate: &production_date,
		Fingerprints: []models.FingerprintEditInput{
			// fingerprint that will be kept
			s.generateSceneFingerprint([]uuid.UUID{
				userDB.none.ID,
				userDB.admin.ID,
			}),
			// fingerprint that will be removed
			s.generateSceneFingerprint(nil),
		},
		StudioID: &studioID,
		Performers: []models.PerformerAppearanceInput{
			{
				PerformerID: performerID,
				As:          &performerAlias,
			},
		},
		Urls: []models.URL{
			{
				URL:    "URL",
				SiteID: site.ID,
			},
		},
		TagIds: []uuid.UUID{
			tagID,
		},
	}

	createdScene, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	newTitle := "NewTitle"
	newDetails := "NewDetails"
	newDate := "2001-02-03"
	newProductionDate := "2001-02-01"

	performer, _ = s.createTestPerformer(nil)
	studio, _ = s.createTestStudio(nil)
	tag, _ = s.createTestTag(nil)
	site, _ = s.createTestSite(nil)

	performerID = performer.UUID()
	studioID = studio.UUID()
	tagID = tag.UUID()

	performerAlias = "updatedAlias"

	sceneID := createdScene.UUID()
	updateInput := models.SceneUpdateInput{
		ID:             sceneID,
		Title:          &newTitle,
		Details:        &newDetails,
		Date:           &newDate,
		ProductionDate: &newProductionDate,
		Fingerprints: []models.FingerprintEditInput{
			input.Fingerprints[0],
			s.generateSceneFingerprint(nil),
		},
		Performers: []models.PerformerAppearanceInput{
			{
				PerformerID: performerID,
				As:          &performerAlias,
			},
		},
		Urls: []models.URL{
			{
				URL:    "URL",
				SiteID: site.ID,
			},
		},
		StudioID: &studioID,
		TagIds: []uuid.UUID{
			tagID,
		},
	}

	scene, err := s.client.updateScene(updateInput)
	assert.NoError(s.t, err)

	s.verifyUpdatedScene(updateInput, scene)

	// ensure fingerprint changes were enacted
	s.verifyUpdatedFingerprints(input.Fingerprints, updateInput.Fingerprints, scene)

	// ensure submissions count was maintained
	originalFP := input.Fingerprints[0]
	foundFP := false
	for _, f := range scene.Fingerprints {
		if originalFP.Algorithm == f.Algorithm && originalFP.Hash.Hex() == f.Hash {
			foundFP = true
			assert.Equal(s.t, f.Submissions, 2, "Incorrect fingerprint submissions count")
		}
	}

	assert.True(s.t, foundFP, "Could not find original fingerprint")
}

func (s *sceneTestRunner) verifyUpdatedScene(input models.SceneUpdateInput, scene *sceneOutput) {
	// ensure basic attributes are set correctly
	assert.Equal(s.t, scene.Title, input.Title)
	assert.Equal(s.t, scene.Details, input.Details)

	assert.True(s.t, bothNil(scene.Date, input.Date) || (!oneNil(scene.Date, input.Date) && *scene.Date == *input.Date))
	assert.True(s.t, bothNil(scene.ProductionDate, input.ProductionDate) || (!oneNil(scene.ProductionDate, input.ProductionDate) && *scene.ProductionDate == *input.ProductionDate))

	s.compareSiteURLs(input.Urls, scene.Urls)

	assert.True(s.t, comparePerformers(input.Performers, scene.Performers))
	assert.True(s.t, compareTags(input.TagIds, scene.Tags))
}

func (s *sceneTestRunner) verifyUpdatedFingerprints(original, updated []models.FingerprintEditInput, scene *sceneOutput) {
	hashExists := func(h models.FingerprintEditInput, vs []models.FingerprintEditInput) bool {
		for _, v := range vs {
			if h.Algorithm == v.Algorithm && h.Hash == v.Hash {
				return true
			}
		}

		return false
	}

	inOutput := func(h models.FingerprintEditInput) bool {
		for _, hh := range scene.Fingerprints {
			if hh.Algorithm == h.Algorithm && hh.Hash == h.Hash.Hex() {
				return true
			}
		}

		return false
	}

	for _, o := range original {
		// find in updated
		if hashExists(o, updated) {
			// exists, so ensure hash exists in output
			assert.True(s.t, inOutput(o), "existing hash s missing in output")
		} else {
			// not exists, ensure not in output
			assert.True(s.t, !inOutput(o), "removed hash %s still in output")
		}
	}

	for _, u := range updated {
		// find in original
		if !hashExists(u, original) {
			// new hash, ensure in output
			assert.True(s.t, inOutput(u), "new hash missing in output")
		}
	}
}

func (s *sceneTestRunner) testDestroyScene() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	sceneID := createdScene.UUID()

	destroyed, err := s.client.destroyScene(models.SceneDestroyInput{
		ID: sceneID,
	})
	assert.NoError(s.t, err, "Error destroying scene")
	assert.True(s.t, destroyed, "Scene was not destroyed")

	// ensure cannot find scene
	foundScene, err := s.client.findScene(sceneID)
	assert.NoError(s.t, err, "Error finding scene after destroying")
	assert.Nil(s.t, foundScene, "Found scene after destruction")

	// TODO - ensure scene was not removed
}

func (s *sceneTestRunner) testSubmitFingerprint() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	fp := s.generateSceneFingerprint(nil)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	scene, err := s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err, "Error finding scene")

	// verify created fingerprint
	expected := fingerprint{
		Hash:        fp.Hash.Hex(),
		Algorithm:   fp.Algorithm,
		Duration:    fp.Duration,
		Submissions: 1,
	}
	actualFP := scene.Fingerprints[1]
	actual := fingerprint{
		Hash:        actualFP.Hash,
		Algorithm:   actualFP.Algorithm,
		Duration:    actualFP.Duration,
		Submissions: actualFP.Submissions,
	}
	assert.Equal(s.t, actual, expected)

	// submit the same fingerprint - should not add and should not error
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")
}

func (s *sceneTestRunner) testSubmitFingerprintUnmatch() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	unmatch := true
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      createdScene.Fingerprints[0].FingerprintHash(),
			Algorithm: createdScene.Fingerprints[0].Algorithm,
			Duration:  createdScene.Fingerprints[0].Duration,
		},
		Unmatch: &unmatch,
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	scene, err := s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err)

	assert.True(s.t, len(scene.Fingerprints) == 0)
}

func (s *sceneTestRunner) testSubmitFingerprintModify() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	fp := s.generateSceneFingerprint(nil)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
			UserIds: []uuid.UUID{
				userDB.edit.ID,
				userDB.none.ID,
				userDB.read.ID,
			},
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	scene, err := s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err)

	// verify created fingerprint
	expected := fingerprint{
		Hash:        fp.Hash.Hex(),
		Algorithm:   fp.Algorithm,
		Duration:    fp.Duration,
		Submissions: 3,
	}
	actualFP := scene.Fingerprints[0]
	actual := fingerprint{
		Hash:        actualFP.Hash,
		Algorithm:   actualFP.Algorithm,
		Duration:    actualFP.Duration,
		Submissions: actualFP.Submissions,
	}
	assert.Equal(s.t, actual, expected)

	// submit the same fingerprint - should add
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	scene, err = s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err)

	expected.Submissions = 4
	actual.Submissions = scene.Fingerprints[0].Submissions

	assert.Equal(s.t, actual, expected)
}

func (s *sceneTestRunner) testSubmitFingerprintUnmatchModify() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	fp := s.generateSceneFingerprint(nil)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
			UserIds: []uuid.UUID{
				userDB.edit.ID,
				userDB.none.ID,
				userDB.read.ID,
			},
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	unmatch := true
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: createdScene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
			UserIds: []uuid.UUID{
				userDB.edit.ID,
			},
		},
		Unmatch: &unmatch,
	})
	assert.NoError(s.t, err, "Error submitting fingerprint")

	scene, err := s.client.findScene(createdScene.UUID())
	assert.NoError(s.t, err)

	expected := fingerprint{
		Hash:        fp.Hash.Hex(),
		Algorithm:   fp.Algorithm,
		Duration:    fp.Duration,
		Submissions: 2,
	}
	actualFP := scene.Fingerprints[0]
	actual := fingerprint{
		Hash:        actualFP.Hash,
		Algorithm:   actualFP.Algorithm,
		Duration:    actualFP.Duration,
		Submissions: actualFP.Submissions,
	}
	assert.Equal(s.t, actual, expected)
}

func (s *sceneTestRunner) verifyQueryScenesResult(filter models.SceneQueryInput, ids []uuid.UUID) {
	s.t.Helper()

	filter.Page = 1
	filter.PerPage = 10
	filter.Sort = models.SceneSortEnumTitle
	filter.Direction = models.SortDirectionEnumAsc

	results, err := s.client.queryScenes(filter)
	assert.NoError(s.t, err)

	assert.Equal(s.t, results.Count, len(ids))

	for _, id := range ids {
		found := false
		for _, scene := range results.Scenes {
			if scene.ID == id.String() {
				found = true
				break
			}
		}

		assert.True(s.t, found, "Missing scene")
	}
}

func (s *sceneTestRunner) verifyInvalidModifier(filter models.SceneQueryInput) {
	s.t.Helper()

	filter.Page = 1
	filter.PerPage = 10

	resolver, _ := s.resolver.Query().QueryScenes(s.ctx, filter)
	_, err := s.resolver.QueryScenesResultType().Scenes(s.ctx, resolver)
	assert.ErrorContains(s.t, err, "unsupported modifier")
}

func (s *sceneTestRunner) testQueryScenesByID() {
	prefix := "testQueryScenesByID_"
	scene1Title := prefix + "scene1Title"
	scene2Title := prefix + "scene2Title"
	scene3Title := prefix + "scene3Title"

	input := models.SceneCreateInput{
		Title: &scene1Title,
		Date:  "2020-03-02",
	}

	scene1, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.Title = &scene2Title
	scene2, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.Title = &scene3Title
	scene3, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()

	// Scope every query to these three scenes, since the modifiers below match
	// against the whole database.
	filter := models.SceneQueryInput{
		Title: &prefix,
		ID: &models.MultiIDCriterionInput{
			Value:    []uuid.UUID{scene1ID},
			Modifier: models.CriterionModifierIncludes,
		},
	}

	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID})

	filter.ID.Value = []uuid.UUID{scene1ID, scene3ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.ID.Modifier = models.CriterionModifierExcludes
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID})

	filter.ID.Value = []uuid.UUID{scene1ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID, scene3ID})

	filter.ID.Modifier = models.CriterionModifierEquals
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID})

	filter.ID.Modifier = models.CriterionModifierNotEquals
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID, scene3ID})

	// test invalid modifiers. scenes.id is never null, so the null checks do
	// not apply here.
	filter.ID.Modifier = models.CriterionModifierIsNull
	s.verifyInvalidModifier(filter)

	filter.ID.Modifier = models.CriterionModifierNotNull
	s.verifyInvalidModifier(filter)

	filter.ID.Modifier = models.CriterionModifierIncludesAll
	s.verifyInvalidModifier(filter)

	filter.ID.Modifier = models.CriterionModifierGreaterThan
	s.verifyInvalidModifier(filter)
}

func (s *sceneTestRunner) testQueryScenesByStudio() {
	studio1, _ := s.createTestStudio(nil)
	studio2, _ := s.createTestStudio(nil)

	studio1ID := studio1.UUID()
	studio2ID := studio2.UUID()

	prefix := "testQueryScenesByStudio_"
	scene1Title := prefix + "scene1Title"
	scene2Title := prefix + "scene2Title"
	scene3Title := prefix + "scene3Title"

	input := models.SceneCreateInput{
		StudioID: &studio1ID,
		Title:    &scene1Title,
		Date:     "2020-03-02",
	}

	scene1, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.StudioID = &studio2ID
	input.Title = &scene2Title
	scene2, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.StudioID = nil
	input.Title = &scene3Title
	scene3, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()

	// test equals
	filter := models.SceneQueryInput{
		Studios: &models.MultiIDCriterionInput{
			Value:    []uuid.UUID{studio1ID},
			Modifier: models.CriterionModifierEquals,
		},
	}

	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID})

	filter.Studios.Modifier = models.CriterionModifierNotEquals
	filter.Title = &scene2Title
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID})

	filter.Studios.Modifier = models.CriterionModifierIsNull
	filter.Title = &scene3Title
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	filter.Studios.Modifier = models.CriterionModifierNotNull
	filter.Title = &scene1Title
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID})

	filter.Studios.Modifier = models.CriterionModifierIncludes
	filter.Studios.Value = []uuid.UUID{studio1ID, studio2ID}
	filter.Title = nil
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene2ID})

	filter.Studios.Modifier = models.CriterionModifierExcludes
	filter.Studios.Value = []uuid.UUID{studio1ID}
	filter.Title = &scene2Title
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID})

	// test invalid modifiers
	filter.Studios.Modifier = models.CriterionModifierGreaterThan
	s.verifyInvalidModifier(filter)

	filter.Studios.Modifier = models.CriterionModifierLessThan
	s.verifyInvalidModifier(filter)

	filter.Studios.Modifier = models.CriterionModifierIncludesAll
	s.verifyInvalidModifier(filter)
}

func (s *sceneTestRunner) testQueryScenesByFingerprint() {
	prefix := "testQueryScenesByFingerprint_"
	scene1Title := prefix + "scene1Title"
	scene2Title := prefix + "scene2Title"
	scene3Title := prefix + "scene3Title"
	// A scene with no fingerprints at all, which excludes must still return.
	scene4Title := prefix + "scene4Title"

	fpA := s.generateSceneFingerprint(nil)
	fpB := s.generateSceneFingerprint(nil)

	scene1, err := s.createTestScene(&models.SceneCreateInput{
		Title:        &scene1Title,
		Date:         "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{fpA},
	})
	assert.NoError(s.t, err)

	scene2, err := s.createTestScene(&models.SceneCreateInput{
		Title:        &scene2Title,
		Date:         "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{fpB},
	})
	assert.NoError(s.t, err)

	scene3, err := s.createTestScene(&models.SceneCreateInput{
		Title:        &scene3Title,
		Date:         "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{fpA, fpB},
	})
	assert.NoError(s.t, err)

	scene4, err := s.createTestScene(&models.SceneCreateInput{
		Title:        &scene4Title,
		Date:         "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{},
	})
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()
	scene4ID := scene4.UUID()

	hashA := fpA.Hash.Hex()
	hashB := fpB.Hash.Hex()

	// Scope every query to these three scenes, since the modifiers below match
	// against the whole database.
	filter := models.SceneQueryInput{
		Title: &prefix,
		Fingerprints: &models.MultiStringCriterionInput{
			Value:    []string{hashA},
			Modifier: models.CriterionModifierIncludes,
		},
	}

	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.Fingerprints.Value = []string{hashA, hashB}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene2ID, scene3ID})

	filter.Fingerprints.Modifier = models.CriterionModifierExcludes
	filter.Fingerprints.Value = []string{hashA}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID, scene4ID})

	filter.Fingerprints.Value = []string{hashA, hashB}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene4ID})

	filter.Fingerprints.Modifier = models.CriterionModifierIncludesAll
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	filter.Fingerprints.Value = []string{hashB}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID, scene3ID})

	// test invalid modifiers
	filter.Fingerprints.Value = []string{hashA}
	filter.Fingerprints.Modifier = models.CriterionModifierEquals
	s.verifyInvalidModifier(filter)

	filter.Fingerprints.Modifier = models.CriterionModifierNotEquals
	s.verifyInvalidModifier(filter)

	filter.Fingerprints.Modifier = models.CriterionModifierIsNull
	s.verifyInvalidModifier(filter)

	filter.Fingerprints.Modifier = models.CriterionModifierGreaterThan
	s.verifyInvalidModifier(filter)
}

func (s *sceneTestRunner) testQueryScenesByPerformer() {
	performer1, _ := s.createTestPerformer(nil)
	performer2, _ := s.createTestPerformer(nil)

	performer1ID := performer1.UUID()
	performer2ID := performer2.UUID()

	prefix := "testQueryScenesByPerformer_"
	scene1Title := prefix + "scene1Title"
	scene2Title := prefix + "scene2Title"
	scene3Title := prefix + "scene3Title"

	input := models.SceneCreateInput{
		Performers: []models.PerformerAppearanceInput{
			{
				PerformerID: performer1ID,
			},
		},
		Title: &scene1Title,
		Date:  "2020-03-02",
	}

	scene1, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.Performers[0].PerformerID = performer2ID
	input.Title = &scene2Title
	scene2, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.Performers = append(input.Performers, models.PerformerAppearanceInput{
		PerformerID: performer1ID,
	})
	input.Title = &scene3Title
	scene3, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()

	titleSearch := prefix
	filter := models.SceneQueryInput{
		Performers: &models.MultiIDCriterionInput{
			Value:    []uuid.UUID{performer1ID},
			Modifier: models.CriterionModifierIncludes,
		},
		Title: &titleSearch,
	}

	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.Performers.Modifier = models.CriterionModifierExcludes
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID})

	filter.Performers.Modifier = models.CriterionModifierIncludesAll
	filter.Performers.Value = append(filter.Performers.Value, performer2ID)
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	// a repeated id must behave as if it were given once
	filter.Performers.Value = []uuid.UUID{performer1ID, performer1ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.Performers.Value = []uuid.UUID{performer1ID, performer1ID, performer2ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	// test INCLUDES with multiple performers - scene3 has both performers and should appear only once
	filter.Performers.Modifier = models.CriterionModifierIncludes
	filter.Performers.Value = []uuid.UUID{performer1ID, performer2ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene2ID, scene3ID})

	// test invalid modifiers
	filter.Performers.Modifier = models.CriterionModifierGreaterThan
	s.verifyInvalidModifier(filter)

	filter.Performers.Modifier = models.CriterionModifierLessThan
	s.verifyInvalidModifier(filter)

	filter.Performers.Modifier = models.CriterionModifierEquals
	s.verifyInvalidModifier(filter)

	filter.Performers.Modifier = models.CriterionModifierNotEquals
	s.verifyInvalidModifier(filter)

	filter.Performers.Modifier = models.CriterionModifierIsNull
	s.verifyInvalidModifier(filter)

	filter.Performers.Modifier = models.CriterionModifierNotNull
	s.verifyInvalidModifier(filter)
}

func (s *sceneTestRunner) testQueryScenesByTag() {
	tag1, _ := s.createTestTag(nil)
	tag2, _ := s.createTestTag(nil)

	tag1ID := tag1.UUID()
	tag2ID := tag2.UUID()

	prefix := "testQueryScenesByTag_"
	scene1Title := prefix + "scene1Title"
	scene2Title := prefix + "scene2Title"
	scene3Title := prefix + "scene3Title"

	input := models.SceneCreateInput{
		TagIds: []uuid.UUID{
			tag1ID,
		},
		Title: &scene1Title,
		Date:  "2020-03-02",
	}

	scene1, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.TagIds[0] = tag2ID
	input.Title = &scene2Title
	scene2, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	input.TagIds = append(input.TagIds, tag1ID)
	input.Title = &scene3Title
	scene3, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()

	titleSearch := prefix
	filter := models.SceneQueryInput{
		Tags: &models.MultiIDCriterionInput{
			Value:    []uuid.UUID{tag1ID},
			Modifier: models.CriterionModifierIncludes,
		},
		Title: &titleSearch,
	}

	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.Tags.Modifier = models.CriterionModifierExcludes
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene2ID})

	filter.Tags.Modifier = models.CriterionModifierIncludesAll
	filter.Tags.Value = append(filter.Tags.Value, tag2ID)
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	// a repeated id must behave as if it were given once
	filter.Tags.Value = []uuid.UUID{tag1ID, tag1ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene3ID})

	filter.Tags.Value = []uuid.UUID{tag1ID, tag1ID, tag2ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene3ID})

	// test INCLUDES with multiple tags - scene3 has both tags and should appear only once
	filter.Tags.Modifier = models.CriterionModifierIncludes
	filter.Tags.Value = []uuid.UUID{tag1ID, tag2ID}
	s.verifyQueryScenesResult(filter, []uuid.UUID{scene1ID, scene2ID, scene3ID})

	// test invalid modifiers
	filter.Tags.Modifier = models.CriterionModifierGreaterThan
	s.verifyInvalidModifier(filter)

	filter.Tags.Modifier = models.CriterionModifierLessThan
	s.verifyInvalidModifier(filter)

	filter.Tags.Modifier = models.CriterionModifierEquals
	s.verifyInvalidModifier(filter)

	filter.Tags.Modifier = models.CriterionModifierNotEquals
	s.verifyInvalidModifier(filter)

	filter.Tags.Modifier = models.CriterionModifierIsNull
	s.verifyInvalidModifier(filter)

	filter.Tags.Modifier = models.CriterionModifierNotNull
	s.verifyInvalidModifier(filter)
}

func (s *sceneTestRunner) testQueryScenesByCode() {
	prefix := "testQueryScenesByCode_"

	code1 := "ABC-001"
	code2 := "ABC-002"
	code3 := "XYZ-001"
	title1 := prefix + "scene1"
	title2 := prefix + "scene2"
	title3 := prefix + "scene3"
	title4 := prefix + "scene4"

	scene1, err := s.createTestScene(&models.SceneCreateInput{Title: &title1, Code: &code1, Date: "2020-01-01"})
	assert.NoError(s.t, err)
	scene2, err := s.createTestScene(&models.SceneCreateInput{Title: &title2, Code: &code2, Date: "2020-01-02"})
	assert.NoError(s.t, err)
	scene3, err := s.createTestScene(&models.SceneCreateInput{Title: &title3, Code: &code3, Date: "2020-01-03"})
	assert.NoError(s.t, err)
	scene4, err := s.createTestScene(&models.SceneCreateInput{Title: &title4, Date: "2020-01-04"})
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()
	scene3ID := scene3.UUID()
	scene4ID := scene4.UUID()

	titleSearch := prefix

	// EQUALS - exact match
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Value: code1, Modifier: models.CriterionModifierEquals},
		Title: &titleSearch,
	}, []uuid.UUID{scene1ID})

	// NOT_EQUALS
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Value: code1, Modifier: models.CriterionModifierNotEquals},
		Title: &titleSearch,
	}, []uuid.UUID{scene2ID, scene3ID})

	// INCLUDES - partial match on "ABC" returns scene1 and scene2
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Value: "ABC", Modifier: models.CriterionModifierIncludes},
		Title: &titleSearch,
	}, []uuid.UUID{scene1ID, scene2ID})

	// INCLUDES - partial match on "001" returns scene1 and scene3
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Value: "001", Modifier: models.CriterionModifierIncludes},
		Title: &titleSearch,
	}, []uuid.UUID{scene1ID, scene3ID})

	// IS_NULL - only scene without code
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Modifier: models.CriterionModifierIsNull},
		Title: &titleSearch,
	}, []uuid.UUID{scene4ID})

	// NOT_NULL - all scenes with a code
	s.verifyQueryScenesResult(models.SceneQueryInput{
		Code:  &models.StringCriterionInput{Modifier: models.CriterionModifierNotNull},
		Title: &titleSearch,
	}, []uuid.UUID{scene1ID, scene2ID, scene3ID})
}

func (s *sceneTestRunner) testQueryScenesByText() {
	title1 := "Midnight Express Rendezvous"
	title2 := "Midnight Garden Party"
	title3 := "Autumn Harvest Festival"

	scene1, err := s.createTestScene(&models.SceneCreateInput{Title: &title1, Date: "2020-01-01"})
	assert.NoError(s.t, err)
	scene2, err := s.createTestScene(&models.SceneCreateInput{Title: &title2, Date: "2020-01-02"})
	assert.NoError(s.t, err)
	_, err = s.createTestScene(&models.SceneCreateInput{Title: &title3, Date: "2020-01-03"})
	assert.NoError(s.t, err)

	scene1ID := scene1.UUID()
	scene2ID := scene2.UUID()

	// Single token matches every scene carrying it
	shared := "Midnight"
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &shared}, []uuid.UUID{scene1ID, scene2ID})

	// All tokens must be present
	full := title1
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &full}, []uuid.UUID{scene1ID})

	// Tokens match regardless of order or adjacency
	reordered := "Rendezvous Midnight"
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &reordered}, []uuid.UUID{scene1ID})

	// A token absent from the title excludes the scene
	stray := "Midnight Express Submarine"
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &stray}, []uuid.UUID{})
}

func TestCreateScene(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testCreateScene()
}

func TestQueryScenesByText(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByText()
}

func TestFindSceneById(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testFindSceneById()
}

func TestUpdateScene(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testUpdateScene()
}

// TestUpdateSceneTitle is removed due to no longer allowing
// partial updates

func TestDestroyScene(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testDestroyScene()
}

func TestQueryScenesByID(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByID()
}

func TestQueryScenesByStudio(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByStudio()
}

func TestQueryScenesByFingerprint(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByFingerprint()
}

func TestQueryScenesByPerformer(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByPerformer()
}

func TestQueryScenesByTag(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByTag()
}

func TestQueryScenesByCode(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testQueryScenesByCode()
}

func TestSubmitFingerprint(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprint()
}

func TestSubmitFingerprintUnmatch(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintUnmatch()
}

func TestSubmitFingerprintModify(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintModify()
}

func TestSubmitFingerprintUnmatchModify(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintUnmatchModify()
}

func TestSubmitFingerprintsBatch(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintsBatch()
}

func TestSubmitFingerprintsBatchMixedResults(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintsBatchMixedResults()
}

func TestSubmitFingerprintsBatchMaxLimit(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintsBatchMaxLimit()
}

func (s *sceneTestRunner) testSubmitFingerprintsBatch() {
	// Create multiple test scenes
	scene1, err := s.createTestScene(nil)
	assert.NoError(s.t, err)
	scene2, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	// Generate fingerprints for each scene
	fp1 := s.generateSceneFingerprint(nil)
	fp2 := s.generateSceneFingerprint(nil)

	// Submit batch of fingerprints
	results, err := s.client.submitFingerprints([]models.FingerprintBatchSubmission{
		{
			SceneID:   scene1.UUID(),
			Hash:      fp1.Hash,
			Algorithm: fp1.Algorithm,
			Duration:  fp1.Duration,
		},
		{
			SceneID:   scene2.UUID(),
			Hash:      fp2.Hash,
			Algorithm: fp2.Algorithm,
			Duration:  fp2.Duration,
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprints")
	assert.Len(s.t, results, 2)

	// Verify both results succeeded (no errors)
	assert.Nil(s.t, results[0].Error)
	assert.Nil(s.t, results[1].Error)
	assert.Equal(s.t, fp1.Hash, results[0].Hash)
	assert.Equal(s.t, fp2.Hash, results[1].Hash)

	// Verify fingerprints were added to scenes
	foundScene1, err := s.client.findScene(scene1.UUID())
	assert.NoError(s.t, err)
	assert.Len(s.t, foundScene1.Fingerprints, 2) // 1 original + 1 new

	foundScene2, err := s.client.findScene(scene2.UUID())
	assert.NoError(s.t, err)
	assert.Len(s.t, foundScene2.Fingerprints, 2) // 1 original + 1 new
}

func (s *sceneTestRunner) testSubmitFingerprintsBatchMixedResults() {
	// Create one valid scene
	validScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	fp1 := s.generateSceneFingerprint(nil)
	fp2 := s.generateSceneFingerprint(nil)

	// Create a non-existent scene ID
	nonExistentID := uuid.Must(uuid.NewV4())

	// Submit batch with mix of valid and invalid scene IDs
	results, err := s.client.submitFingerprints([]models.FingerprintBatchSubmission{
		{
			SceneID:   validScene.UUID(),
			Hash:      fp1.Hash,
			Algorithm: fp1.Algorithm,
			Duration:  fp1.Duration,
		},
		{
			SceneID:   nonExistentID,
			Hash:      fp2.Hash,
			Algorithm: fp2.Algorithm,
			Duration:  fp2.Duration,
		},
	})
	assert.NoError(s.t, err, "Error submitting fingerprints")
	assert.Len(s.t, results, 2)

	// First submission should succeed
	assert.Nil(s.t, results[0].Error)
	assert.Equal(s.t, fp1.Hash, results[0].Hash)

	// Second submission should fail (non-existent scene)
	assert.NotNil(s.t, results[1].Error)
	assert.Equal(s.t, fp2.Hash, results[1].Hash)

	// Verify valid scene got the fingerprint
	foundScene, err := s.client.findScene(validScene.UUID())
	assert.NoError(s.t, err)
	assert.Len(s.t, foundScene.Fingerprints, 2) // 1 original + 1 new
}

func (s *sceneTestRunner) testSubmitFingerprintsBatchMaxLimit() {
	// Create a batch of 1001 fingerprints (exceeds limit)
	scene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	submissions := make([]models.FingerprintBatchSubmission, 1001)
	for i := range 1001 {
		fp := s.generateSceneFingerprint(nil)
		submissions[i] = models.FingerprintBatchSubmission{
			SceneID:   scene.UUID(),
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		}
	}

	// Should return an error
	_, err = s.client.submitFingerprints(submissions)
	assert.Error(s.t, err)
	assert.Contains(s.t, err.Error(), "1000")
}

func (s *sceneTestRunner) testFindScenesBySceneFingerprints() {
	// Enable phash distance matching for this test
	originalPHashDistance := config.GetPHashDistance()
	config.C.PHashDistance = 2
	defer func() {
		config.C.PHashDistance = originalPHashDistance
	}()

	// Create a scene with multiple fingerprints (MD5, OSHASH, and PHASH)
	title := "Scene with Multiple Fingerprints for Scene Fingerprints Query"
	md5Fingerprint := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmMd5, nil)
	oshashFingerprint := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmOshash, nil)
	phashFingerprint := models.FingerprintEditInput{
		Algorithm: models.FingerprintAlgorithmPhash,
		Hash:      models.FingerprintHash(0x2), // Different from the other test
		Duration:  1234,
		UserIds:   []uuid.UUID{},
	}

	input := models.SceneCreateInput{
		Title: &title,
		Date:  "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{
			md5Fingerprint,
			oshashFingerprint,
			phashFingerprint,
		},
	}

	createdScene, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	// Query with all three fingerprints as a single scene's fingerprints
	// This should return the scene ONCE, not three times
	queryFingerprints := [][]models.FingerprintQueryInput{
		{
			{
				Algorithm: md5Fingerprint.Algorithm,
				Hash:      md5Fingerprint.Hash,
			},
			{
				Algorithm: oshashFingerprint.Algorithm,
				Hash:      oshashFingerprint.Hash,
			},
			{
				Algorithm: phashFingerprint.Algorithm,
				Hash:      phashFingerprint.Hash,
			},
		},
	}

	results, err := s.client.findScenesBySceneFingerprints(queryFingerprints)
	assert.NoError(s.t, err)

	// Should return one array (one for each input set of fingerprints)
	assert.Equal(s.t, len(results), 1, "Should return one result set")

	// Within that array, the scene should only appear ONCE, not three times
	assert.Equal(s.t, len(results[0]), 1, "Scene should only be returned once, not duplicated for each fingerprint")
	assert.Equal(s.t, results[0][0].ID, createdScene.ID, "Returned scene should match the created scene")
}

func TestFindScenesBySceneFingerprints(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testFindScenesBySceneFingerprints()
}

func (s *sceneTestRunner) testFindScenesBySceneFingerprintsPhashFuzzy() {
	originalPHashDistance := config.GetPHashDistance()
	config.C.PHashDistance = 4
	defer func() {
		config.C.PHashDistance = originalPHashDistance
	}()

	// Three scenes whose stored phashes all sit within Hamming distance 4 of the
	// query hash but at distinct values (1, 2, and 3 bit differences).
	queryPhash := models.FingerprintHash(0x1122334455667788)
	storedHashes := []models.FingerprintHash{
		queryPhash ^ 0x1,  // 1 bit off
		queryPhash ^ 0x6,  // 2 bits off
		queryPhash ^ 0x70, // 3 bits off
	}

	queryFingerprints := [][]models.FingerprintQueryInput{
		{
			{
				Algorithm: models.FingerprintAlgorithmPhash,
				Hash:      queryPhash,
			},
		},
	}

	// Warm the process-wide index before inserting the near matches.
	before, err := s.client.findScenesBySceneFingerprints(queryFingerprints)
	if !assert.NoError(s.t, err) || !assert.Len(s.t, before, 1) {
		return
	}
	assert.Empty(s.t, before[0])

	createdIDs := make(map[string]bool, len(storedHashes))
	for i, h := range storedHashes {
		title := fmt.Sprintf("Phash fuzzy scene %d", i)
		input := models.SceneCreateInput{
			Title: &title,
			Date:  "2020-03-02",
			Fingerprints: []models.FingerprintEditInput{
				{
					Algorithm: models.FingerprintAlgorithmPhash,
					Hash:      h,
					Duration:  1234 + i,
					UserIds:   []uuid.UUID{},
				},
			},
		}
		created, err := s.createTestScene(&input)
		assert.NoError(s.t, err)
		createdIDs[created.ID] = true
	}

	results := before
	if !assert.Eventually(s.t, func() bool {
		results, err = s.client.findScenesBySceneFingerprints(queryFingerprints)
		return err == nil && len(results) == 1 && len(results[0]) == len(storedHashes)
	}, time.Second, 5*time.Millisecond, "all three committed PHASHes should become searchable") {
		return
	}

	seen := make(map[string]int)
	for _, sc := range results[0] {
		seen[sc.ID]++
	}
	for id := range createdIDs {
		assert.Equal(s.t, 1, seen[id], "Each matching scene should appear exactly once")
	}
	// The three hashes are connected through the first (one-bit) variant.
	if len(results[0]) > 0 {
		clusters, err := s.resolver.Query().FingerprintClusters(s.ctx, models.FingerprintClustersInput{SceneID: results[0][0].UUID(), Distance: 4})
		if assert.NoError(s.t, err) && assert.Len(s.t, clusters.Clusters, 1) {
			assert.Len(s.t, clusters.Clusters[0].Members, len(storedHashes))
		}
	}
}

func TestFindScenesBySceneFingerprintsPhashFuzzy(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testFindScenesBySceneFingerprintsPhashFuzzy()
}

func TestFindScenesBySceneFingerprintsAlgorithmIsolation(t *testing.T) {
	s := createSceneTestRunner(t)
	original := config.GetPHashDistance()
	t.Cleanup(func() { config.C.PHashDistance = original })

	hash := models.FingerprintHash(rand.Int64())
	oshash := models.FingerprintQueryInput{Algorithm: models.FingerprintAlgorithmOshash, Hash: hash}
	phash := models.FingerprintQueryInput{Algorithm: models.FingerprintAlgorithmPhash, Hash: hash}
	near := models.FingerprintQueryInput{Algorithm: models.FingerprintAlgorithmPhash, Hash: hash ^ 1}
	create := func(fp models.FingerprintQueryInput) string {
		t.Helper()
		scene, err := s.createTestScene(&models.SceneCreateInput{
			Date:         "2026-01-02",
			Fingerprints: []models.FingerprintEditInput{{Algorithm: fp.Algorithm, Hash: fp.Hash, Duration: 1200}},
		})
		require.NoError(t, err)
		return scene.ID
	}
	osID, phID := create(oshash), create(near)
	groups := [][]models.FingerprintQueryInput{{oshash}, {phash}, {oshash, phash, oshash}, {near}}
	lookup := s.client.findScenesBySceneFingerprints

	config.C.PHashDistance = 0
	exact, err := lookup(groups)
	require.NoError(t, err)
	require.Len(t, exact, len(groups))
	require.Len(t, exact[0], 1)
	require.Equal(t, osID, exact[0][0].ID)
	assert.Empty(t, exact[1], "an exact PHASH lookup must not return an OSHASH match")
	require.Len(t, exact[2], 1)
	require.Equal(t, osID, exact[2][0].ID)
	require.Len(t, exact[3], 1)
	require.Equal(t, phID, exact[3][0].ID)

	config.C.PHashDistance = 2
	// Wait for the new PHASH to reach the in-memory index.
	require.Eventually(t, func() bool {
		results, err := lookup([][]models.FingerprintQueryInput{{phash}})
		return err == nil && len(results) == 1 && len(results[0]) == 1 && results[0][0].ID == phID
	}, time.Second, 5*time.Millisecond)

	batch, err := lookup(groups)
	require.NoError(t, err)
	require.Len(t, batch, len(groups))
	require.Len(t, batch[0], 1)
	require.Equal(t, osID, batch[0][0].ID)
	require.Len(t, batch[1], 1)
	require.Equal(t, phID, batch[1][0].ID)
	require.Len(t, batch[2], 2)
	assert.ElementsMatch(t, []string{osID, phID}, []string{batch[2][0].ID, batch[2][1].ID})
}

func (s *sceneTestRunner) testMoveFingerprintSubmissions() {
	// Create two scenes with fingerprints
	scene1, err := s.createTestScene(nil)
	assert.Nil(s.t, err)
	scene2, err := s.createTestScene(nil)
	assert.Nil(s.t, err)

	// Add additional fingerprints to scene1 via submission
	fp1 := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmOshash, nil)
	fp2 := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmPhash, nil)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene1.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp1.Hash,
			Algorithm: fp1.Algorithm,
			Duration:  fp1.Duration,
		},
	})
	assert.Nil(s.t, err)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene1.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp2.Hash,
			Algorithm: fp2.Algorithm,
			Duration:  fp2.Duration,
		},
	})
	assert.Nil(s.t, err)

	// Verify scene1 has the fingerprints
	updatedScene1, err := s.client.findScene(scene1.UUID())
	assert.Nil(s.t, err)
	assert.True(s.t, len(updatedScene1.Fingerprints) >= 2)

	// Move the fingerprints from scene1 to scene2
	moderateUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumModerate})
	assert.Nil(s.t, err)

	moderateRunner := createTestRunner(s.t, moderateUser, []models.RoleEnum{models.RoleEnumModerate})

	_, err = moderateRunner.client.sceneMoveFingerprintSubmissions(models.MoveFingerprintSubmissionsInput{
		Fingerprints: []models.FingerprintQueryInput{
			{Hash: fp1.Hash, Algorithm: fp1.Algorithm},
			{Hash: fp2.Hash, Algorithm: fp2.Algorithm},
		},
		SourceSceneID: scene1.UUID(),
		TargetSceneID: scene2.UUID(),
	})
	fmt.Println(err)
	assert.Nil(s.t, err)

	// Verify scene1 no longer has these fingerprints
	updatedScene1, err = s.client.findScene(scene1.UUID())
	assert.Nil(s.t, err)
	for _, fp := range updatedScene1.Fingerprints {
		assert.NotEqual(s.t, fp1.Hash, fp.Hash)
		assert.NotEqual(s.t, fp2.Hash, fp.Hash)
	}

	// Verify scene2 now has the fingerprints
	updatedScene2, err := s.client.findScene(scene2.UUID())
	assert.Nil(s.t, err)
	foundFP1 := false
	foundFP2 := false
	for _, fp := range updatedScene2.Fingerprints {
		if fp.FingerprintHash() == fp1.Hash && fp.Algorithm == fp1.Algorithm {
			foundFP1 = true
		}
		if fp.FingerprintHash() == fp2.Hash && fp.Algorithm == fp2.Algorithm {
			foundFP2 = true
		}
	}
	assert.True(s.t, foundFP1, "Fingerprint 1 should be moved to scene2")
	assert.True(s.t, foundFP2, "Fingerprint 2 should be moved to scene2")
}

func (s *sceneTestRunner) testDeleteFingerprintSubmissions() {
	// Create a scene with fingerprints
	scene, err := s.createTestScene(nil)
	assert.Nil(s.t, err)

	// Add additional fingerprints via submission
	fp1 := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmOshash, nil)
	fp2 := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmPhash, nil)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp1.Hash,
			Algorithm: fp1.Algorithm,
			Duration:  fp1.Duration,
		},
	})
	assert.Nil(s.t, err)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp2.Hash,
			Algorithm: fp2.Algorithm,
			Duration:  fp2.Duration,
		},
	})
	assert.Nil(s.t, err)

	// Verify scene has the fingerprints
	updatedScene, err := s.client.findScene(scene.UUID())
	assert.Nil(s.t, err)
	initialCount := len(updatedScene.Fingerprints)
	assert.True(s.t, initialCount >= 2)

	// Delete the fingerprints
	moderateUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumModerate})
	assert.Nil(s.t, err)

	moderateRunner := createTestRunner(s.t, moderateUser, []models.RoleEnum{models.RoleEnumModerate})

	_, err = moderateRunner.client.sceneDeleteFingerprintSubmissions(models.DeleteFingerprintSubmissionsInput{
		Fingerprints: []models.FingerprintQueryInput{
			{Hash: fp1.Hash, Algorithm: fp1.Algorithm},
			{Hash: fp2.Hash, Algorithm: fp2.Algorithm},
		},
		SceneID: scene.UUID(),
	})
	assert.Nil(s.t, err)

	// Verify scene no longer has these fingerprints
	updatedScene, err = s.client.findScene(scene.UUID())
	assert.Nil(s.t, err)
	for _, fp := range updatedScene.Fingerprints {
		assert.NotEqual(s.t, fp1.Hash, fp.Hash, "Fingerprint 1 should be deleted")
		assert.NotEqual(s.t, fp2.Hash, fp.Hash, "Fingerprint 2 should be deleted")
	}
	assert.Equal(s.t, initialCount-2, len(updatedScene.Fingerprints), "Should have 2 fewer fingerprints")
}

func (s *sceneTestRunner) testMoveFingerprintSubmissionsWithDuplicates() {
	// Reproduces the bug where the same user submitted the same fingerprint to
	// both source and target — the move must not violate the unique constraint.
	scene1, err := s.createTestScene(nil)
	assert.Nil(s.t, err)
	scene2, err := s.createTestScene(nil)
	assert.Nil(s.t, err)

	fp := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmPhash, nil)

	// Same user submits the same fingerprint to both scenes.
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene1.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.Nil(s.t, err)

	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene2.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.Nil(s.t, err)

	moderateUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumModerate})
	assert.Nil(s.t, err)
	moderateRunner := createTestRunner(s.t, moderateUser, []models.RoleEnum{models.RoleEnumModerate})

	_, err = moderateRunner.client.sceneMoveFingerprintSubmissions(models.MoveFingerprintSubmissionsInput{
		Fingerprints: []models.FingerprintQueryInput{
			{Hash: fp.Hash, Algorithm: fp.Algorithm},
		},
		SourceSceneID: scene1.UUID(),
		TargetSceneID: scene2.UUID(),
	})
	assert.Nil(s.t, err)

	updatedScene1, err := s.client.findScene(scene1.UUID())
	assert.Nil(s.t, err)
	for _, sceneFP := range updatedScene1.Fingerprints {
		assert.False(s.t, sceneFP.FingerprintHash() == fp.Hash && sceneFP.Algorithm == fp.Algorithm,
			"Fingerprint should no longer be on source scene")
	}

	updatedScene2, err := s.client.findScene(scene2.UUID())
	assert.Nil(s.t, err)
	found := false
	for _, sceneFP := range updatedScene2.Fingerprints {
		if sceneFP.FingerprintHash() == fp.Hash && sceneFP.Algorithm == fp.Algorithm {
			found = true
		}
	}
	assert.True(s.t, found, "Fingerprint should remain on target scene")
}

func TestMoveFingerprintSubmissions(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testMoveFingerprintSubmissions()
}

func TestMoveFingerprintSubmissionsWithDuplicates(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testMoveFingerprintSubmissionsWithDuplicates()
}

func TestMoveFingerprintSubmissionsClearsReports(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testMoveFingerprintSubmissionsClearsReports()
}

func (s *sceneTestRunner) testMoveFingerprintSubmissionsClearsReports() {
	// Reports against a fingerprint reflect a mismatch on the source scene, so
	// once a moderator moves the fingerprint to its correct scene the report no
	// longer applies and must not follow the fingerprint.
	scene1, err := s.createTestScene(nil)
	assert.Nil(s.t, err)
	scene2, err := s.createTestScene(nil)
	assert.Nil(s.t, err)

	fp := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmOshash, nil)

	// Admin submits the fingerprint so there is something to report against.
	_, err = s.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene1.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
	})
	assert.Nil(s.t, err)

	// A second user reports it as a bad match.
	reporter, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumEdit})
	assert.Nil(s.t, err)
	reporterRunner := createTestRunner(s.t, reporter, []models.RoleEnum{models.RoleEnumEdit})
	reportVote := models.FingerprintSubmissionTypeInvalid
	_, err = reporterRunner.client.submitFingerprint(models.FingerprintSubmission{
		SceneID: scene1.UUID(),
		Fingerprint: &models.FingerprintInput{
			Hash:      fp.Hash,
			Algorithm: fp.Algorithm,
			Duration:  fp.Duration,
		},
		Vote: &reportVote,
	})
	assert.Nil(s.t, err)

	preMove, err := s.client.findScene(scene1.UUID())
	assert.Nil(s.t, err)
	var reportsBefore int
	for _, sceneFP := range preMove.Fingerprints {
		if sceneFP.FingerprintHash() == fp.Hash && sceneFP.Algorithm == fp.Algorithm {
			reportsBefore = sceneFP.Reports
		}
	}
	assert.Equal(s.t, 1, reportsBefore, "scene1 should have one report before the move")

	moderateUser, err := s.createTestUser(nil, []models.RoleEnum{models.RoleEnumModerate})
	assert.Nil(s.t, err)
	moderateRunner := createTestRunner(s.t, moderateUser, []models.RoleEnum{models.RoleEnumModerate})

	_, err = moderateRunner.client.sceneMoveFingerprintSubmissions(models.MoveFingerprintSubmissionsInput{
		Fingerprints: []models.FingerprintQueryInput{
			{Hash: fp.Hash, Algorithm: fp.Algorithm},
		},
		SourceSceneID: scene1.UUID(),
		TargetSceneID: scene2.UUID(),
	})
	assert.Nil(s.t, err)

	updatedScene2, err := s.client.findScene(scene2.UUID())
	assert.Nil(s.t, err)
	found := false
	for _, sceneFP := range updatedScene2.Fingerprints {
		if sceneFP.FingerprintHash() == fp.Hash && sceneFP.Algorithm == fp.Algorithm {
			found = true
			assert.Equal(s.t, 0, sceneFP.Reports, "report should not follow the moved fingerprint")
		}
	}
	assert.True(s.t, found, "moved fingerprint should appear on the target scene")
}

func TestDeleteFingerprintSubmissions(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testDeleteFingerprintSubmissions()
}

func (s *sceneTestRunner) testFindScenesBySceneFingerprintsMultipleMatches() {
	// Create multiple scenes with the same OSHASH to test that all are returned
	// Using OSHASH instead of phash to avoid distance matching complexity
	sharedHash := models.FingerprintHash(0x1234567890abcdef)

	title1 := "Scene 1 with Shared Hash"
	oshashFingerprint1 := models.FingerprintEditInput{
		Algorithm: models.FingerprintAlgorithmOshash,
		Hash:      sharedHash,
		Duration:  1234,
		UserIds:   []uuid.UUID{},
	}
	input1 := models.SceneCreateInput{
		Title: &title1,
		Date:  "2020-03-02",
		Fingerprints: []models.FingerprintEditInput{
			oshashFingerprint1,
		},
	}
	createdScene1, err := s.createTestScene(&input1)
	assert.NoError(s.t, err)

	title2 := "Scene 2 with Shared Hash"
	oshashFingerprint2 := models.FingerprintEditInput{
		Algorithm: models.FingerprintAlgorithmOshash,
		Hash:      sharedHash,
		Duration:  1235,
		UserIds:   []uuid.UUID{},
	}
	input2 := models.SceneCreateInput{
		Title: &title2,
		Date:  "2020-03-03",
		Fingerprints: []models.FingerprintEditInput{
			oshashFingerprint2,
		},
	}
	createdScene2, err := s.createTestScene(&input2)
	assert.NoError(s.t, err)

	title3 := "Scene 3 with Shared Hash"
	oshashFingerprint3 := models.FingerprintEditInput{
		Algorithm: models.FingerprintAlgorithmOshash,
		Hash:      sharedHash,
		Duration:  1236,
		UserIds:   []uuid.UUID{},
	}
	input3 := models.SceneCreateInput{
		Title: &title3,
		Date:  "2020-03-04",
		Fingerprints: []models.FingerprintEditInput{
			oshashFingerprint3,
		},
	}
	createdScene3, err := s.createTestScene(&input3)
	assert.NoError(s.t, err)

	// Query with the shared hash - should return ALL three scenes
	queryFingerprints := [][]models.FingerprintQueryInput{
		{
			{
				Algorithm: models.FingerprintAlgorithmOshash,
				Hash:      sharedHash,
			},
		},
	}

	results, err := s.client.findScenesBySceneFingerprints(queryFingerprints)
	assert.NoError(s.t, err)

	// Should return one array (one for each input set of fingerprints)
	assert.Equal(s.t, 1, len(results), "Should return one result set")

	// Within that array, all three scenes should be returned
	assert.Equal(s.t, 3, len(results[0]), "All three scenes with the same hash should be returned")

	// Verify all three scene IDs are present
	returnedIDs := make(map[string]bool)
	for _, scene := range results[0] {
		returnedIDs[scene.ID] = true
	}

	assert.True(s.t, returnedIDs[createdScene1.ID], "Scene 1 should be in results")
	assert.True(s.t, returnedIDs[createdScene2.ID], "Scene 2 should be in results")
	assert.True(s.t, returnedIDs[createdScene3.ID], "Scene 3 should be in results")
}

func TestFindScenesBySceneFingerprintsMultipleMatches(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testFindScenesBySceneFingerprintsMultipleMatches()
}

func (s *sceneTestRunner) testSubmitFingerprintsBatchFiltersMD5() {
	scene1, err := s.createTestScene(nil)
	assert.NoError(s.t, err)
	scene2, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	md5fp := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmMd5, nil)
	oshashfp := s.generateSceneFingerprintWithAlgorithm(models.FingerprintAlgorithmOshash, nil)

	results, err := s.client.submitFingerprints([]models.FingerprintBatchSubmission{
		{SceneID: scene1.UUID(), Hash: md5fp.Hash, Algorithm: md5fp.Algorithm, Duration: md5fp.Duration},
		{SceneID: scene2.UUID(), Hash: oshashfp.Hash, Algorithm: oshashfp.Algorithm, Duration: oshashfp.Duration},
	})
	assert.NoError(s.t, err)
	assert.Len(s.t, results, 1, "MD5 fingerprint should be filtered from batch")
	assert.Equal(s.t, oshashfp.Hash, results[0].Hash)
}

func TestSubmitFingerprintsBatchFiltersMD5(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSubmitFingerprintsBatchFiltersMD5()
}

// testSceneEditsBatched resolves edits for several scenes at once, covering the
// batched load and the no-edits case that the query omits.
func (s *sceneTestRunner) testSceneEditsBatched() {
	want := []int{0, 1, 2}
	scenes := make([]*models.Scene, len(want))
	wantIDs := make([]map[uuid.UUID]bool, len(want))

	for i, count := range want {
		scene, err := s.resolver.Mutation().SceneCreate(s.ctx, models.SceneCreateInput{
			Date: "2020-01-01",
		})
		assert.NoError(s.t, err)
		scenes[i] = scene
		wantIDs[i] = make(map[uuid.UUID]bool, count)

		for range count {
			sceneID := scene.ID
			edit, err := s.createTestSceneEdit(models.OperationEnumModify, nil, &models.EditInput{
				Operation: models.OperationEnumModify,
				ID:        &sceneID,
			})
			assert.NoError(s.t, err)
			wantIDs[i][edit.ID] = true
		}
	}

	s.newRequest()

	// Resolve as one batch, the way gqlgen resolves sibling scenes. Loading
	// sequentially would give each scene a batch of one and never exercise the
	// grouping. The resolver reads below are served from the loader cache.
	sceneIDs := make([]uuid.UUID, len(scenes))
	for i, scene := range scenes {
		sceneIDs[i] = scene.ID
	}
	_, errs := dataloader.For(s.ctx).SceneEditsByID.LoadAll(sceneIDs)
	assert.NoError(s.t, errors.Join(errs...))

	for i, scene := range scenes {
		edits, err := s.resolver.Scene().Edits(s.ctx, scene)
		assert.NoError(s.t, err)
		assert.Len(s.t, edits, want[i])

		// Each scene must get back its own edits, not another scene's
		for _, edit := range edits {
			assert.True(s.t, wantIDs[i][edit.ID], "Edit %s does not belong to scene %s", edit.ID, scene.ID)
		}
	}
}

func TestSceneEditsBatched(t *testing.T) {
	pt := createSceneTestRunner(t)
	pt.testSceneEditsBatched()
}
