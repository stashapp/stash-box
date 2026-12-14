-- A crop can reference a retained upload or an existing gallery image.
-- SET NULL so ImageDestroy's unconditional delete leaves a derived row on its own bytes.
-- Always flat: Recrop links to the source's original, never to the source.
ALTER TABLE images ADD COLUMN "original_image_id" uuid REFERENCES images("id") ON DELETE SET NULL;
CREATE INDEX images_original_image_id_idx ON images (original_image_id) WHERE original_image_id IS NOT NULL;

-- A row exists only while an image is counting down to removal. Changing
-- retention class starts a new grace period.
CREATE TABLE image_orphans (
    image_id uuid PRIMARY KEY REFERENCES images(id) ON DELETE CASCADE,
    retention_class text NOT NULL CHECK (retention_class IN ('historical', 'original', 'orphan')),
    orphaned_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX image_orphans_expiry_idx ON image_orphans (retention_class, orphaned_at);

-- Pending submissions protect both the displayed image and the source a
-- reviewer may need to recrop. An unlocked gallery crop also needs its source.
CREATE VIEW pending_image_references AS
WITH pending AS (
    SELECT jsonb_array_elements_text(NULLIF(data #> '{new_data,added_images}', 'null'::jsonb))::uuid AS id
    FROM edits WHERE status = 'PENDING'
    UNION ALL
    SELECT jsonb_array_elements_text(NULLIF(data #> '{new_data,removed_images}', 'null'::jsonb))::uuid
    FROM edits WHERE status = 'PENDING'
    UNION ALL
    SELECT (data->>'image')::uuid FROM drafts WHERE data->>'image' IS NOT NULL
)
SELECT id FROM pending
UNION ALL
SELECT i.original_image_id FROM pending p JOIN images i ON i.id = p.id
WHERE i.original_image_id IS NOT NULL;

-- A discarded crop must not keep its source alive indefinitely. Only
-- crops currently in a gallery participate in moderator sign-off.
CREATE VIEW published_crops AS
SELECT c.original_image_id, c.organized FROM images c
WHERE c.original_image_id IS NOT NULL AND (
    EXISTS (SELECT 1 FROM scene_images s WHERE s.image_id = c.id)
    OR EXISTS (SELECT 1 FROM performer_images p WHERE p.image_id = c.id)
    OR EXISTS (SELECT 1 FROM studio_images s WHERE s.image_id = c.id)
);

-- Keep the pending CTE outside this view so PostgreSQL can push candidate
-- IDs down to the relationship indexes during a batch recheck.
CREATE VIEW unreferenced_images AS
SELECT i.id FROM images i
WHERE NOT EXISTS (SELECT 1 FROM scene_images s WHERE s.image_id = i.id)
  AND NOT EXISTS (SELECT 1 FROM performer_images p WHERE p.image_id = i.id)
  AND NOT EXISTS (SELECT 1 FROM studio_images s WHERE s.image_id = i.id)
  AND NOT EXISTS (SELECT 1 FROM pending_image_references p WHERE p.id = i.id)
  AND NOT EXISTS (SELECT 1 FROM published_crops c WHERE c.original_image_id = i.id AND NOT c.organized);

-- An applied edit records publication even if the only surviving reference
-- is a removal. Match the indexed JSON expressions from migration 77.
CREATE VIEW image_retention_candidates AS
SELECT u.id, CASE
    WHEN EXISTS (
        SELECT 1 FROM edits e WHERE e.applied AND (
            (e.data #> '{new_data,added_images}') @> to_jsonb(ARRAY[u.id])
            OR (e.data #> '{new_data,removed_images}') @> to_jsonb(ARRAY[u.id])
        )
    ) THEN 'historical'
    WHEN EXISTS (SELECT 1 FROM published_crops c WHERE c.original_image_id = u.id) THEN 'original'
    ELSE 'orphan'
END AS retention_class
FROM unreferenced_images u;

-- Storage cleanup runs after commit. A crash or unavailable backend must
-- leave enough information for the next run to retry.
CREATE TABLE image_file_deletions (image_id uuid PRIMARY KEY);
