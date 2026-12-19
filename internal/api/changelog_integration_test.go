//go:build integration

package api_test

import (
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// changelogEpoch is a since value far enough in the past to return everything.
const changelogEpoch = "1970-01-01T00:00:00Z"

type changelogTestRunner struct {
	testRunner
}

func createChangelogTestRunner(t *testing.T) *changelogTestRunner {
	return &changelogTestRunner{
		testRunner: *asAdmin(t),
	}
}

func findChange(changes []entityChange, id string) *entityChange {
	for i := range changes {
		if changes[i].ID == id {
			return &changes[i]
		}
	}
	return nil
}

// sceneCursor creates a sentinel scene and returns a keyset cursor positioned at
// it. Scenes created afterwards get strictly greater updated_at (separate
// transactions -> distinct now()), so the cursor cleanly excludes the sentinel
// and isolates the test from data created by earlier tests sharing the DB.
func (s *changelogTestRunner) sceneCursor() (since string, afterID uuid.UUID) {
	sentinelScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	base, err := s.client.changelog("sceneChangelog", changelogEpoch, nil, nil)
	assert.NoError(s.t, err)

	sentinel := findChange(base, sentinelScene.ID)
	assert.NotNil(s.t, sentinel, "sentinel scene should appear in changelog")
	if sentinel == nil {
		return changelogEpoch, uuid.Nil
	}
	return sentinel.UpdatedAt, uuid.FromStringOrNil(sentinel.ID)
}

func (s *changelogTestRunner) testSceneChangelogCursor() {
	since, afterID := s.sceneCursor()

	s1, err := s.createTestScene(nil)
	assert.NoError(s.t, err)
	s2, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	changes, err := s.client.changelog("sceneChangelog", since, &afterID, nil)
	assert.NoError(s.t, err)

	assert.Nil(s.t, findChange(changes, afterID.String()), "scene at the cursor should be excluded")

	c1 := findChange(changes, s1.ID)
	c2 := findChange(changes, s2.ID)
	assert.NotNil(s.t, c1, "scene created after the cursor should appear")
	assert.NotNil(s.t, c2, "scene created after the cursor should appear")
	if c1 != nil {
		assert.False(s.t, c1.Deleted)
		assert.Nil(s.t, c1.RedirectTo)
	}
}

// testSceneChangelogPagination walks the feed one row at a time and asserts that
// every created scene is returned exactly once. Completeness + no duplicates is
// a full end-to-end check of the (updated_at, id) keyset: a skip breaks
// completeness, a repeat breaks uniqueness.
func (s *changelogTestRunner) testSceneChangelogPagination() {
	since, afterID := s.sceneCursor()

	created := map[string]bool{}
	for range 3 {
		sc, err := s.createTestScene(nil)
		assert.NoError(s.t, err)
		created[sc.ID] = true
	}

	limit := 1
	seen := map[string]bool{}
	for range 100 {
		page, err := s.client.changelog("sceneChangelog", since, &afterID, &limit)
		assert.NoError(s.t, err)
		if len(page) == 0 {
			break
		}
		assert.Len(s.t, page, 1, "limit should cap the page size")
		row := page[0]
		assert.False(s.t, seen[row.ID], "row returned twice during pagination")
		seen[row.ID] = true
		since = row.UpdatedAt
		afterID = uuid.FromStringOrNil(row.ID)
	}

	for id := range created {
		assert.True(s.t, seen[id], "created scene missing from paginated changelog")
	}
}

func (s *changelogTestRunner) testSceneChangelogDeleted() {
	since, afterID := s.sceneCursor()

	scene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)
	sceneID := scene.UUID()

	editInput := models.EditInput{Operation: models.OperationEnumDestroy, ID: &sceneID}
	edit, err := s.createTestSceneEdit(models.OperationEnumDestroy, &models.SceneEditDetailsInput{}, &editInput)
	assert.NoError(s.t, err)
	_, err = s.approveEdit(edit.ID)
	assert.NoError(s.t, err)

	changes, err := s.client.changelog("sceneChangelog", since, &afterID, nil)
	assert.NoError(s.t, err)

	ch := findChange(changes, scene.ID)
	assert.NotNil(s.t, ch, "deleted scene should appear in changelog")
	if ch != nil {
		assert.True(s.t, ch.Deleted, "scene should be marked deleted")
		assert.Nil(s.t, ch.RedirectTo, "a plain delete should have no redirect")
	}
}

