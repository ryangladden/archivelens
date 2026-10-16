ALTER TABLE page_spans
    DROP CONSTRAINT page_spans_span_id_key;

DROP INDEX transcription_versions_job_id_idx;

DELETE FROM transcription_versions older
USING transcription_versions newer
WHERE older.job_id = newer.job_id
  AND (older.created_at, older.id) < (newer.created_at, newer.id);

ALTER TABLE transcription_versions
    DROP CONSTRAINT transcription_versions_attempt_id_key,
    ADD CONSTRAINT transcription_versions_job_id_key UNIQUE (job_id),
    DROP COLUMN expected_span_count,
    DROP COLUMN attempt_id;
