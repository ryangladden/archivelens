BEGIN;
ALTER TABLE discovery_result_window_items
    DROP CONSTRAINT IF EXISTS discovery_result_window_classified_rank_check,
    DROP COLUMN IF EXISTS classified_rank_fingerprint;
COMMIT;
