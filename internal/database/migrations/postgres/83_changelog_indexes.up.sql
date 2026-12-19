-- Changelogs need the soft-deleted rows that the existing partial indexes omit.
CREATE INDEX scenes_updated_at_id_idx ON scenes (updated_at, id) INCLUDE (deleted);
CREATE INDEX performers_updated_at_id_idx ON performers (updated_at, id) INCLUDE (deleted);
CREATE INDEX studios_updated_at_id_idx ON studios (updated_at, id) INCLUDE (deleted);
CREATE INDEX tags_updated_at_id_idx ON tags (updated_at, id) INCLUDE (deleted);
