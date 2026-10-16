UPDATE span_normalizations
SET normalized_content = reviewed_content,
    reviewed_content = NULL,
    updated_at = now()
WHERE reviewed_content IS NOT NULL;

UPDATE segmentation_runs SET status='failed',updated_at=now() WHERE status='stale';
ALTER TABLE segmentation_runs DROP CONSTRAINT segmentation_runs_status_check;
ALTER TABLE segmentation_runs ADD CONSTRAINT segmentation_runs_status_check
    CHECK (status IN ('processing', 'succeeded', 'failed'));

DROP TABLE document_span_modifications;
ALTER TABLE document_suggestions DROP CONSTRAINT document_suggestions_content_range_pair_check;
ALTER TABLE document_suggestions DROP COLUMN content_offset, DROP COLUMN content_length;
ALTER TABLE span_normalizations DROP COLUMN reviewed_content;
