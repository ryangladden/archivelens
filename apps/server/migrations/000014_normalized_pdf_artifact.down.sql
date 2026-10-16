DELETE FROM artifacts WHERE kind = 'normalized_pdf';
ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check
    CHECK (kind IN ('original', 'thumbnail', 'preview', 'transcription_source'));
