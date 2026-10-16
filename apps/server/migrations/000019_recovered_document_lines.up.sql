-- Keep a user's recovered text independent of machine transcription attempts.
CREATE TABLE document_recovered_lines (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    page_number integer NOT NULL CHECK (page_number > 0),
    polygon jsonb NOT NULL,
    content text NOT NULL CHECK (length(btrim(content)) > 0 AND char_length(content) <= 2000),
    reading_order numeric NOT NULL,
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX document_recovered_lines_document_idx
    ON document_recovered_lines(document_id, page_number, reading_order);

ALTER TABLE document_spans
    ADD COLUMN recovered_line_id uuid REFERENCES document_recovered_lines(id) ON DELETE CASCADE,
    ADD COLUMN reading_order numeric;

UPDATE document_spans SET reading_order = ordinal;
ALTER TABLE document_spans ALTER COLUMN reading_order SET NOT NULL;
CREATE UNIQUE INDEX document_spans_recovered_line_version_idx
    ON document_spans(transcription_version_id, recovered_line_id)
    WHERE recovered_line_id IS NOT NULL;
CREATE INDEX document_spans_version_reading_order_idx
    ON document_spans(transcription_version_id, reading_order, ordinal);
