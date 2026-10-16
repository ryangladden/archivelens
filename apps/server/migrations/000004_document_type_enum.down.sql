ALTER TABLE documents
    ALTER COLUMN document_type TYPE text
    USING document_type::text;

DROP TYPE document_type;

ALTER TABLE documents
    ADD CONSTRAINT documents_document_type_check
    CHECK (document_type IN ('letter', 'journal'));
