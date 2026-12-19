package queries

import (
	"context"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/stashapp/stash-box/internal/models"
)

func (q *Queries) SceneChangelog(ctx context.Context, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	const stmt = `-- name: SceneChangelog :many
SELECT s.id, s.updated_at, s.deleted, r.target_id AS redirect_to
FROM scenes s
LEFT JOIN scene_redirects r ON r.source_id = s.id
WHERE (s.updated_at, s.id) > ($1::timestamp, $2::uuid)
ORDER BY s.updated_at, s.id
LIMIT $3`
	return q.changelog(ctx, stmt, since, afterID, limit)
}

func (q *Queries) PerformerChangelog(ctx context.Context, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	const stmt = `-- name: PerformerChangelog :many
SELECT p.id, p.updated_at, p.deleted, r.target_id AS redirect_to
FROM performers p
LEFT JOIN performer_redirects r ON r.source_id = p.id
WHERE (p.updated_at, p.id) > ($1::timestamp, $2::uuid)
ORDER BY p.updated_at, p.id
LIMIT $3`
	return q.changelog(ctx, stmt, since, afterID, limit)
}

func (q *Queries) StudioChangelog(ctx context.Context, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	const stmt = `-- name: StudioChangelog :many
SELECT s.id, s.updated_at, s.deleted, r.target_id AS redirect_to
FROM studios s
LEFT JOIN studio_redirects r ON r.source_id = s.id
WHERE (s.updated_at, s.id) > ($1::timestamp, $2::uuid)
ORDER BY s.updated_at, s.id
LIMIT $3`
	return q.changelog(ctx, stmt, since, afterID, limit)
}

func (q *Queries) TagChangelog(ctx context.Context, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	const stmt = `-- name: TagChangelog :many
SELECT t.id, t.updated_at, t.deleted, r.target_id AS redirect_to
FROM tags t
LEFT JOIN tag_redirects r ON r.source_id = t.id
WHERE (t.updated_at, t.id) > ($1::timestamp, $2::uuid)
ORDER BY t.updated_at, t.id
LIMIT $3`
	return q.changelog(ctx, stmt, since, afterID, limit)
}

func (q *Queries) changelog(ctx context.Context, stmt string, since time.Time, afterID uuid.UUID, limit int32) ([]models.EntityChange, error) {
	rows, err := q.db.Query(ctx, stmt, since.UTC(), afterID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[models.EntityChange])
}
