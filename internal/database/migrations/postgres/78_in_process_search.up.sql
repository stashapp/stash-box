-- Remove triggers before their functions and tables on existing installations.
DROP TRIGGER IF EXISTS trg_performer_search_on_alias_delete ON performer_aliases;
DROP TRIGGER IF EXISTS trg_performer_search_on_alias_insert ON performer_aliases;
DROP TRIGGER IF EXISTS trg_performer_search_on_performer ON performers;
DROP TRIGGER IF EXISTS trg_scene_search_on_performer ON performers;
DROP TRIGGER IF EXISTS trg_scene_search_on_scene ON scenes;
DROP TRIGGER IF EXISTS trg_scene_search_on_sp_delete ON scene_performers;
DROP TRIGGER IF EXISTS trg_scene_search_on_sp_insert ON scene_performers;
DROP TRIGGER IF EXISTS trg_scene_search_on_studio ON studios;
DROP TRIGGER IF EXISTS trg_scene_search_on_studio_alias_delete ON studio_aliases;
DROP TRIGGER IF EXISTS trg_scene_search_on_studio_alias_insert ON studio_aliases;
DROP TRIGGER IF EXISTS trg_studio_search_on_alias_delete ON studio_aliases;
DROP TRIGGER IF EXISTS trg_studio_search_on_alias_insert ON studio_aliases;
DROP TRIGGER IF EXISTS trg_studio_search_on_studio ON studios;
DROP TRIGGER IF EXISTS trg_tag_search_on_alias_delete ON tag_aliases;
DROP TRIGGER IF EXISTS trg_tag_search_on_alias_insert ON tag_aliases;
DROP TRIGGER IF EXISTS trg_tag_search_on_tag ON tags;
DROP FUNCTION IF EXISTS trg_performer_aliases_deleted();
DROP FUNCTION IF EXISTS trg_performer_aliases_inserted();
DROP FUNCTION IF EXISTS trg_performer_changed();
DROP FUNCTION IF EXISTS trg_performer_changed_scenes();
DROP FUNCTION IF EXISTS trg_scene_changed();
DROP FUNCTION IF EXISTS trg_scene_performers_deleted();
DROP FUNCTION IF EXISTS trg_scene_performers_inserted();
DROP FUNCTION IF EXISTS trg_studio_aliases_deleted();
DROP FUNCTION IF EXISTS trg_studio_aliases_deleted_scenes();
DROP FUNCTION IF EXISTS trg_studio_aliases_inserted();
DROP FUNCTION IF EXISTS trg_studio_aliases_inserted_scenes();
DROP FUNCTION IF EXISTS trg_studio_changed();
DROP FUNCTION IF EXISTS trg_studio_changed_scenes();
DROP FUNCTION IF EXISTS trg_tag_aliases_deleted();
DROP FUNCTION IF EXISTS trg_tag_aliases_inserted();
DROP FUNCTION IF EXISTS trg_tag_changed();
DROP FUNCTION IF EXISTS upsert_performer_search(pid UUID);
DROP FUNCTION IF EXISTS upsert_scene_search(sid UUID);
DROP FUNCTION IF EXISTS upsert_studio_search(sid UUID);
DROP FUNCTION IF EXISTS upsert_tag_search(tid UUID);
DROP TABLE IF EXISTS scene_search, performer_search, studio_search, tag_search;
DROP EXTENSION IF EXISTS pg_search;

CREATE TABLE search_pending (
    kind text NOT NULL,
    entity_id uuid NOT NULL,
    PRIMARY KEY (kind, entity_id)
);

CREATE FUNCTION enqueue_search_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    entity uuid;

