ALTER TABLE document_suggestions
    ADD COLUMN person_id uuid REFERENCES persons(id) ON DELETE CASCADE,
    ADD CONSTRAINT document_suggestions_person_reference_check
        CHECK (person_id IS NULL OR (suggestion_type = 'person' AND state = 'accepted'));

CREATE INDEX document_suggestions_person_reference_idx
    ON document_suggestions(person_id, document_id, content_offset)
    WHERE person_id IS NOT NULL;
