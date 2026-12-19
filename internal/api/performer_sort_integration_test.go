//go:build integration

package api_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/require"
)

func TestQueryPerformersDatePagination(t *testing.T) {
	s := createPerformerTestRunner(t)
	prefix := s.generatePerformerName() + "-date-sort-"
	create := func(suffix string, year int) string {
		t.Helper()
		input := models.PerformerCreateInput{Name: prefix + suffix}
		if year != 0 {
			birth, death := strconv.Itoa(year-20), strconv.Itoa(year+10)
			input.Birthdate = &birth
			input.Deathdate = &death
			input.CareerStartYear = &year
		}
		p, err := s.createTestPerformer(&input)
		require.NoError(t, err)
		return p.ID
	}

	// The tied group spans two pages in both directions.
	tied := []string{create("a", 2000), create("b", 2000), create("c", 2000)}
	later := create("later", 2005)
	missing := []string{create("unknown-a", 0), create("unknown-b", 0)}
	slices.Sort(tied)
	slices.Sort(missing)

	for _, sort := range []models.PerformerSortEnum{
		models.PerformerSortEnumBirthdate, models.PerformerSortEnumDeathdate, models.PerformerSortEnumCareerStartYear,
	} {
		for _, direction := range models.AllSortDirectionEnum {
			t.Run(sort.String()+"/"+direction.String(), func(t *testing.T) {
				want := []string{tied[0], tied[1], tied[2], later, missing[0], missing[1]}
				if direction == models.SortDirectionEnumDesc {
					want = []string{later, tied[2], tied[1], tied[0], missing[1], missing[0]}
				}
				var got []string
				for page := 1; page <= 3; page++ {
					result, err := s.client.queryPerformers(models.PerformerQueryInput{
						Names: &prefix, Sort: sort, Direction: direction, Page: page, PerPage: 2,
					})
					require.NoError(t, err)
					require.Equal(t, len(want), result.Count)
					require.Len(t, result.Performers, 2)
					for _, p := range result.Performers {
						got = append(got, p.ID)
					}
				}
				require.Equal(t, want, got)
			})
		}
	}
}
