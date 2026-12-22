//go:build integration

package api_test

import (
	"slices"
	"testing"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/require"
)

func TestQueryScenesTitlePagination(t *testing.T) {
	s := createSceneTestRunner(t)
	studio, err := s.createTestStudio(nil)
	require.NoError(t, err)
	studioID := studio.UUID()
	create := func(title *string) string {
		t.Helper()
		scene, err := s.createTestScene(&models.SceneCreateInput{
			StudioID: &studioID, Title: title, Date: "2026-01-02",
		})
		require.NoError(t, err)
		return scene.ID
	}

	// Both repeated titles and NULL titles span page boundaries.
	title := s.generateSceneName()
	titled := []string{create(&title), create(&title), create(&title)}
	untitled := []string{create(nil), create(nil), create(nil)}
	slices.Sort(titled)
	slices.Sort(untitled)
	for _, direction := range models.AllSortDirectionEnum {
		t.Run(direction.String(), func(t *testing.T) {
			want := slices.Concat(titled, untitled)
			if direction == models.SortDirectionEnumDesc {
				slices.Reverse(want)
			}
			var got []string
			for page := 1; page <= 3; page++ {
				result, err := s.client.queryScenes(models.SceneQueryInput{
					Studios: &models.MultiIDCriterionInput{
						Modifier: models.CriterionModifierIncludes,
						Value:    []uuid.UUID{studioID},
					},
					Sort: models.SceneSortEnumTitle, Direction: direction, Page: page, PerPage: 2,
				})
				require.NoError(t, err)
				require.Equal(t, len(want), result.Count)
				require.Len(t, result.Scenes, 2)
				for _, scene := range result.Scenes {
					got = append(got, scene.ID)
				}
			}
			require.Equal(t, want, got)
		})
	}
}
