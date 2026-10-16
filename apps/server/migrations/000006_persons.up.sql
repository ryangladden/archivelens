CREATE TYPE person_document_role AS ENUM ('author', 'mention');

CREATE TABLE persons (
    id uuid PRIMARY KEY,
    first_name text NOT NULL CHECK (btrim(first_name) <> ''),
    last_name text NOT NULL DEFAULT '',
    date_of_birth date,
    date_of_death date,
    portrait_filename text NOT NULL,
    portrait_mime_type text NOT NULL CHECK (portrait_mime_type IN ('image/jpeg', 'image/png')),
    portrait_object_key text UNIQUE,
    portrait_state text NOT NULL DEFAULT 'created'
        CHECK (portrait_state IN ('created', 'pending', 'available', 'rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (date_of_birth IS NULL OR date_of_death IS NULL OR date_of_death >= date_of_birth)
);

CREATE TABLE person_permissions (
    person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    permission text NOT NULL CHECK (permission IN ('read', 'edit', 'share', 'own')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, user_id)
);

CREATE INDEX person_permissions_user_id_idx ON person_permissions(user_id);

CREATE TABLE persons_documents (
    person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    role person_document_role NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, document_id)
);

CREATE INDEX persons_documents_document_id_idx ON persons_documents(document_id);
