-- Alternatives are stored with their suggestion so offsets, review state and
-- replacement choices are updated atomically. Existing single-choice rows stay valid.
ALTER TABLE document_suggestions ADD COLUMN options jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(options) = 'array' AND jsonb_array_length(options) <= 8);
