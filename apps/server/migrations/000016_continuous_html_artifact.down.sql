DELETE FROM artifacts WHERE kind = 'continuous_html';
ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check
    CHECK (kind IN ('original', 'normalized_pdf', 'thumbnail', 'preview', 'transcription_source', 'extracted_text'));
