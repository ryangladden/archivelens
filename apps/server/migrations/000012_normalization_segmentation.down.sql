DROP TABLE IF EXISTS document_segments;
DROP TABLE IF EXISTS segmentation_runs;
DROP TABLE IF EXISTS document_suggestions;
DROP TYPE IF EXISTS document_suggestion_state;
DROP TYPE IF EXISTS document_suggestion_type;
DROP TABLE IF EXISTS span_normalizations;
DROP TABLE IF EXISTS normalization_versions;
ALTER TABLE documents
    DROP COLUMN IF EXISTS segmentation_processing_state,
    DROP COLUMN IF EXISTS normalization_processing_state;
