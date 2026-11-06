-- A user's explicit, private identification of one accessible Person as themselves.
-- Current Person permissions are checked on every use, not granted by this row.
CREATE TABLE user_self_persons (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_self_persons_person_idx ON user_self_persons(person_id);
