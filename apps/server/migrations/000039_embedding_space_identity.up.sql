BEGIN;

ALTER TABLE embedding_runs ADD COLUMN embedding_space_id text;
-- Preserve a deterministic identity for existing provider/model profiles. YAML-routed
-- deployments should replace this with their operator-managed space_id before re-embedding.
UPDATE embedding_runs
SET embedding_space_id='legacy-v1-' || substr(md5(provider_type || ':' || model),1,24);
ALTER TABLE embedding_runs ALTER COLUMN embedding_space_id SET NOT NULL;
ALTER TABLE embedding_runs ADD CONSTRAINT embedding_runs_space_id_check
    CHECK (embedding_space_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$');

COMMIT;
