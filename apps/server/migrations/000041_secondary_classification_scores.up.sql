BEGIN;

-- NULL means this historical row predates persisted candidate scores. An empty
-- object is reserved for a newly written segment with no eligible candidates.
-- Go validates the exact eligible set against the effective taxonomy (which
-- caps the emotion catalog at 64 labels); this SQL check also caps stored bytes.
ALTER TABLE segment_classifications
    ADD COLUMN secondary_scores jsonb,
    ADD CONSTRAINT segment_classifications_secondary_scores_check CHECK (
        secondary_scores IS NULL OR CASE
            WHEN jsonb_typeof(secondary_scores) = 'object' THEN
                octet_length(secondary_scores::text) <= 16384
            ELSE false
        END
    );

COMMENT ON COLUMN segment_classifications.secondary_scores IS
    'Persisted eligible secondary-emotion candidate scores; NULL means legacy scores were never stored.';

-- Before this migration, complete.emotions could include transient secondary
-- candidate keys (including neutral). Reconstruct only the already-persisted
-- base-score coverage, preserving each retained definition hash. Never infer
-- missing secondary scores from the selected winner or from a catalog entry.
WITH base_score_coverage AS MATERIALIZED (
    SELECT classified.classification_run_id, score.label, count(*) AS scored_rows
    FROM segment_classifications AS classified
    CROSS JOIN LATERAL jsonb_object_keys(classified.base_scores) AS score(label)
    GROUP BY classified.classification_run_id, score.label
), run_row_counts AS MATERIALIZED (
    SELECT run.id, run.expected_segment_count, count(classified.segment_id) AS stored_rows
    FROM classification_runs AS run
    LEFT JOIN segment_classifications AS classified ON classified.classification_run_id = run.id
    GROUP BY run.id, run.expected_segment_count
), repaired AS (
    SELECT run.id,
        COALESCE(
            jsonb_object_agg(claim.label, claim.definition) FILTER (
                WHERE counts.stored_rows = run.expected_segment_count
                  AND coverage.scored_rows = run.expected_segment_count
            ),
            '{}'::jsonb
        ) AS complete_emotions
    FROM classification_runs AS run
    JOIN run_row_counts AS counts ON counts.id = run.id
    LEFT JOIN LATERAL jsonb_each(
        CASE
            WHEN jsonb_typeof(run.taxonomy_manifest->'complete'->'emotions') = 'object'
                THEN run.taxonomy_manifest->'complete'->'emotions'
            ELSE '{}'::jsonb
        END
    ) AS claim(label, definition) ON true
    LEFT JOIN base_score_coverage AS coverage
        ON coverage.classification_run_id = run.id AND coverage.label = claim.label
    GROUP BY run.id, run.expected_segment_count, counts.stored_rows
)
UPDATE classification_runs AS run
SET taxonomy_manifest = jsonb_set(
    run.taxonomy_manifest,
    '{complete}',
    jsonb_set(
        CASE
            WHEN jsonb_typeof(run.taxonomy_manifest->'complete') = 'object'
                THEN run.taxonomy_manifest->'complete'
            ELSE '{}'::jsonb
        END,
        '{emotions}',
        repaired.complete_emotions,
        true
    ),
    true
)
FROM repaired
WHERE repaired.id = run.id;

COMMIT;