func (s *changelogTestRunner) testSceneChangelogMerge() {
	since, afterID := s.sceneCursor()

	primary, err := s.createTestScene(nil)
	assert.NoError(s.t, err)
	source, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	primaryID := primary.UUID()
	editInput := models.EditInput{
		Operation:      models.OperationEnumMerge,
		ID:             &primaryID,
		MergeSourceIds: []uuid.UUID{source.UUID()},
	}
	edit, err := s.createTestSceneEdit(models.OperationEnumMerge, nil, &editInput)
	assert.NoError(s.t, err)
	_, err = s.approveEdit(edit.ID)
	assert.NoError(s.t, err)

	changes, err := s.client.changelog("sceneChangelog", since, &afterID, nil)
	assert.NoError(s.t, err)

	ch := findChange(changes, source.ID)
	assert.NotNil(s.t, ch, "merged-away scene should appear in changelog")
	if ch != nil {
		assert.True(s.t, ch.Deleted, "merged scene should be marked deleted")
		assert.NotNil(s.t, ch.RedirectTo, "merged scene should carry a redirect")
		if ch.RedirectTo != nil {
			assert.Equal(s.t, primary.ID, *ch.RedirectTo, "redirect should point to the surviving scene")
		}
	}
}

// testEntityChangelogs exercises the performer/studio/tag feeds, which share the
// resolver/query/index pattern with scenes.
func (s *changelogTestRunner) testEntityChangelogs() {
	performer, err := s.createTestPerformer(nil)
	assert.NoError(s.t, err)
	studio, err := s.createTestStudio(nil)
	assert.NoError(s.t, err)
	tag, err := s.createTestTag(nil)
	assert.NoError(s.t, err)

	performers, err := s.client.changelog("performerChangelog", changelogEpoch, nil, nil)
	assert.NoError(s.t, err)
	assert.NotNil(s.t, findChange(performers, performer.ID), "performer should appear in performerChangelog")

	studios, err := s.client.changelog("studioChangelog", changelogEpoch, nil, nil)
	assert.NoError(s.t, err)
	assert.NotNil(s.t, findChange(studios, studio.ID), "studio should appear in studioChangelog")

	tags, err := s.client.changelog("tagChangelog", changelogEpoch, nil, nil)
	assert.NoError(s.t, err)
	assert.NotNil(s.t, findChange(tags, tag.ID), "tag should appear in tagChangelog")
}

func (s *changelogTestRunner) testChangelogRequiresRead() {
	none := asNone(s.t)
	_, err := none.client.changelog("sceneChangelog", changelogEpoch, nil, nil)
	assert.Error(s.t, err, "changelog should require the READ role")
}

func TestSceneChangelogCursor(t *testing.T) {
	createChangelogTestRunner(t).testSceneChangelogCursor()
}

func TestSceneChangelogPagination(t *testing.T) {
	createChangelogTestRunner(t).testSceneChangelogPagination()
}

func TestSceneChangelogDeleted(t *testing.T) {
	createChangelogTestRunner(t).testSceneChangelogDeleted()
}

func TestSceneChangelogMerge(t *testing.T) {
	createChangelogTestRunner(t).testSceneChangelogMerge()
}

func TestEntityChangelogs(t *testing.T) {
	createChangelogTestRunner(t).testEntityChangelogs()
}

func TestChangelogRequiresRead(t *testing.T) {
	createChangelogTestRunner(t).testChangelogRequiresRead()
}

