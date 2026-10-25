ALTER TABLE embedding_runs
    ADD COLUMN metric text NOT NULL DEFAULT 'cosine'
        CHECK (metric IN ('cosine'));
