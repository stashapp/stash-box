DROP TRIGGER IF EXISTS update_performer_search_name ON performers;
DROP TRIGGER IF EXISTS update_scene_search_title ON scenes;
DROP TRIGGER IF EXISTS insert_scene_search ON scenes;
DROP TRIGGER IF EXISTS update_studio_search_name ON studios;
DROP TRIGGER IF EXISTS update_scene_performers_search ON scene_performers;
DROP FUNCTION IF EXISTS update_performers();
DROP FUNCTION IF EXISTS update_scene();
DROP FUNCTION IF EXISTS insert_scene();
DROP FUNCTION IF EXISTS update_studio();
DROP FUNCTION IF EXISTS update_scene_performers();
DROP INDEX IF EXISTS scene_search_ts_idx;
DROP INDEX IF EXISTS scene_search_scene_id_idx;
DROP TABLE IF EXISTS scene_search;

DROP INDEX IF EXISTS name_trgm_idx;
DROP INDEX IF EXISTS disambiguation_trgm_idx;
DROP INDEX IF EXISTS performer_alias_trgm_idx;
