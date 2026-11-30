ALTER TABLE performers ADD COLUMN birthplace_qid text
    CHECK (birthplace_qid ~ '^Q[1-9][0-9]{0,19}$');
CREATE INDEX performers_birthplace_idx ON performers (birthplace_qid) WHERE birthplace_qid IS NOT NULL;

CREATE TABLE birthplace_places (
    qid text PRIMARY KEY,
    label text,
    revision bigint,
    fetched_at timestamptz,
    next_fetch_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX birthplace_places_next_fetch_idx ON birthplace_places (next_fetch_at, qid);

CREATE TABLE birthplace_parents (
    place_qid text NOT NULL REFERENCES birthplace_places(qid),
    parent_qid text NOT NULL REFERENCES birthplace_places(qid),
    valid_period daterange NOT NULL,
    is_country boolean NOT NULL,
    PRIMARY KEY (place_qid, parent_qid, valid_period, is_country)
);

CREATE INDEX birthplace_parents_reverse_idx ON birthplace_parents (parent_qid, place_qid);

CREATE TABLE birthplace_ancestors (
    ancestor_qid text NOT NULL,
    place_qid text NOT NULL,
    valid_period daterange NOT NULL,
    is_country boolean NOT NULL,
    PRIMARY KEY (ancestor_qid, place_qid, valid_period, is_country)
);

CREATE INDEX birthplace_ancestors_place_idx ON birthplace_ancestors (place_qid, is_country, ancestor_qid);

CREATE TABLE wikidata_request_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    next_request_at timestamptz NOT NULL DEFAULT now(),
    consecutive_failures int NOT NULL DEFAULT 0
);
INSERT INTO wikidata_request_state DEFAULT VALUES;

CREATE FUNCTION birthplace_birth_period(value text) RETURNS daterange
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE
    first_day date;
BEGIN
    IF value ~ '^[0-9]{4}$' THEN
        first_day := (value || '-01-01')::date;
        RETURN daterange(first_day, (first_day + interval '1 year')::date);
    ELSIF value ~ '^[0-9]{4}-[0-9]{2}$' THEN
        first_day := (value || '-01')::date;
        RETURN daterange(first_day, (first_day + interval '1 month')::date);
    ELSIF value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$' THEN
        first_day := value::date;
        RETURN daterange(first_day, first_day + 1);
    END IF;
    RETURN NULL;
EXCEPTION WHEN datetime_field_overflow OR invalid_datetime_format THEN
    RETURN NULL;
END;
$$;

CREATE FUNCTION queue_performer_birthplace() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.birthplace_qid IS NOT NULL THEN
        INSERT INTO birthplace_places (qid) VALUES (NEW.birthplace_qid)
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER queue_performer_birthplace AFTER INSERT OR UPDATE OF birthplace_qid
ON performers FOR EACH ROW EXECUTE FUNCTION queue_performer_birthplace();
