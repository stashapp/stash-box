-- name: RefreshImageOrphans :execrows
-- Read applied edits once for the daily scan. DeleteExpiredImages rechecks
-- only the locked IDs using the edit indexes.
WITH detached AS MATERIALIZED (
    SELECT id FROM unreferenced_images
    WHERE sqlc.arg(historical)::boolean OR sqlc.arg(originals)::boolean OR sqlc.arg(orphans)::boolean
), published AS (
    SELECT jsonb_array_elements_text(
        COALESCE(data #> '{new_data,added_images}', '[]'::jsonb) ||
        COALESCE(data #> '{new_data,removed_images}', '[]'::jsonb)
    )::uuid AS id
    FROM edits WHERE applied
), historical AS MATERIALIZED (
    SELECT d.id FROM detached d WHERE EXISTS (SELECT 1 FROM published p WHERE p.id = d.id)
), eligible AS (
    SELECT id, 'historical'::text AS retention_class FROM historical WHERE sqlc.arg(historical)::boolean
    UNION ALL
    SELECT d.id, CASE WHEN c.id IS NULL THEN 'orphan' ELSE 'original' END
    FROM detached d
    LEFT JOIN (SELECT DISTINCT original_image_id AS id FROM published_crops) c ON c.id = d.id
    WHERE NOT EXISTS (SELECT 1 FROM historical h WHERE h.id = d.id)
      AND CASE WHEN c.id IS NULL THEN sqlc.arg(orphans)::boolean ELSE sqlc.arg(originals)::boolean END
), cleared AS (
    DELETE FROM image_orphans o WHERE NOT EXISTS (SELECT 1 FROM eligible e WHERE e.id = o.image_id)
)
INSERT INTO image_orphans (image_id, retention_class)
SELECT e.id, e.retention_class FROM eligible e
WHERE NOT EXISTS (
    SELECT 1 FROM image_orphans o WHERE o.image_id = e.id AND o.retention_class = e.retention_class
)
ON CONFLICT (image_id) DO UPDATE SET retention_class = excluded.retention_class, orphaned_at = now()
WHERE image_orphans.retention_class <> excluded.retention_class;

-- name: ResetImageRetention :exec
DELETE FROM image_orphans WHERE image_id = ANY($1::uuid[]);

-- name: LockExpiredImages :many
-- Lock the parent rows before rechecking references in a fresh snapshot.
SELECT i.id FROM image_orphans o JOIN images i ON i.id = o.image_id
WHERE i.id > sqlc.arg(after_id)::uuid AND (
    (o.retention_class = 'historical' AND sqlc.arg(historical_days)::int >= 0
        AND o.orphaned_at <= now() - sqlc.arg(historical_days)::int * interval '1 day')
 OR (o.retention_class = 'original' AND sqlc.arg(original_days)::int >= 0
        AND o.orphaned_at <= now() - sqlc.arg(original_days)::int * interval '1 day')
 OR (o.retention_class = 'orphan' AND sqlc.arg(orphan_days)::int >= 0
        AND o.orphaned_at <= now() - greatest(1, sqlc.arg(orphan_days)::int) * interval '1 day')
)
ORDER BY i.id LIMIT 250
FOR UPDATE OF i, o SKIP LOCKED;

-- name: DeleteExpiredImages :execrows
-- Recheck only the locked batch. Aggregating matching edits lets Postgres
-- use the two JSON indexes from migration 77 even for images with no history.
WITH candidates AS MATERIALIZED (
    SELECT u.id, CASE
        WHEN (
            SELECT bool_or(e.applied) FROM edits e
            WHERE (e.data #> '{new_data,added_images}') @> to_jsonb(ARRAY[u.id])
               OR (e.data #> '{new_data,removed_images}') @> to_jsonb(ARRAY[u.id])
        ) THEN 'historical'
        WHEN EXISTS (SELECT 1 FROM published_crops c WHERE c.original_image_id = u.id) THEN 'original'
        ELSE 'orphan'
    END AS retention_class
    FROM unreferenced_images u WHERE u.id = ANY($1::uuid[])
), deleted AS (
    DELETE FROM images i USING image_orphans o, candidates c
    WHERE i.id = o.image_id AND i.id = c.id AND o.retention_class = c.retention_class
    RETURNING i.id
)
INSERT INTO image_file_deletions (image_id) SELECT id FROM deleted;

-- name: PendingImageFileDeletions :many
SELECT image_id FROM image_file_deletions
WHERE image_id > $1 ORDER BY image_id LIMIT 250;

-- name: CompleteImageFileDeletions :exec
DELETE FROM image_file_deletions WHERE image_id = ANY($1::uuid[]);