func TestChangelogLimits(t *testing.T) {
	s := createChangelogTestRunner(t)
	for _, feed := range []string{"sceneChangelog", "performerChangelog", "studioChangelog", "tagChangelog"} {
		t.Run(feed, func(t *testing.T) {
			for _, limit := range []int{-1, 0, 10001} {
				_, err := s.client.changelog(feed, changelogEpoch, nil, &limit)
				assert.ErrorContains(t, err, "limit must be between 1 and 10000")
			}
			for _, limit := range []int{1, 10000} {
				_, err := s.client.changelog(feed, changelogEpoch, nil, &limit)
				assert.NoError(t, err)
			}
		})
	}
}

func TestSceneChangelogUpdate(t *testing.T) {
	s := createChangelogTestRunner(t)
	scene, err := s.createTestScene(nil)
	require.NoError(t, err)
	since, afterID := s.sceneCursor()

	_, err = s.client.updateScene(models.SceneUpdateInput{ID: scene.UUID(), Title: new(s.generateSceneName())})
	require.NoError(t, err)
	changes, err := s.client.changelog("sceneChangelog", since, &afterID, nil)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, scene.ID, changes[0].ID)
}

// All scenes changed by one edit share a timestamp. Fetch one at a time to
// exercise the ID tiebreaker and check that unrelated scenes stay out.
func (s *changelogTestRunner) checkSceneChanges(edit *models.Edit, ids ...string) {
	s.t.Helper()
	since, afterID := s.sceneCursor()
	_, err := s.approveEdit(edit.ID)
	require.NoError(s.t, err)

	slices.Sort(ids)
	for i, id := range ids {
		page, err := s.client.changelog("sceneChangelog", since, &afterID, new(1))
		require.NoError(s.t, err)
		require.Len(s.t, page, 1)
		assert.Equal(s.t, id, page[0].ID)
		if i > 0 {
			assert.Equal(s.t, since, page[0].UpdatedAt)
		}
		since = page[0].UpdatedAt
		afterID = uuid.FromStringOrNil(page[0].ID)
	}
	remaining, err := s.client.changelog("sceneChangelog", since, &afterID, nil)
	require.NoError(s.t, err)
	assert.Empty(s.t, remaining)
}

func TestSceneChangelogStudioEdits(t *testing.T) {
	s := createChangelogTestRunner(t)
	source, err := s.createTestStudio(nil)
	require.NoError(t, err)
	target, err := s.createTestStudio(nil)
	require.NoError(t, err)
	scene, err := s.createTestScene(&models.SceneCreateInput{Date: "2020-01-01", StudioID: new(source.UUID())})
	require.NoError(t, err)

	merge := &models.EditInput{Operation: models.OperationEnumMerge, ID: new(target.UUID()), MergeSourceIds: []uuid.UUID{source.UUID()}}
	edit, err := s.createTestStudioEdit(merge.Operation, nil, merge)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID)

	destroy := &models.EditInput{Operation: models.OperationEnumDestroy, ID: new(target.UUID())}
	edit, err = s.createTestStudioEdit(destroy.Operation, &models.StudioEditDetailsInput{}, destroy)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID)
}

func TestSceneChangelogTagEdits(t *testing.T) {
	s := createChangelogTestRunner(t)
	source, err := s.createTestTag(nil)
	require.NoError(t, err)
	target, err := s.createTestTag(nil)
	require.NoError(t, err)
	scene, err := s.createTestScene(&models.SceneCreateInput{Date: "2020-01-01", TagIds: []uuid.UUID{source.UUID()}})
	require.NoError(t, err)
	both, err := s.createTestScene(&models.SceneCreateInput{Date: "2020-01-01", TagIds: []uuid.UUID{source.UUID(), target.UUID()}})
	require.NoError(t, err)

	merge := &models.EditInput{Operation: models.OperationEnumMerge, ID: new(target.UUID()), MergeSourceIds: []uuid.UUID{source.UUID()}}
	edit, err := s.createTestTagEdit(merge.Operation, nil, merge)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID, both.ID)

	destroy := &models.EditInput{Operation: models.OperationEnumDestroy, ID: new(target.UUID())}
	edit, err = s.createTestTagEdit(destroy.Operation, &models.TagEditDetailsInput{}, destroy)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID, both.ID)
}

