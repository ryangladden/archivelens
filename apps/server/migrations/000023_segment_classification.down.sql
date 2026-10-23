DROP TABLE IF EXISTS segment_classifications;
DROP TABLE IF EXISTS classification_runs;
ALTER TABLE documents DROP COLUMN IF EXISTS classification_processing_state;
