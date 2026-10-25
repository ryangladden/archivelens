CREATE INDEX segment_embeddings_hnsw_1024_idx
    ON segment_embeddings USING hnsw ((embedding::vector(1024)) vector_cosine_ops)
    WITH (m = 16, ef_construction = 64)
    WHERE dimensions = 1024 AND is_current;
