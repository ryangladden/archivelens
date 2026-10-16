ALTER TABLE documents
    DROP CONSTRAINT documents_document_type_check;

CREATE TYPE document_type AS ENUM ('letter', 'journal');

ALTER TABLE documents
    ALTER COLUMN document_type TYPE document_type
    USING document_type::document_type;
