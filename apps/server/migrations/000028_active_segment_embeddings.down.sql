DROP INDEX segment_embeddings_hnsw_1536_idx;
DROP INDEX segment_embeddings_hnsw_768_idx;

CREATE INDEX segment_embeddings_hnsw_768_idx
    ON segment_embeddings USING hnsw ((embedding::vector(768)) vector_cosine_ops)
    WITH (m = 16, ef_construction = 64)
    WHERE dimensions = 768;

CREATE INDEX segment_embeddings_hnsw_1536_idx
    ON segment_embeddings USING hnsw ((embedding::vector(1536)) vector_cosine_ops)
    WITH (m = 16, ef_construction = 64)
    WHERE dimensions = 1536;

ALTER TABLE segment_embeddings DROP COLUMN is_current;
