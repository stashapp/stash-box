DROP TABLE scene_search;
DROP INDEX IF EXISTS name_trgm_idx;

DROP FUNCTION update_performers CASCADE;

DROP FUNCTION update_scene CASCADE;

DROP FUNCTION insert_scene CASCADE;

DROP FUNCTION update_studio CASCADE;

DROP FUNCTION update_scene_performers CASCADE;
