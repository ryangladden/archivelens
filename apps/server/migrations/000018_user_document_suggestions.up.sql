ALTER TABLE document_suggestions
    ADD COLUMN source text NOT NULL DEFAULT 'machine' CHECK (source IN ('machine', 'user')),
    ADD COLUMN created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ALTER COLUMN source_offset DROP NOT NULL,
    ALTER COLUMN source_length DROP NOT NULL,
    ALTER COLUMN confidence DROP NOT NULL;

ALTER TABLE document_suggestions
    ADD CONSTRAINT document_suggestions_source_fields_check CHECK (
        (source = 'machine' AND source_offset IS NOT NULL AND source_length IS NOT NULL AND confidence IS NOT NULL)
        OR (source = 'user' AND source_offset IS NULL AND source_length IS NULL AND confidence IS NULL)
    );

DROP INDEX document_suggestions_machine_identity_idx;
CREATE UNIQUE INDEX document_suggestions_machine_identity_idx
    ON document_suggestions(normalization_version_id, span_id, suggestion_type,
        source_offset, source_length, suggested_text)
    WHERE source = 'machine';
