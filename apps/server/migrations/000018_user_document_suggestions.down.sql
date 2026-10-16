DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM document_suggestions WHERE source = 'user') THEN
        RAISE EXCEPTION 'Cannot reverse user suggestions migration while user suggestions exist';
    END IF;
END $$;

DROP INDEX document_suggestions_machine_identity_idx;
CREATE UNIQUE INDEX document_suggestions_machine_identity_idx
    ON document_suggestions(normalization_version_id, span_id, suggestion_type,
        source_offset, source_length, suggested_text);

ALTER TABLE document_suggestions DROP CONSTRAINT document_suggestions_source_fields_check;
ALTER TABLE document_suggestions
    DROP COLUMN source,
    DROP COLUMN created_by,
    ALTER COLUMN source_offset SET NOT NULL,
    ALTER COLUMN source_length SET NOT NULL,
    ALTER COLUMN confidence SET NOT NULL;
