BEGIN;

ALTER TABLE segment_classifications
    DROP CONSTRAINT segment_classifications_secondary_scores_check,
    DROP COLUMN secondary_scores;

COMMIT;
