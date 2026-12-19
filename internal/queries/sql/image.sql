-- name: CreateImage :one
INSERT INTO images (id, url, width, height, checksum, date, organized, categorized_at, categorized_by, original_image_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: InsertImageFile :one
INSERT INTO images (id, checksum, width, height) VALUES ($1, $2, $3, $4)
ON CONFLICT (checksum) DO NOTHING
RETURNING *;

-- name: SetImageFileMetadata :one
UPDATE images
SET url = $2, date = $3, categorized_at = $4, categorized_by = $5, original_image_id = $6
WHERE id = $1 RETURNING *;

-- name: LockImageWrite :exec
-- Synchronize ambiguous commit recovery only with the transaction staging this UUID.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(image_id)::uuid::text, 0));

-- name: UpdateImage :one
UPDATE images SET url = $2, date = $3, categorized_at = $4, categorized_by = $5 WHERE id = $1
RETURNING *;

-- name: SetImageOrganized :one
UPDATE images SET organized = $2 WHERE id = $1
RETURNING *;

-- name: QueryUnorganizedImages :many
-- Categorized performer images awaiting moderator sign-off, once per image.
SELECT images.* FROM images
WHERE images.organized = false AND images.categorized_at IS NOT NULL
AND EXISTS (
    SELECT 1 FROM performer_images WHERE performer_images.image_id = images.id
)
AND (sqlc.narg('performer_id')::uuid IS NULL OR EXISTS (
    SELECT 1 FROM performer_images
    WHERE performer_images.image_id = images.id
    AND performer_images.performer_id = sqlc.narg('performer_id')
))
AND (sqlc.narg('user_id')::uuid IS NULL OR images.categorized_by = sqlc.narg('user_id'))
ORDER BY images.categorized_at DESC, images.id
LIMIT $1 OFFSET $2;

-- name: GetUnorganizedImageCount :one
SELECT COUNT(*) FROM images
WHERE images.organized = false AND images.categorized_at IS NOT NULL
AND EXISTS (
    SELECT 1 FROM performer_images WHERE performer_images.image_id = images.id
)
AND (sqlc.narg('performer_id')::uuid IS NULL OR EXISTS (
    SELECT 1 FROM performer_images
    WHERE performer_images.image_id = images.id
    AND performer_images.performer_id = sqlc.narg('performer_id')
))
AND (sqlc.narg('user_id')::uuid IS NULL OR images.categorized_by = sqlc.narg('user_id'));

-- name: DeleteImage :exec
DELETE FROM images WHERE id = $1;

-- name: FindImage :one
SELECT * FROM images WHERE id = $1;

-- name: ReuseImageByChecksum :one
-- Lock the match and its source while clearing their countdowns. If cleanup
-- already deleted the match, the caller can store the upload as a new image.
WITH matched AS (
    SELECT i.* FROM images i WHERE i.checksum = $1 FOR KEY SHARE
), original AS (
    SELECT i.id FROM images i WHERE i.id = (SELECT original_image_id FROM matched)
    FOR KEY SHARE
), reset AS (
    DELETE FROM image_orphans
    WHERE image_id = (SELECT id FROM matched) OR image_id = (SELECT id FROM original)
)
SELECT * FROM matched
WHERE original_image_id IS NULL OR EXISTS (SELECT 1 FROM original);

-- name: FindEditsByImageID :many
SELECT edits.*
FROM edits
WHERE (edits.data#>'{new_data,added_images}') @> to_jsonb(ARRAY[$1::uuid])
   OR (edits.data#>'{new_data,removed_images}') @> to_jsonb(ARRAY[$1::uuid])
ORDER BY edits.created_at DESC, edits.id DESC;

-- name: FindImagesBySceneID :many
SELECT images.* FROM images
LEFT JOIN scene_images as scenes_join on scenes_join.image_id = images.id
LEFT JOIN scenes on scenes_join.scene_id = scenes.id
WHERE scenes.id = $1;

-- name: FindImagesByStudioID :many
SELECT images.* FROM images
LEFT JOIN studio_images as studios_join on studios_join.image_id = images.id
LEFT JOIN studios on studios_join.studio_id = studios.id
WHERE studios.id = $1;

-- name: FindImagesByIds :many
SELECT * FROM images WHERE id = ANY($1::UUID[]);

-- name: FindImageIdsBySceneIds :many
SELECT scene_images.scene_id, scene_images.image_id
FROM scene_images
WHERE scene_images.scene_id = ANY($1::UUID[]);

-- name: FindImageIdsByPerformerIds :many
SELECT performer_images.performer_id, performer_images.image_id
FROM performer_images
WHERE performer_images.performer_id = ANY($1::UUID[]);

-- name: FindImageIdsByStudioIds :many
SELECT studio_images.studio_id, studio_images.image_id
FROM studio_images
WHERE studio_images.studio_id = ANY($1::UUID[]);

-- name: FindPerformerIdsByImageIds :many
SELECT * FROM performer_images
WHERE image_id = ANY($1::UUID[])
ORDER BY performer_id;

-- name: FindSceneIdsByImageIds :many
SELECT * FROM scene_images
WHERE image_id = ANY($1::UUID[])
ORDER BY scene_id;

-- name: FindStudioIdsByImageIds :many
SELECT * FROM studio_images
WHERE image_id = ANY($1::UUID[])
ORDER BY studio_id;
