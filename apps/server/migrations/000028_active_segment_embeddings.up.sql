ALTER TABLE segment_embeddings
    ADD COLUMN is_current boolean NOT NULL DEFAULT false;

WITH latest_runs AS (
    SELECT DISTINCT ON (run.document_id) run.id
    FROM embedding_runs run
    JOIN segmentation_runs segmentation ON segmentation.id=run.segmentation_run_id AND segmentation.status='succeeded'
    WHERE run.status='succeeded'
      AND segmentation.id=(
          SELECT latest.id FROM segmentation_runs latest
          WHERE latest.document_id=run.document_id AND latest.status='succeeded'
          ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1
      )
      AND segmentation.normalization_version_id=(
          SELECT normalized.id FROM normalization_versions normalized
          WHERE normalized.document_id=run.document_id AND normalized.status='succeeded'
          ORDER BY normalized.updated_at DESC,normalized.id DESC LIMIT 1
      )
    ORDER BY run.document_id,run.created_at DESC,run.id DESC
)
UPDATE segment_embeddings e SET is_current=true
FROM latest_runs WHERE latest_runs.id=e.embedding_run_id;

DROP INDEX segment_embeddings_hnsw_768_idx;
DROP INDEX segment_embeddings_hnsw_1536_idx;

CREATE INDEX segment_embeddings_hnsw_768_idx
    ON segment_embeddings USING hnsw ((embedding::vector(768)) vector_cosine_ops)
    WITH (m = 16, ef_construction = 64)
    WHERE dimensions = 768 AND is_current;

CREATE INDEX segment_embeddings_hnsw_1536_idx
    ON segment_embeddings USING hnsw ((embedding::vector(1536)) vector_cosine_ops)
    WITH (m = 16, ef_construction = 64)
    WHERE dimensions = 1536 AND is_current;