func TestSceneChangelogPerformerEdits(t *testing.T) {
	s := createChangelogTestRunner(t)
	source, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	target, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	sourceCredit := models.PerformerAppearanceInput{PerformerID: source.UUID()}
	targetCredit := models.PerformerAppearanceInput{PerformerID: target.UUID()}
	scene, err := s.createTestScene(&models.SceneCreateInput{Date: "2020-01-01", Performers: []models.PerformerAppearanceInput{sourceCredit}})
	require.NoError(t, err)
	both, err := s.createTestScene(&models.SceneCreateInput{Date: "2020-01-01", Performers: []models.PerformerAppearanceInput{sourceCredit, targetCredit}})
	require.NoError(t, err)

	merge := &models.EditInput{Operation: models.OperationEnumMerge, ID: new(target.UUID()), MergeSourceIds: []uuid.UUID{source.UUID()}}
	edit, err := s.createTestPerformerEdit(merge.Operation, nil, merge, nil)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID, both.ID)

	destroy := &models.EditInput{Operation: models.OperationEnumDestroy, ID: new(target.UUID())}
	edit, err = s.createTestPerformerEdit(destroy.Operation, &models.PerformerEditDetailsInput{}, destroy, nil)
	require.NoError(t, err)
	s.checkSceneChanges(edit, scene.ID, both.ID)
}

func TestSceneChangelogPerformerCredits(t *testing.T) {
	s := createChangelogTestRunner(t)
	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	createScene := func(alias *string) string {
		t.Helper()
		scene, err := s.createTestScene(&models.SceneCreateInput{
			Date:       "2020-01-01",
			Performers: []models.PerformerAppearanceInput{{PerformerID: performer.UUID(), As: alias}},
		})
		require.NoError(t, err)
		return scene.ID
	}
	nextName := s.generatePerformerName()
	set := createScene(nil)
	clearCredit := createScene(&nextName)
	createScene(new("Unchanged credit"))

	modify := &models.EditInput{Operation: models.OperationEnumModify, ID: new(performer.UUID())}
	edit, err := s.createTestPerformerEdit(modify.Operation, nil, modify, nil)
	require.NoError(t, err)
	s.checkSceneChanges(edit)

	edit, err = s.createTestPerformerEdit(modify.Operation, &models.PerformerEditDetailsInput{Name: &nextName}, modify,
		&models.PerformerEditOptionsInput{SetModifyAliases: new(true)})
	require.NoError(t, err)
	s.checkSceneChanges(edit, set, clearCredit)
}

// performerCursor places a sentinel after the test fixtures so only subsequent
// changes appear in this poll.
func (s *changelogTestRunner) performerCursor() (string, uuid.UUID) {
	s.t.Helper()
	p, err := s.resolver.Mutation().PerformerCreate(s.ctx, models.PerformerCreateInput{Name: s.generatePerformerName()})
	require.NoError(s.t, err)
	return p.Updated.Format(time.RFC3339Nano), p.ID
}

func TestPerformerChangelogEdits(t *testing.T) {
	s := createChangelogTestRunner(t)
	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	image, err := s.createTestImage(400, 600)
	require.NoError(t, err)

	checkEdit := func(operation models.OperationEnum, details *models.PerformerEditDetailsInput) {
		t.Helper()
		since, afterID := s.performerCursor()
		edit, err := s.createTestPerformerEdit(operation, details, &models.EditInput{
			Operation: operation, ID: new(performer.UUID()),
		}, nil)
		require.NoError(t, err)
		_, err = s.approveEdit(edit.ID)
		require.NoError(t, err)

		changes, err := s.client.changelog("performerChangelog", since, &afterID, nil)
		require.NoError(t, err)
		require.Len(t, changes, 1)
		assert.Equal(t, performer.ID, changes[0].ID)
		assert.Equal(t, operation == models.OperationEnumDestroy, changes[0].Deleted)
		assert.Nil(t, changes[0].RedirectTo)
	}

	checkEdit(models.OperationEnumModify, &models.PerformerEditDetailsInput{Height: new(170)})
	checkEdit(models.OperationEnumModify, &models.PerformerEditDetailsInput{Aliases: []string{"Stage name"}})
	checkEdit(models.OperationEnumModify, &models.PerformerEditDetailsInput{ImageIds: []uuid.UUID{image.ID}})
	checkEdit(models.OperationEnumModify, &models.PerformerEditDetailsInput{ImageIds: []uuid.UUID{}})
	checkEdit(models.OperationEnumDestroy, &models.PerformerEditDetailsInput{})
}

