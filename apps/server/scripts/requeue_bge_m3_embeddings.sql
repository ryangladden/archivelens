BEGIN;

CREATE TEMP TABLE bge_m3_embedding_backfill_jobs ON COMMIT DROP AS
WITH latest_normalizations AS (
    SELECT DISTINCT ON (document_id) id,document_id
    FROM normalization_versions
    WHERE status='succeeded'
    ORDER BY document_id,updated_at DESC,id DESC
), latest_segmentations AS (
    SELECT DISTINCT ON (segmentation.document_id) segmentation.id,segmentation.document_id
    FROM segmentation_runs segmentation
    JOIN latest_normalizations normalized
      ON normalized.document_id=segmentation.document_id
     AND normalized.id=segmentation.normalization_version_id
    WHERE segmentation.status='succeeded'
      AND segmentation.expected_segment_count > 0
    ORDER BY segmentation.document_id,segmentation.updated_at DESC,segmentation.id DESC
)
SELECT gen_random_uuid() AS job_id,latest.document_id
FROM latest_segmentations latest
WHERE NOT EXISTS (
    SELECT 1 FROM jobs active
    WHERE active.document_id=latest.document_id AND active.job_type='embedding'
      AND active.state IN ('queued','dispatching','accepted','running')
)
AND NOT EXISTS (
    SELECT 1 FROM embedding_runs existing
    WHERE existing.segmentation_run_id=latest.id AND existing.status='succeeded'
      AND existing.provider_type='ollama' AND existing.model='bge-m3'
      AND existing.dimensions=1024
);

INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id)
SELECT job_id,document_id,'embedding','queued',NULL
FROM bge_m3_embedding_backfill_jobs;

INSERT INTO job_attempts (id,job_id,attempt_number,state)
SELECT gen_random_uuid(),job_id,1,'queued'
FROM bge_m3_embedding_backfill_jobs;

UPDATE jobs job SET current_attempt_id=attempt.id
FROM job_attempts attempt,bge_m3_embedding_backfill_jobs pending
WHERE job.id=pending.job_id AND attempt.job_id=job.id AND attempt.attempt_number=1;

UPDATE documents document SET embedding_processing_state='queued',updated_at=now()
FROM bge_m3_embedding_backfill_jobs pending
WHERE document.id=pending.document_id;

SELECT count(*) AS queued_bge_m3_embedding_jobs FROM bge_m3_embedding_backfill_jobs;

COMMIT;
