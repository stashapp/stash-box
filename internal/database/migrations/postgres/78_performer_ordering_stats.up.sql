CREATE MATERIALIZED VIEW performer_scene_stats AS
WITH credits AS (
    SELECT sp.performer_id, MIN(s.date)::TEXT AS debut, MAX(s.date)::TEXT AS last_scene,
           COUNT(*) AS scene_count
    FROM scene_performers sp
    JOIN scenes s ON s.id = sp.scene_id
    GROUP BY sp.performer_id
)
SELECT p.id AS performer_id, p.name AS performer_name,
       credits.debut, credits.last_scene, COALESCE(credits.scene_count, 0) AS scene_count
FROM performers p
LEFT JOIN credits ON credits.performer_id = p.id;

CREATE UNIQUE INDEX performer_scene_stats_performer_id_idx
    ON performer_scene_stats (performer_id);
CREATE INDEX performer_scene_stats_scene_count_idx
    ON performer_scene_stats (scene_count DESC, performer_name DESC, performer_id DESC);
CREATE INDEX performer_scene_stats_debut_desc_idx
    ON performer_scene_stats (debut DESC NULLS LAST, performer_name DESC, performer_id DESC);
CREATE INDEX performer_scene_stats_debut_asc_idx
    ON performer_scene_stats (debut ASC NULLS LAST, performer_name ASC, performer_id ASC);
CREATE INDEX performer_scene_stats_last_scene_desc_idx
    ON performer_scene_stats (last_scene DESC NULLS LAST, performer_name DESC, performer_id DESC);
CREATE INDEX performer_scene_stats_last_scene_asc_idx
    ON performer_scene_stats (last_scene ASC NULLS LAST, performer_name ASC, performer_id ASC);
ANALYZE performer_scene_stats;