func TestPerformerChangelogMergePagination(t *testing.T) {
	s := createChangelogTestRunner(t)
	source, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	target, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	since, afterID := s.performerCursor()

	merge := &models.EditInput{Operation: models.OperationEnumMerge, ID: new(target.UUID()), MergeSourceIds: []uuid.UUID{source.UUID()}}
	edit, err := s.createTestPerformerEdit(merge.Operation, nil, merge, nil)
	require.NoError(t, err)
	_, err = s.approveEdit(edit.ID)
	require.NoError(t, err)

	// A merge updates both rows in one transaction. Only the ID distinguishes their cursors.
	ids := []string{source.ID, target.ID}
	slices.Sort(ids)
	for i, id := range ids {
		page, err := s.client.changelog("performerChangelog", since, &afterID, new(1))
		require.NoError(t, err)
		require.Len(t, page, 1)
		row := page[0]
		assert.Equal(t, id, row.ID)
		if i > 0 {
			assert.Equal(t, since, row.UpdatedAt)
		}
		if id == source.ID {
			assert.True(t, row.Deleted)
			assert.Equal(t, &target.ID, row.RedirectTo)
		} else {
			assert.False(t, row.Deleted)
			assert.Nil(t, row.RedirectTo)
		}
		since, afterID = row.UpdatedAt, uuid.FromStringOrNil(row.ID)
	}
	rest, err := s.client.changelog("performerChangelog", since, &afterID, nil)
	require.NoError(t, err)
	assert.Empty(t, rest)
}

func TestPerformerChangelogImageChanges(t *testing.T) {
	s := createChangelogTestRunner(t)
	image, err := s.createTestImage(400, 600)
	require.NoError(t, err)
	var linked []string
	for range 2 {
		p, err := s.createTestPerformer(&models.PerformerCreateInput{
			Name: s.generatePerformerName(), ImageIds: []uuid.UUID{image.ID},
		})
		require.NoError(t, err)
		linked = append(linked, p.ID)
	}

	since, afterID := s.performerCursor()
	checkPoll := func(want ...string) {
		t.Helper()
		changes, err := s.client.changelog("performerChangelog", since, &afterID, nil)
		require.NoError(t, err)
		var ids []string
		for _, change := range changes {
			ids = append(ids, change.ID)
			since, afterID = change.UpdatedAt, uuid.FromStringOrNil(change.ID)
		}
		assert.ElementsMatch(t, want, ids)
	}

	input := models.ImageUpdateInput{ID: image.ID, Types: []models.ImageTypeEnum{models.ImageTypeEnumShotPortrait}}
	_, err = s.resolver.Mutation().ImageUpdate(s.ctx, input)
	require.NoError(t, err)
	checkPoll(linked...)

	input.Date = new("2020-01-01")
	_, err = s.resolver.Mutation().ImageUpdate(s.ctx, input)
	require.NoError(t, err)
	checkPoll(linked...)

	_, err = s.resolver.Mutation().ImageUpdate(s.ctx, input)
	require.NoError(t, err)
	checkPoll()

	err = s.client.imageRevertCategorization(models.ImageRevertCategorizationInput{ID: image.ID})
	require.NoError(t, err)
	checkPoll(linked...)

	organize := models.ImageSetOrganizedInput{ID: image.ID, Organized: true}
	_, err = s.client.imageSetOrganized(organize)
	require.NoError(t, err)
	checkPoll(linked...)
	_, err = s.client.imageSetOrganized(organize)
	require.NoError(t, err)
	checkPoll()
	organize.Organized = false
	_, err = s.client.imageSetOrganized(organize)
	require.NoError(t, err)
	checkPoll(linked...)
}

