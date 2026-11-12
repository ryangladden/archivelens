BEGIN;
-- Older classified references lack an earlier content/citation witness. Never
-- fill one from current text: doing so would bless changed evidence.
DELETE FROM discovery_result_windows WHERE id IN (
    SELECT window_id FROM discovery_result_window_items
    WHERE excerpt_status='checked_classification'
);
ALTER TABLE discovery_result_window_items
    ADD COLUMN classified_excerpt_fingerprint bytea;
ALTER TABLE discovery_result_window_items
    ADD CONSTRAINT discovery_result_window_classified_excerpt_check CHECK (
        (excerpt_status='checked_classification' AND
            classified_excerpt_fingerprint IS NOT NULL AND octet_length(classified_excerpt_fingerprint)=32)
        OR (excerpt_status<>'checked_classification' AND classified_excerpt_fingerprint IS NULL)
    );
COMMIT;
