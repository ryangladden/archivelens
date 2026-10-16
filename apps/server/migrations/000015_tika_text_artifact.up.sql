ALTER TABLE artifacts DROP CONSTRAINT artifacts_kind_check;
ALTER TABLE artifacts ADD CONSTRAINT artifacts_kind_check
    CHECK (kind IN ('original', 'normalized_pdf', 'thumbnail', 'preview', 'transcription_source', 'extracted_text'));

ALTER TABLE document_spans DROP CONSTRAINT document_spans_span_type_check;
ALTER TABLE document_spans ADD CONSTRAINT document_spans_span_type_check
    CHECK (span_type IN ('visual_line', 'text_block', 'audio_section'));
