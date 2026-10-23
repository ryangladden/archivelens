ALTER TABLE documents ADD COLUMN classification_processing_state text NOT NULL DEFAULT 'not_started'
    CHECK (classification_processing_state IN ('not_started','queued','processing','succeeded','failed'));

CREATE TABLE classification_runs (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    segmentation_run_id uuid NOT NULL REFERENCES segmentation_runs(id) ON DELETE CASCADE,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL UNIQUE REFERENCES job_attempts(id),
    provider_type text NOT NULL,
    model text NOT NULL,
    model_version text NOT NULL,
    emotion_taxonomy_version text NOT NULL,
    theme_taxonomy_version text NOT NULL,
    configuration_version text NOT NULL,
    base_threshold double precision NOT NULL CHECK (base_threshold BETWEEN 0 AND 1),
    theme_threshold double precision NOT NULL CHECK (theme_threshold BETWEEN 0 AND 1),
    expected_segment_count integer NOT NULL CHECK (expected_segment_count > 0),
    status text NOT NULL CHECK (status IN ('processing','succeeded','failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX classification_runs_document_idx ON classification_runs(document_id, created_at DESC);

CREATE TABLE segment_classifications (
    id uuid PRIMARY KEY,
    classification_run_id uuid NOT NULL REFERENCES classification_runs(id) ON DELETE CASCADE,
    segment_id uuid NOT NULL REFERENCES document_segments(id) ON DELETE CASCADE,
    content_sha256 text NOT NULL CHECK (content_sha256 ~ '^[a-f0-9]{64}$'),
    base_emotions jsonb NOT NULL CHECK (jsonb_typeof(base_emotions) = 'array'),
    base_scores jsonb NOT NULL CHECK (jsonb_typeof(base_scores) = 'object'),
    secondary_emotion text NOT NULL,
    secondary_bases jsonb NOT NULL CHECK (jsonb_typeof(secondary_bases) = 'array'),
    themes jsonb NOT NULL CHECK (jsonb_typeof(themes) = 'array'),
    theme_scores jsonb NOT NULL CHECK (jsonb_typeof(theme_scores) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (classification_run_id, segment_id)
);
CREATE INDEX segment_classifications_segment_idx ON segment_classifications(segment_id);
