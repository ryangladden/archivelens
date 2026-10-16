CREATE TABLE transcription_versions (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    source_artifact_id uuid NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
    job_id uuid NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
    method text NOT NULL,
    provider_type text NOT NULL,
    model text NOT NULL,
    model_version text NOT NULL,
    configuration_version text NOT NULL,
    status text NOT NULL CHECK (status IN ('processing', 'succeeded', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX transcription_versions_document_id_idx
    ON transcription_versions(document_id, created_at DESC);

CREATE TABLE pages (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    page_number integer NOT NULL CHECK (page_number > 0),
    UNIQUE (document_id, page_number)
);

CREATE TABLE document_spans (
    id uuid PRIMARY KEY,
    transcription_version_id uuid NOT NULL REFERENCES transcription_versions(id) ON DELETE CASCADE,
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    span_type text NOT NULL CHECK (span_type IN ('visual_line', 'audio_section')),
    original_transcription text NOT NULL,
    content text NOT NULL,
    normalized_content text,
    confidence double precision,
    audio_start double precision,
    audio_end double precision,
    source_geometry jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (transcription_version_id, ordinal)
);

CREATE INDEX document_spans_version_ordinal_idx
    ON document_spans(transcription_version_id, ordinal);

CREATE TABLE page_spans (
    page_id uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    ordinal_on_page integer NOT NULL CHECK (ordinal_on_page >= 0),
    PRIMARY KEY (page_id, span_id)
);
