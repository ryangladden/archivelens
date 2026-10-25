DROP INDEX IF EXISTS document_suggestions_person_reference_idx;
ALTER TABLE document_suggestions
    DROP CONSTRAINT IF EXISTS document_suggestions_person_reference_check,
    DROP COLUMN IF EXISTS person_id;
