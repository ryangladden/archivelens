BEGIN;
ALTER TABLE embedding_runs DROP CONSTRAINT embedding_runs_space_id_check;
ALTER TABLE embedding_runs DROP COLUMN embedding_space_id;
COMMIT;
