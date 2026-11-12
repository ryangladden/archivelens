BEGIN;
ALTER TABLE discovery_result_window_items
    DROP CONSTRAINT IF EXISTS discovery_result_window_classified_source_check,
    DROP COLUMN IF EXISTS classified_run_id,
    DROP COLUMN IF EXISTS classified_segmentation_run_id,
    DROP COLUMN IF EXISTS classified_first_span_id,
    DROP COLUMN IF EXISTS classified_last_span_id;
COMMIT;
