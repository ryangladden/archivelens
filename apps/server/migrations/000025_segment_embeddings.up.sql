CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE embedding_runs (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    segmentation_run_id uuid NOT NULL REFERENCES segmentation_runs(id) ON DELETE CASCADE,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL UNIQUE REFERENCES job_attempts(id),
    provider_type text NOT NULL CHECK (provider_type IN ('ollama','openai')),
    model text NOT NULL,
    model_version text NOT NULL,
    configuration_version text NOT NULL,
    dimensions integer NOT NULL CHECK (dimensions BETWEEN 1 AND 8192),
    expected_segment_count integer NOT NULL CHECK (expected_segment_count > 0),
    status text NOT NULL CHECK (status IN ('processing','succeeded','failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX embedding_runs_document_idx ON embedding_runs(document_id, created_at DESC);

CREATE TABLE segment_embeddings (
    id uuid PRIMARY KEY,
    embedding_run_id uuid NOT NULL REFERENCES embedding_runs(id) ON DELETE CASCADE,
    segment_id uuid NOT NULL REFERENCES document_segments(id) ON DELETE CASCADE,
    content_sha256 text NOT NULL CHECK (content_sha256 ~ '^[a-f0-9]{64}$'),
    dimensions integer NOT NULL CHECK (dimensions BETWEEN 1 AND 8192),
    embedding vector NOT NULL CHECK (vector_dims(embedding) = dimensions),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (embedding_run_id, segment_id)
);
CREATE INDEX segment_embeddings_segment_idx ON segment_embeddings(segment_id);
