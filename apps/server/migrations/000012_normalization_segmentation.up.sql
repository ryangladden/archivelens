ALTER TABLE documents
    ADD COLUMN normalization_processing_state text NOT NULL DEFAULT 'not_started'
        CHECK (normalization_processing_state IN ('not_started', 'queued', 'processing', 'succeeded', 'failed')),
    ADD COLUMN segmentation_processing_state text NOT NULL DEFAULT 'not_started'
        CHECK (segmentation_processing_state IN ('not_started', 'queued', 'processing', 'succeeded', 'failed'));

CREATE TABLE normalization_versions (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    transcription_version_id uuid NOT NULL REFERENCES transcription_versions(id) ON DELETE CASCADE,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL UNIQUE REFERENCES job_attempts(id),
    provider_type text NOT NULL,
    model text NOT NULL,
    model_version text NOT NULL,
    configuration_version text NOT NULL,
    prompt_version text NOT NULL,
    expected_span_count integer NOT NULL CHECK (expected_span_count > 0),
    status text NOT NULL CHECK (status IN ('processing', 'succeeded', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX normalization_versions_document_id_idx
    ON normalization_versions(document_id, created_at DESC);
CREATE INDEX normalization_versions_job_id_idx ON normalization_versions(job_id);

CREATE TABLE span_normalizations (
    normalization_version_id uuid NOT NULL REFERENCES normalization_versions(id) ON DELETE CASCADE,
    span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    normalized_content text NOT NULL CHECK (length(normalized_content) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (normalization_version_id, span_id)
);

CREATE TYPE document_suggestion_type AS ENUM (
    'transcription_correction', 'person', 'relationship', 'location'
);
CREATE TYPE document_suggestion_state AS ENUM ('proposed', 'accepted', 'rejected');

CREATE TABLE document_suggestions (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    normalization_version_id uuid NOT NULL REFERENCES normalization_versions(id) ON DELETE CASCADE,
    span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    suggestion_type document_suggestion_type NOT NULL,
    source_offset integer NOT NULL CHECK (source_offset >= 0),
    source_length integer NOT NULL CHECK (source_length > 0),
    original_text text NOT NULL CHECK (length(original_text) > 0),
    suggested_text text NOT NULL CHECK (length(suggested_text) > 0),
    confidence double precision NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    state document_suggestion_state NOT NULL DEFAULT 'proposed',
    created_at timestamptz NOT NULL DEFAULT now(),
    reviewed_at timestamptz,
    reviewed_by uuid REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX document_suggestions_document_idx
    ON document_suggestions(document_id, state, created_at);
CREATE UNIQUE INDEX document_suggestions_machine_identity_idx
    ON document_suggestions(normalization_version_id, span_id, suggestion_type,
        source_offset, source_length, suggested_text);

CREATE TABLE segmentation_runs (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    normalization_version_id uuid NOT NULL REFERENCES normalization_versions(id) ON DELETE CASCADE,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL UNIQUE REFERENCES job_attempts(id),
    configuration_version text NOT NULL,
    target_token_count integer NOT NULL CHECK (target_token_count > 0),
    overlap_token_count integer NOT NULL CHECK (overlap_token_count >= 0 AND overlap_token_count < target_token_count),
    expected_segment_count integer NOT NULL CHECK (expected_segment_count > 0),
    status text NOT NULL CHECK (status IN ('processing', 'succeeded', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX segmentation_runs_document_id_idx
    ON segmentation_runs(document_id, created_at DESC);
CREATE INDEX segmentation_runs_job_id_idx ON segmentation_runs(job_id);

CREATE TABLE document_segments (
    id uuid PRIMARY KEY,
    segmentation_run_id uuid NOT NULL REFERENCES segmentation_runs(id) ON DELETE CASCADE,
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    first_span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    last_span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    content text NOT NULL CHECK (length(content) > 0),
    estimated_token_count integer NOT NULL CHECK (estimated_token_count > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (segmentation_run_id, ordinal)
);

CREATE INDEX document_segments_run_ordinal_idx
    ON document_segments(segmentation_run_id, ordinal);
