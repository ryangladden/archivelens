CREATE TABLE user_person_relationships (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    relationship text NOT NULL CHECK (length(relationship) BETWEEN 1 AND 64),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, person_id)
);

CREATE TABLE person_aliases (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    alias text NOT NULL CHECK (length(alias) BETWEEN 1 AND 200),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX person_aliases_user_person_name_idx ON person_aliases(user_id, person_id, lower(alias));
CREATE INDEX person_aliases_user_name_idx ON person_aliases(user_id, lower(alias));
