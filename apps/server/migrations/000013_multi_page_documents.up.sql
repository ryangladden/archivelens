ALTER TABLE artifacts DROP CONSTRAINT artifacts_document_id_kind_key;
ALTER TABLE artifacts
    ADD COLUMN page_number integer,
    ADD COLUMN source_filename text,
    ADD COLUMN declared_mime_type text,
    ADD COLUMN attempt_id uuid REFERENCES job_attempts(id) ON DELETE CASCADE,
    ADD CONSTRAINT artifacts_page_number_check CHECK (page_number IS NULL OR page_number > 0);

UPDATE artifacts SET page_number = 1 WHERE page_number IS NULL;
ALTER TABLE artifacts ALTER COLUMN page_number SET NOT NULL;

CREATE UNIQUE INDEX artifacts_original_page_idx
    ON artifacts (document_id, kind, page_number) WHERE attempt_id IS NULL;
CREATE UNIQUE INDEX artifacts_attempt_page_idx
    ON artifacts (document_id, kind, page_number, attempt_id) WHERE attempt_id IS NOT NULL;
CREATE INDEX artifacts_document_kind_page_idx ON artifacts(document_id, kind, page_number);

UPDATE artifacts a SET
    source_filename = d.original_filename,
    declared_mime_type = d.declared_mime_type
FROM documents d
WHERE a.document_id = d.id AND a.kind = 'original';
