BEGIN;
-- Keep only revision identifiers, never classified labels, segment text,
-- snippets, Person IDs, raw query text or page numbers in a result window.
-- Earlier internal windows cannot prove their original classified source;
-- retire them rather than filling in invented run/span revisions. They were
-- not a public result route and have a maximum lifetime of 15 minutes.
DELETE FROM discovery_result_windows WHERE id IN (
    SELECT window_id FROM discovery_result_window_items
    WHERE excerpt_status='checked_classification'
);
ALTER TABLE discovery_result_window_items
    ADD COLUMN classified_run_id uuid,
    ADD COLUMN classified_segmentation_run_id uuid,
    ADD COLUMN classified_first_span_id uuid,
    ADD COLUMN classified_last_span_id uuid;
ALTER TABLE discovery_result_window_items
    ADD CONSTRAINT discovery_result_window_classified_source_check CHECK (
        (excerpt_status='checked_classification' AND
            classified_run_id IS NOT NULL AND classified_segmentation_run_id IS NOT NULL AND
            classified_first_span_id IS NOT NULL AND classified_last_span_id IS NOT NULL)
        OR
        (excerpt_status<>'checked_classification' AND
            classified_run_id IS NULL AND classified_segmentation_run_id IS NULL AND
            classified_first_span_id IS NULL AND classified_last_span_id IS NULL)
    );
COMMIT;
