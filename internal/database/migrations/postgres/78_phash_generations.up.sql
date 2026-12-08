-- The Go index caches immutable ranges of fingerprint IDs. Versions and
-- fingerprints change in the same transaction, including for external writers.
LOCK TABLE fingerprints IN SHARE ROW EXCLUSIVE MODE;
-- The legacy operator class can return no rows for an unconstrained index
-- scan, including when the planner uses it just for the PHASH predicate.
DROP INDEX IF EXISTS fingerprints_phash_idx;
CREATE TABLE phash_generations (bucket integer PRIMARY KEY, version bigint NOT NULL);
INSERT INTO phash_generations
SELECT DISTINCT id >> 18, 1 FROM fingerprints WHERE algorithm = 'PHASH';

CREATE OR REPLACE FUNCTION bump_phash_generation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND (OLD.id, OLD.hash, OLD.algorithm) IS NOT DISTINCT FROM
                            (NEW.id, NEW.hash, NEW.algorithm) THEN RETURN NULL; END IF;
    IF TG_OP <> 'INSERT' AND OLD.algorithm = 'PHASH' THEN
        INSERT INTO phash_generations VALUES (OLD.id >> 18, 1)
        ON CONFLICT (bucket) DO UPDATE SET version = phash_generations.version + 1;
    END IF;
    IF TG_OP <> 'DELETE' AND NEW.algorithm = 'PHASH' THEN
        INSERT INTO phash_generations VALUES (NEW.id >> 18, 1)
        ON CONFLICT (bucket) DO UPDATE SET version = phash_generations.version + 1;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER fingerprints_phash_generation AFTER INSERT OR UPDATE OR DELETE ON fingerprints
FOR EACH ROW EXECUTE FUNCTION bump_phash_generation();
CREATE OR REPLACE FUNCTION truncate_phash_generations() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE phash_generations SET version = version + 1;
    RETURN NULL;
END $$;
CREATE TRIGGER fingerprints_phash_truncate AFTER TRUNCATE ON fingerprints
FOR EACH STATEMENT EXECUTE FUNCTION truncate_phash_generations();