func TestPerformerChangelogIgnoresSceneMembership(t *testing.T) {
	s := createChangelogTestRunner(t)
	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	since, afterID := s.performerCursor()
	scene, err := s.createTestScene(&models.SceneCreateInput{
		Date: "2020-01-01", Performers: []models.PerformerAppearanceInput{{PerformerID: performer.UUID()}},
	})
	require.NoError(t, err)
	_, err = s.client.updateScene(models.SceneUpdateInput{ID: scene.UUID(), Performers: []models.PerformerAppearanceInput{}})
	require.NoError(t, err)
	changes, err := s.client.changelog("performerChangelog", since, &afterID, nil)
	require.NoError(t, err)
	assert.Empty(t, changes)
}

func TestChangelogChainedMerges(t *testing.T) {
	for _, feed := range []string{"sceneChangelog", "performerChangelog", "studioChangelog", "tagChangelog"} {
		t.Run(feed, func(t *testing.T) {
			s := createChangelogTestRunner(t)
			create := func() uuid.UUID {
				t.Helper()
				var entity interface{ UUID() uuid.UUID }
				var err error
				switch feed {
				case "sceneChangelog":
					entity, err = s.createTestScene(nil)
				case "performerChangelog":
					entity, err = s.createTestPerformer(nil)
				case "studioChangelog":
					entity, err = s.createTestStudio(nil)
				case "tagChangelog":
					entity, err = s.createTestTag(nil)
				}
				require.NoError(t, err)
				return entity.UUID()
			}
			merge := func(source, target uuid.UUID) {
				t.Helper()
				input := &models.EditInput{Operation: models.OperationEnumMerge, ID: &target, MergeSourceIds: []uuid.UUID{source}}
				var edit *models.Edit
				var err error
				switch feed {
				case "sceneChangelog":
					edit, err = s.createTestSceneEdit(input.Operation, nil, input)
				case "performerChangelog":
					edit, err = s.createTestPerformerEdit(input.Operation, nil, input, nil)
				case "studioChangelog":
					edit, err = s.createTestStudioEdit(input.Operation, nil, input)
				case "tagChangelog":
					edit, err = s.createTestTagEdit(input.Operation, nil, input)
				}
				require.NoError(t, err)
				_, err = s.approveEdit(edit.ID)
				require.NoError(t, err)
			}

			// An unrelated redirect must stay out of the second poll.
			merge(create(), create())
			a, b, c := create(), create(), create()
			merge(a, b)
			first, err := s.client.changelog(feed, changelogEpoch, nil, nil)
			require.NoError(t, err)
			original := findChange(first, a.String())
			require.NotNil(t, original)
			require.Equal(t, new(b.String()), original.RedirectTo)

			// Resume from the end of the first poll, after both A and B.
			last := first[len(first)-1]
			afterID := uuid.FromStringOrNil(last.ID)
			merge(b, c)
			changes, err := s.client.changelog(feed, last.UpdatedAt, &afterID, nil)
			require.NoError(t, err)
			for _, source := range []uuid.UUID{a, b} {
				row := findChange(changes, source.String())
				require.NotNil(t, row, "missing redirect for %s", source)
				assert.True(t, row.Deleted)
				assert.Equal(t, new(c.String()), row.RedirectTo)
				assert.NotEqual(t, original.UpdatedAt, row.UpdatedAt)
			}
			target := findChange(changes, c.String())
			require.NotNil(t, target)
			assert.False(t, target.Deleted)
			assert.Nil(t, target.RedirectTo)
			assert.Len(t, changes, 3)
		})
	}
}
