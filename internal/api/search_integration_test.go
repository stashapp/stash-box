//go:build integration

package api_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/models"
)

type searchTestRunner struct {
	testRunner
}

func createSearchTestRunner(t *testing.T) *searchTestRunner {
	return &searchTestRunner{
		testRunner: *asModify(t),
	}
}

func (s *searchTestRunner) testSearchPerformerByTerm() {
	createdPerformer, err := s.createTestPerformer(nil)
	assert.NoError(s.t, err)

	result, err := s.resolver.Query().SearchPerformers(s.ctx, createdPerformer.Name, nil, nil, nil, nil)
	assert.NoError(s.t, err, "Error finding performer")

	performers, err := s.resolver.QueryPerformersResultType().Performers(s.ctx, result)
	assert.NoError(s.t, err, "Error resolving performers")

	// ensure returned performer is not nil
	assert.True(s.t, len(performers) > 0, "Did not find performer by name search")

	// ensure values were set
	assert.Equal(s.t, createdPerformer.UUID(), performers[0].ID)
}

func (s *searchTestRunner) testSearchPerformerByID() {
	createdPerformer, err := s.createTestPerformer(nil)
	assert.NoError(s.t, err)

	result, err := s.resolver.Query().SearchPerformers(s.ctx, "   "+createdPerformer.ID, nil, nil, nil, nil)
	assert.NoError(s.t, err, "Error finding performer")

	performers := result.SearchResults.Performers

	// ensure returned performer is not nil
	assert.True(s.t, len(performers) > 0, "Did not find performer by name search")

	// ensure values were set
	assert.Equal(s.t, createdPerformer.UUID(), performers[0].ID)
}

func (s *searchTestRunner) testSearchPerformerByNonExistentID() {
	// Search for a non-existent performer ID should return empty result, not error
	nonExistentID := "00000000-0000-0000-0000-000000000000"
	result, err := s.resolver.Query().SearchPerformers(s.ctx, nonExistentID, nil, nil, nil, nil)
	assert.NoError(s.t, err, "Should not error when performer not found")
	assert.Equal(s.t, 0, len(result.SearchResults.Performers), "Should return empty result for non-existent ID")
}

func (s *searchTestRunner) testSearchSceneByTerm() {
	createdStudio, err := s.createTestStudio(nil)
	assert.NoError(s.t, err)
	studioID := createdStudio.UUID()

	title := "scene search title"
	date := "2019-02-03"
	input := models.SceneCreateInput{
		Title:    &title,
		Date:     date,
		StudioID: &studioID,
	}
	createdScene, err := s.createTestScene(&input)
	assert.NoError(s.t, err)

	result, err := s.resolver.Query().SearchScenes(s.ctx, *createdScene.Title+" "+*createdScene.Date, nil, nil, nil)
	assert.NoError(s.t, err, "Error finding scene")

	scenes := result.SearchResults.Scenes

	assert.True(s.t, len(scenes) > 0, "Did not find scene by search")

	// ensure correct scene
	assert.Equal(s.t, createdScene.UUID(), scenes[0].ID)
}

func (s *searchTestRunner) testSearchSceneByID() {
	createdScene, err := s.createTestScene(nil)
	assert.NoError(s.t, err)

	result, err := s.resolver.Query().SearchScenes(s.ctx, "   "+createdScene.ID, nil, nil, nil)
	assert.NoError(s.t, err, "Error finding scene")

	scenes := result.SearchResults.Scenes

	// ensure a scene is returned
	assert.True(s.t, len(scenes) > 0, "Did not find scene by id search")

	// ensure correct scene
	assert.Equal(s.t, createdScene.UUID(), scenes[0].ID)
}

func (s *searchTestRunner) testSearchTagByTerm() {
	createdTag, err := s.createTestTag(nil)
	assert.NoError(s.t, err)

	tags, err := s.resolver.Query().SearchTag(s.ctx, createdTag.Name, nil)
	assert.NoError(s.t, err, "Error finding tag")

	// ensure returned tag is not nil
	assert.True(s.t, len(tags) > 0, "Did not find tag by name search")

	// ensure values were set
	assert.Equal(s.t, createdTag.UUID(), tags[0].ID)
}

func (s *searchTestRunner) testSearchTagByID() {
	createdTag, err := s.createTestTag(nil)
	assert.NoError(s.t, err)

	tags, err := s.resolver.Query().SearchTag(s.ctx, "   "+createdTag.ID, nil)
	assert.NoError(s.t, err, "Error finding tag")

	// ensure returned tag is not nil
	assert.True(s.t, len(tags) > 0, "Did not find tag by name search")

	// ensure values were set
	assert.Equal(s.t, createdTag.UUID(), tags[0].ID)
}

func TestSearchPerformerByTerm(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchPerformerByTerm()
}

func TestSearchPerformerByID(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchPerformerByID()
}

func TestSearchPerformerByNonExistentID(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchPerformerByNonExistentID()
}

func TestSearchSceneByTerm(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchSceneByTerm()
}

