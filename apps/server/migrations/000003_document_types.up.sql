ALTER TABLE documents
    ADD CONSTRAINT documents_document_type_check
    CHECK (document_type IN ('letter', 'journal'));
