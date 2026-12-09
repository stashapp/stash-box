DROP TRIGGER fingerprints_phash_generation ON fingerprints;
DROP TRIGGER fingerprints_phash_truncate ON fingerprints;
DROP FUNCTION bump_phash_generation();
DROP FUNCTION truncate_phash_generations();
DROP TABLE phash_generations;

-- PostgreSQL folds identical notifications within a transaction. A sequence
-- distinguishes repeated transitions of the same row (including truncations).
CREATE SEQUENCE phash_event_seq CACHE 64;
CREATE FUNCTION notify_phash_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'TRUNCATE' THEN
        PERFORM pg_notify('phash_change', json_build_object('event', nextval('phash_event_seq'), 'action', 'clear')::text);
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND (OLD.id, OLD.hash, OLD.algorithm) IS NOT DISTINCT FROM
                            (NEW.id, NEW.hash, NEW.algorithm) THEN RETURN NULL; END IF;
    IF TG_OP <> 'INSERT' AND OLD.algorithm = 'PHASH' THEN
        IF TG_OP = 'DELETE' OR NEW.algorithm <> 'PHASH' OR NEW.id <> OLD.id THEN
            PERFORM pg_notify('phash_change', json_build_object('event', nextval('phash_event_seq'), 'action', 'delete', 'id', OLD.id)::text);
        END IF;
    END IF;
    IF TG_OP <> 'DELETE' AND NEW.algorithm = 'PHASH' THEN
        PERFORM pg_notify('phash_change', json_build_object('event', nextval('phash_event_seq'), 'action', 'put', 'id', NEW.id, 'hash', NEW.hash)::text);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER fingerprints_phash_change AFTER INSERT OR UPDATE OR DELETE ON fingerprints
FOR EACH ROW EXECUTE FUNCTION notify_phash_change();
CREATE TRIGGER fingerprints_phash_clear AFTER TRUNCATE ON fingerprints
FOR EACH STATEMENT EXECUTE FUNCTION notify_phash_change();
