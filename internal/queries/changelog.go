package queries

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/stashapp/stash-box/internal/models"
)

const changelogSQL = `-- name: %s :many
SELECT e.id, e.updated_at, e.deleted, r.target_id AS redirect_to
FROM %s e
LEFT JOIN %s r ON r.source_id = e.id
WHERE (e.updated_at, e.id) > ($1::timestamp, $2::uuid)
ORDER BY e.updated_at, e.id
LIMIT $3`

var changelogQueries = map[models.TargetTypeEnum]string{
	models.TargetTypeEnumScene:     fmt.Sprintf(changelogSQL, "SceneChangelog", "scenes", "scene_redirects"),
	models.TargetTypeEnumPerformer: fmt.Sprintf(changelogSQL, "PerformerChangelog", "performers", "performer_redirects"),
	models.TargetTypeEnumStudio:    fmt.Sprintf(changelogSQL, "StudioChangelog", "studios", "studio_redirects"),
	models.TargetTypeEnumTag:       fmt.Sprintf(changelogSQL, "TagChangelog", "tags", "tag_redirects"),
}

func (q *Queries) Changelog(ctx context.Context, target models.TargetTypeEnum, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	stmt, ok := changelogQueries[target]
	if !ok {
		return nil, fmt.Errorf("unsupported changelog target %q", target)
	}

	rows, err := q.db.Query(ctx, stmt, since.UTC(), afterID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[models.EntityChange])
}
