CREATE TABLE document_line_ocr_drafts (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    transcription_version_id uuid NOT NULL REFERENCES transcription_versions(id) ON DELETE CASCADE,
    page_number integer NOT NULL CHECK (page_number > 0),
    polygon jsonb NOT NULL,
    source_object_key text NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','running','ready','failed','applied')),
    text text,
    attempt_id uuid,
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 3),
    lease_expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX document_line_ocr_drafts_claim_idx
    ON document_line_ocr_drafts(state, lease_expires_at, created_at)
    WHERE state IN ('queued','running');
CREATE INDEX document_line_ocr_drafts_user_document_idx
    ON document_line_ocr_drafts(created_by, document_id, created_at DESC);