func TestSearchRejectsOversizedPage(t *testing.T) {
	s := createSearchTestRunner(t)
	for _, tc := range []struct {
		field, term, param string
	}{
		{"searchScenes", "https://example.org/shared", "per_page"},
		{"searchPerformers", "https://example.org/shared", "per_page"},
		{"searchScenes", "scene", "limit"},
		{"searchPerformers", "performer", "limit"},
		{"searchScene", "scene", "limit"},
		{"searchPerformer", "performer", "limit"},
		{"searchTag", uuid.Nil.String(), "limit"},
		{"searchStudio", uuid.Nil.String(), "limit"},
	} {
		t.Run(tc.field+"/"+tc.param, func(t *testing.T) {
			query := `{ ` + tc.field + `(term: "` + tc.term + `", ` + tc.param + `: 101) { __typename } }`
			var response map[string]any
			err := s.client.Post(query, &response)
			require.ErrorContains(t, err, tc.param+" must be at most 100")
		})
	}
}

func TestSearchURLPagination(t *testing.T) {
	s := createSearchTestRunner(t)
	site, err := s.createTestSite(&models.SiteCreateInput{
		Name:       s.generateSiteName(),
		ValidTypes: []models.ValidSiteTypeEnum{models.ValidSiteTypeEnumScene, models.ValidSiteTypeEnumPerformer},
	})
	require.NoError(t, err)
	urls := []models.URL{{URL: "https://example.org/Shared", SiteID: site.ID}}
	var scenes, performers []string
	for range 3 {
		scene, err := s.createTestScene(&models.SceneCreateInput{
			Title: new(s.generateSceneName()), Date: "2026-01-02", Urls: urls,
		})
		require.NoError(t, err)
		scenes = append(scenes, scene.ID)
		performer, err := s.createTestPerformer(&models.PerformerCreateInput{
			Name: s.generatePerformerName(), Urls: urls,
		})
		require.NoError(t, err)
		performers = append(performers, performer.ID)
	}
	slices.Sort(scenes)
	slices.Sort(performers)

	const query = `query SearchByURL($page: Int!) {
		searchScenes(term: "https://example.org/shared", page: $page, per_page: 2) {
			count
			items: scenes { id }
		}
		searchPerformers(term: "https://example.org/shared", page: $page, per_page: 2) {
			count
			items: performers { id }
		}
	}`
	type result struct {
		Count int
		Items []struct{ ID string }
	}
	for page := 1; page <= 3; page++ {
		var response struct{ SearchScenes, SearchPerformers result }
		require.NoError(t, s.client.Post(query, &response, client.Var("page", page)))
		check := func(got result, ids []string) {
			t.Helper()
			require.Equal(t, len(ids), got.Count)
			want := ids[min((page-1)*2, len(ids)):min(page*2, len(ids))]
			require.Len(t, got.Items, len(want))
			for i, id := range want {
				require.Equal(t, id, got.Items[i].ID)
			}
		}
		check(response.SearchScenes, scenes)
		check(response.SearchPerformers, performers)
	}
}

func TestSearchScenesMaxPageSize(t *testing.T) {
	s := createSearchTestRunner(t)
	term := "paginationprobe"
	for range 101 {
		_, err := s.createTestScene(&models.SceneCreateInput{Title: &term, Date: "2026-01-02"})
		require.NoError(t, err)
	}

	first, err := s.resolver.Query().SearchScenes(s.ctx, term, nil, nil, new(100))
	require.NoError(t, err)
	require.Len(t, first.SearchResults.Scenes, 100)
	require.Equal(t, 101, first.SearchResults.Count)

	second, err := s.resolver.Query().SearchScenes(s.ctx, term, nil, new(2), new(100))
	require.NoError(t, err)
	require.Len(t, second.SearchResults.Scenes, 1)
	require.Equal(t, 101, second.SearchResults.Count)
	for _, scene := range first.SearchResults.Scenes {
		require.NotEqual(t, scene.ID, second.SearchResults.Scenes[0].ID)
	}

	legacy, err := s.resolver.Query().SearchScene(s.ctx, term, new(100))
	require.NoError(t, err)
	require.Len(t, legacy, 100)
}

func TestSearchSceneByID(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchSceneByID()
}

func TestSearchTagByTerm(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchTagByTerm()
}

func TestSearchTagByID(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchTagByID()
}

func (s *searchTestRunner) testSearchPerformerFacets() {
	// Create performers with different genders
	female := models.GenderEnumFemale
	male := models.GenderEnumMale

	input1 := models.PerformerCreateInput{
		Name:   "Test Facet Performer Female",
		Gender: &female,
	}
	_, err := s.createTestPerformer(&input1)
	assert.NoError(s.t, err)

	input2 := models.PerformerCreateInput{
		Name:   "Test Facet Performer Male",
		Gender: &male,
	}
	_, err = s.createTestPerformer(&input2)
	assert.NoError(s.t, err)

	// Search and check facets
	result, err := s.resolver.Query().SearchPerformers(s.ctx, "Test Facet Performer", nil, nil, nil, nil)
	assert.NoError(s.t, err, "Error searching performers")

	performers, err := s.resolver.QueryPerformersResultType().Performers(s.ctx, result)
	assert.NoError(s.t, err, "Error resolving performers")
	assert.True(s.t, len(performers) >= 2, "Should find at least 2 performers")

	// Check facets are present
	facets, err := s.resolver.QueryPerformersResultType().Facets(s.ctx, result)
	assert.NoError(s.t, err, "Error resolving facets")
	assert.NotNil(s.t, facets, "Facets should be present for search results")
}

