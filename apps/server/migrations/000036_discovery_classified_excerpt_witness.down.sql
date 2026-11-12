BEGIN;
ALTER TABLE discovery_result_window_items
    DROP CONSTRAINT IF EXISTS discovery_result_window_classified_excerpt_check,
    DROP COLUMN IF EXISTS classified_excerpt_fingerprint;
COMMIT;
