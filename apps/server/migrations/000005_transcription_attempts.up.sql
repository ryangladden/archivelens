ALTER TABLE transcription_versions
    ADD COLUMN attempt_id uuid REFERENCES job_attempts(id),
    ADD COLUMN expected_span_count integer CHECK (expected_span_count > 0);

UPDATE transcription_versions v
SET attempt_id = j.current_attempt_id
FROM jobs j
WHERE j.id = v.job_id;

ALTER TABLE transcription_versions
    ALTER COLUMN attempt_id SET NOT NULL,
    DROP CONSTRAINT transcription_versions_job_id_key,
    ADD CONSTRAINT transcription_versions_attempt_id_key UNIQUE (attempt_id);

CREATE INDEX transcription_versions_job_id_idx
    ON transcription_versions(job_id);

DELETE FROM page_spans
WHERE ctid IN (
    SELECT ctid
    FROM (
        SELECT ctid, row_number() OVER (PARTITION BY span_id ORDER BY page_id) AS row_number
        FROM page_spans
    ) duplicates
    WHERE row_number > 1
);

ALTER TABLE page_spans
    ADD CONSTRAINT page_spans_span_id_key UNIQUE (span_id);
