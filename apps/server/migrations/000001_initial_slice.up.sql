CREATE TABLE users (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    first_name text NOT NULL,
    last_name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX users_email_normalized_idx ON users (lower(email));

CREATE TABLE auth_methods (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    method text NOT NULL CHECK (method IN ('password', 'passkey', 'oidc')),
    password_hash bytea,
    provider text,
    provider_subject text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, method, provider, provider_subject)
);

CREATE UNIQUE INDEX auth_methods_one_password_idx
    ON auth_methods(user_id) WHERE method = 'password';

CREATE UNIQUE INDEX auth_methods_provider_identity_idx
    ON auth_methods(provider, provider_subject)
    WHERE method = 'oidc';

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_user_id_idx ON sessions(user_id);
CREATE INDEX sessions_expires_at_idx ON sessions(expires_at);

CREATE TABLE documents (
    id uuid PRIMARY KEY,
    title text NOT NULL,
    document_type text NOT NULL,
    medium text NOT NULL CHECK (medium IN ('visual', 'audio')),
    document_date date,
    location text,
    original_filename text NOT NULL,
    declared_mime_type text NOT NULL,
    upload_state text NOT NULL DEFAULT 'created'
        CHECK (upload_state IN ('created', 'pending', 'uploaded', 'rejected')),
    artifact_processing_state text NOT NULL DEFAULT 'not_started'
        CHECK (artifact_processing_state IN ('not_started', 'queued', 'processing', 'succeeded', 'failed')),
    transcription_processing_state text NOT NULL DEFAULT 'not_started',
    embedding_processing_state text NOT NULL DEFAULT 'not_started',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE document_permissions (
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    permission text NOT NULL CHECK (permission IN ('read', 'edit', 'share', 'own')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, user_id)
);

CREATE INDEX document_permissions_user_id_idx ON document_permissions(user_id);

CREATE TABLE artifacts (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('original', 'thumbnail', 'preview', 'transcription_source')),
    object_key text NOT NULL UNIQUE,
    mime_type text,
    byte_size bigint,
    etag text,
    state text NOT NULL CHECK (state IN ('pending', 'available', 'rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (document_id, kind)
);

CREATE TABLE jobs (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    job_type text NOT NULL,
    state text NOT NULL CHECK (state IN (
        'queued', 'dispatching', 'accepted', 'running', 'succeeded',
        'failed', 'cancelled', 'timed_out'
    )),
    current_attempt_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX jobs_document_id_idx ON jobs(document_id);

CREATE TABLE job_attempts (
    id uuid PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_number integer NOT NULL,
    worker_id text,
    state text NOT NULL,
    dispatched_at timestamptz,
    accepted_at timestamptz,
    started_at timestamptz,
    last_heartbeat_at timestamptz,
    heartbeat_expires_at timestamptz,
    completed_at timestamptz,
    retryable boolean,
    error_code text,
    error_message text,
    provider_type text,
    model text,
    model_version text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (job_id, attempt_number)
);

ALTER TABLE jobs
    ADD CONSTRAINT jobs_current_attempt_fk
    FOREIGN KEY (current_attempt_id) REFERENCES job_attempts(id);

CREATE UNIQUE INDEX jobs_one_active_artifact_job_idx
    ON jobs(document_id, job_type)
    WHERE state IN ('queued', 'dispatching', 'accepted', 'running');
