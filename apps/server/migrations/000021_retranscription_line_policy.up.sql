-- Each transcription job decides whether confirmed user-owned lines are materialized
-- into its new version. Old versions and recovered-line records remain intact.
ALTER TABLE jobs ADD COLUMN keep_recovered_lines boolean NOT NULL DEFAULT true;
