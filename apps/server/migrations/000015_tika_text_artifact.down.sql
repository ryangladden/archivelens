DELETE FROM artifacts WHERE kind = 'extracted_text';
UPDATE document_spans SET span_type = 'visual_line' WHERE span_type = 'text_block';
ALTER TABLE document_spans DROP CONSTRAINT document_spans_span_type_check;
ALTER TABLE document_spans ADD CONSTRAINT document_spans_span_type_check
    CHECK (span_type IN ('visual_line', 'audio_section'));

ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check
    CHECK (kind IN ('original', 'normalized_pdf', 'thumbnail', 'preview', 'transcription_source'));
