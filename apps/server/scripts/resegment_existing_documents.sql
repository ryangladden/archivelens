BEGIN;

CREATE TEMP TABLE segmentation_backfill_jobs ON COMMIT DROP AS
WITH latest_normalizations AS (
    SELECT DISTINCT ON (document_id) id,document_id
    FROM normalization_versions
    WHERE status='succeeded'
    ORDER BY document_id,updated_at DESC,id DESC
), needs_segmentation AS (
    SELECT normalized.document_id
    FROM latest_normalizations normalized
    LEFT JOIN LATERAL (
        SELECT segmentation.configuration_version
        FROM segmentation_runs segmentation
        WHERE segmentation.document_id=normalized.document_id
          AND segmentation.normalization_version_id=normalized.id
          AND segmentation.status='succeeded'
        ORDER BY segmentation.updated_at DESC,segmentation.id DESC
        LIMIT 1
    ) latest ON true
    WHERE COALESCE(latest.configuration_version,'') <> 'whole-span-375-100-v2'
      AND NOT EXISTS (
          SELECT 1 FROM jobs active
          WHERE active.document_id=normalized.document_id AND active.job_type='segmentation'
            AND active.state IN ('queued','dispatching','accepted','running')
      )
)
SELECT gen_random_uuid() AS job_id,gen_random_uuid() AS attempt_id,document_id
FROM needs_segmentation;

UPDATE job_attempts attempt SET state='cancelled',completed_at=now()
FROM jobs active,segmentation_backfill_jobs pending
WHERE attempt.job_id=active.id AND active.document_id=pending.document_id
  AND active.job_type IN ('classification','embedding')
  AND active.state IN ('queued','dispatching','accepted','running')
  AND active.current_attempt_id=attempt.id;

UPDATE jobs active SET state='cancelled',updated_at=now()
FROM segmentation_backfill_jobs pending
WHERE active.document_id=pending.document_id
  AND active.job_type IN ('classification','embedding')
  AND active.state IN ('queued','dispatching','accepted','running');

UPDATE classification_runs run SET status='failed',updated_at=now()
FROM segmentation_backfill_jobs pending
WHERE run.document_id=pending.document_id AND run.status='processing';

UPDATE embedding_runs run SET status='failed',updated_at=now()
FROM segmentation_backfill_jobs pending
WHERE run.document_id=pending.document_id AND run.status='processing';

UPDATE segment_embeddings embedding SET is_current=false
FROM embedding_runs run,segmentation_backfill_jobs pending
WHERE run.id=embedding.embedding_run_id AND run.document_id=pending.document_id AND embedding.is_current;

UPDATE segmentation_runs run SET status='stale',updated_at=now()
FROM segmentation_backfill_jobs pending
WHERE run.document_id=pending.document_id AND run.status='processing';

INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id)
SELECT job_id,document_id,'segmentation','queued',NULL
FROM segmentation_backfill_jobs;

INSERT INTO job_attempts (id,job_id,attempt_number,state)
SELECT attempt_id,job_id,1,'queued'
FROM segmentation_backfill_jobs;

UPDATE jobs job SET current_attempt_id=pending.attempt_id
FROM segmentation_backfill_jobs pending
WHERE job.id=pending.job_id;

UPDATE documents document SET segmentation_processing_state='queued',
    classification_processing_state='not_started',embedding_processing_state='not_started',updated_at=now()
FROM segmentation_backfill_jobs pending
WHERE document.id=pending.document_id;

SELECT count(*) AS queued_resegmentation_jobs FROM segmentation_backfill_jobs;

COMMIT;
