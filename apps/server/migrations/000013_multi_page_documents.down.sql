-- The legacy schema can represent only page one and one artifact of each kind.
-- Derived artifacts are reproducible; remove attempt-scoped and additional-page rows.
DELETE FROM artifacts WHERE attempt_id IS NOT NULL OR page_number <> 1;

DROP INDEX artifacts_document_kind_page_idx;
DROP INDEX artifacts_attempt_page_idx;
DROP INDEX artifacts_original_page_idx;
ALTER TABLE artifacts DROP CONSTRAINT artifacts_page_number_check;
ALTER TABLE artifacts DROP COLUMN attempt_id;
ALTER TABLE artifacts DROP COLUMN declared_mime_type;
ALTER TABLE artifacts DROP COLUMN source_filename;
ALTER TABLE artifacts DROP COLUMN page_number;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_document_id_kind_key UNIQUE (document_id, kind);