func (s *searchTestRunner) testQueryPerformerNoFacets() {
	// queryPerformers should return nil facets
	input := models.PerformerQueryInput{
		Page:    1,
		PerPage: 10,
	}
	queryResult, err := s.resolver.Query().QueryPerformers(s.ctx, input)
	assert.NoError(s.t, err)

	// Get facets via resolver
	facets, err := s.resolver.QueryPerformersResultType().Facets(s.ctx, queryResult)
	assert.NoError(s.t, err)
	assert.Nil(s.t, facets, "Facets should be nil for queryPerformers")
}

func TestSearchPerformerFacets(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testSearchPerformerFacets()
}

func TestQueryPerformerNoFacets(t *testing.T) {
	pt := createSearchTestRunner(t)
	pt.testQueryPerformerNoFacets()
}

func TestStudioSearchRefreshesNetworkAndScene(t *testing.T) {
	s := createSceneTestRunner(t)
	network, err := s.createTestStudio(&models.StudioCreateInput{Name: "Meridianprobe"})
	require.NoError(t, err)
	networkID := network.UUID()
	child, err := s.createTestStudio(&models.StudioCreateInput{Name: "Azimuthprobe", ParentID: &networkID, Aliases: []string{"Zenithprobe"}})
	require.NoError(t, err)
	childID := child.UUID()
	title := "Sundialprobe"
	scene, err := s.createTestScene(&models.SceneCreateInput{Title: &title, Date: "2021-05-01", StudioID: &childID})
	require.NoError(t, err)
	rows, err := s.resolver.Query().SearchStudio(s.ctx, "Meridianprobe", nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, networkID, rows[0].ID)
	assert.Equal(t, childID, rows[1].ID)
	rows, err = s.resolver.Query().SearchStudio(s.ctx, "Zenithprobe", nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, childID, rows[0].ID)
	old := "Meridianprobe Sundialprobe"
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &old}, []uuid.UUID{scene.UUID()})
	name := "Polarisprobe"
	_, err = s.resolver.Mutation().StudioUpdate(s.ctx, models.StudioUpdateInput{ID: networkID, Name: &name})
	require.NoError(t, err)
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &old}, nil)
	updated := "Polarisprobe Sundialprobe"
	s.verifyQueryScenesResult(models.SceneQueryInput{Text: &updated}, []uuid.UUID{scene.UUID()})
	rows, err = s.resolver.Query().SearchStudio(s.ctx, name, nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, childID, rows[1].ID)
}

// Writes through a separate connection must reach search even when there is no
// application transaction hook to wake the indexer.
func TestSearchNotificationAfterCommit(t *testing.T) {
	s := createSearchTestRunner(t)
	studio, err := s.createTestStudio(&models.StudioCreateInput{Name: "Notificationbefore"})
	require.NoError(t, err)
	second, err := s.createTestStudio(&models.StudioCreateInput{Name: "Notificationsecond"})
	require.NoError(t, err)
	url := os.Getenv("POSTGRES_DB")
	if url == "" {
		url = "postgres@localhost/stash-box-test?sslmode=disable"
	}
	conn, err := pgx.Connect(s.ctx, "postgres://"+url)
	require.NoError(t, err)
	defer conn.Close(s.ctx)
	tx, err := conn.Begin(s.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(s.ctx) }()
	const newName = "Notificationafter"
	_, err = tx.Exec(s.ctx, "UPDATE studios SET name=$1 WHERE id=$2", newName, studio.UUID())
	require.NoError(t, err)
	// Touch both IDs in one transaction, including two changes to the first.
	_, err = tx.Exec(s.ctx, "UPDATE studios SET name=$1 WHERE id=$2", "Notificationfinal", studio.UUID())
	require.NoError(t, err)
	_, err = tx.Exec(s.ctx, "UPDATE studios SET name=$1 WHERE id=$2", "Notificationpaired", second.UUID())
	require.NoError(t, err)
	result, err := s.resolver.Query().SearchStudio(s.ctx, newName, nil)
	require.NoError(t, err)
	require.Empty(t, result)
	require.NoError(t, tx.Commit(s.ctx))
	require.Eventually(t, func() bool {
		rows, err := s.resolver.Query().SearchStudio(s.ctx, "Notificationfinal", nil)
		if err != nil || len(rows) != 1 || rows[0].ID != studio.UUID() {
			return false
		}
		paired, err := s.resolver.Query().SearchStudio(s.ctx, "Notificationpaired", nil)
		return err == nil && len(paired) == 1 && paired[0].ID == second.UUID()
	}, 5*time.Second, 10*time.Millisecond)
}
