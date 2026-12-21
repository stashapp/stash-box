package performer

import (
	"strings"
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stretchr/testify/require"
)

func TestPerformerSortBreaksTiesByID(t *testing.T) {
	service := &Performer{}
	base := sq.Select("performers.id").From("performers")
	for _, sort := range models.AllPerformerSortEnum {
		for _, direction := range models.AllSortDirectionEnum {
			t.Run(sort.String()+"/"+direction.String(), func(t *testing.T) {
				input := models.PerformerQueryInput{Sort: sort, Direction: direction}
				if sort == models.PerformerSortEnumSharedSceneCount {
					input.PerformedWith = &uuid.Nil
				}
				sql, _, err := service.applyPerformerSort(base, input).ToSql()
				require.NoError(t, err)
				require.True(t, strings.HasSuffix(sql, ", performers.id "+direction.String()), sql)
			})
		}
	}
}