BEGIN
    -- Include both owners when an association moves.
    FOR entity IN SELECT DISTINCT v FROM unnest(ARRAY[(to_jsonb(OLD)->>TG_ARGV[1])::uuid, (to_jsonb(NEW)->>TG_ARGV[1])::uuid]) v WHERE v IS NOT NULL LOOP
        INSERT INTO search_pending VALUES (TG_ARGV[0],entity)
            ON CONFLICT (kind,entity_id) DO UPDATE SET entity_id=excluded.entity_id;
        IF TG_ARGV[0]='performer' AND TG_TABLE_NAME='performers' AND
           (TG_OP <> 'UPDATE' OR to_jsonb(OLD)->'name' IS DISTINCT FROM to_jsonb(NEW)->'name') THEN
            INSERT INTO search_pending SELECT DISTINCT 'scene',scene_id FROM scene_performers WHERE performer_id=entity
                ON CONFLICT (kind,entity_id) DO UPDATE SET entity_id=excluded.entity_id;
        ELSIF TG_ARGV[0]='studio' THEN
            INSERT INTO search_pending SELECT 'studio',id FROM studios WHERE parent_studio_id=entity
                ON CONFLICT (kind,entity_id) DO UPDATE SET entity_id=excluded.entity_id;
            INSERT INTO search_pending SELECT 'scene',s.id FROM scenes s JOIN studios t ON t.id=s.studio_id
                WHERE t.id=entity OR t.parent_studio_id=entity
                ON CONFLICT (kind,entity_id) DO UPDATE SET entity_id=excluded.entity_id;
        END IF;
    END LOOP;
    PERFORM pg_notify('stash_search_changed', '');
    RETURN NULL;
END;
$$;
CREATE TRIGGER search_change AFTER INSERT OR DELETE ON scenes
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('scene', 'id');
CREATE TRIGGER search_update AFTER UPDATE OF title,code,date,studio_id,deleted ON scenes
FOR EACH ROW WHEN (ROW(OLD.title, OLD.code, OLD.date, OLD.studio_id, OLD.deleted) IS DISTINCT FROM ROW(NEW.title, NEW.code, NEW.date, NEW.studio_id, NEW.deleted))
EXECUTE FUNCTION enqueue_search_change('scene', 'id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON scene_performers
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('scene', 'scene_id');
CREATE TRIGGER search_update AFTER UPDATE OF scene_id,performer_id,"as" ON scene_performers
FOR EACH ROW WHEN (ROW(OLD.scene_id, OLD.performer_id, OLD."as") IS DISTINCT FROM ROW(NEW.scene_id, NEW.performer_id, NEW."as"))
EXECUTE FUNCTION enqueue_search_change('scene', 'scene_id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON performers
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('performer', 'id');
CREATE TRIGGER search_update AFTER UPDATE OF name,disambiguation,gender,deleted ON performers
FOR EACH ROW WHEN (ROW(OLD.name, OLD.disambiguation, OLD.gender, OLD.deleted) IS DISTINCT FROM ROW(NEW.name, NEW.disambiguation, NEW.gender, NEW.deleted))
EXECUTE FUNCTION enqueue_search_change('performer', 'id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON performer_aliases
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('performer', 'performer_id');
CREATE TRIGGER search_update AFTER UPDATE OF performer_id,alias ON performer_aliases
FOR EACH ROW WHEN (ROW(OLD.performer_id, OLD.alias) IS DISTINCT FROM ROW(NEW.performer_id, NEW.alias))
EXECUTE FUNCTION enqueue_search_change('performer', 'performer_id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON studios
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('studio', 'id');
CREATE TRIGGER search_update AFTER UPDATE OF name,parent_studio_id,deleted ON studios
FOR EACH ROW WHEN (ROW(OLD.name, OLD.parent_studio_id, OLD.deleted) IS DISTINCT FROM ROW(NEW.name, NEW.parent_studio_id, NEW.deleted))
EXECUTE FUNCTION enqueue_search_change('studio', 'id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON studio_aliases
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('studio', 'studio_id');
CREATE TRIGGER search_update AFTER UPDATE OF studio_id,alias ON studio_aliases
FOR EACH ROW WHEN (ROW(OLD.studio_id, OLD.alias) IS DISTINCT FROM ROW(NEW.studio_id, NEW.alias))
EXECUTE FUNCTION enqueue_search_change('studio', 'studio_id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON tags
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('tag', 'id');
CREATE TRIGGER search_update AFTER UPDATE OF name,deleted ON tags
FOR EACH ROW WHEN (ROW(OLD.name, OLD.deleted) IS DISTINCT FROM ROW(NEW.name, NEW.deleted))
EXECUTE FUNCTION enqueue_search_change('tag', 'id');

CREATE TRIGGER search_change AFTER INSERT OR DELETE ON tag_aliases
FOR EACH ROW EXECUTE FUNCTION enqueue_search_change('tag', 'tag_id');
CREATE TRIGGER search_update AFTER UPDATE OF tag_id,alias ON tag_aliases
FOR EACH ROW WHEN (ROW(OLD.tag_id, OLD.alias) IS DISTINCT FROM ROW(NEW.tag_id, NEW.alias))
EXECUTE FUNCTION enqueue_search_change('tag', 'tag_id');
