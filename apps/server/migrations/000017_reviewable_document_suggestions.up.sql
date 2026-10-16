ALTER TABLE span_normalizations
    ADD COLUMN reviewed_content text CHECK (reviewed_content IS NULL OR length(reviewed_content) > 0);

ALTER TABLE document_suggestions
    ADD COLUMN content_offset integer CHECK (content_offset IS NULL OR content_offset >= 0),
    ADD COLUMN content_length integer CHECK (content_length IS NULL OR content_length >= 0),
    ADD CONSTRAINT document_suggestions_content_range_pair_check
        CHECK ((content_offset IS NULL) = (content_length IS NULL));

-- Backfill only ranges that can be anchored without guessing. Repeated or
-- normalized-away source text remains NULL and is not reviewable until rerun.
WITH candidate_ranges AS (
    SELECT suggestion.id,
        normalized.normalized_content,
        strpos(normalized.normalized_content, suggestion.original_text) AS first_position,
        CASE
            WHEN substring(normalized.normalized_content FROM suggestion.source_offset + 1 FOR suggestion.source_length) = suggestion.original_text
                THEN suggestion.source_offset
            ELSE NULL
        END AS source_aligned_offset
    FROM document_suggestions suggestion
    JOIN span_normalizations normalized
        ON normalized.normalization_version_id = suggestion.normalization_version_id
        AND normalized.span_id = suggestion.span_id
)
UPDATE document_suggestions suggestion
SET content_offset = COALESCE(candidate.source_aligned_offset, candidate.first_position - 1),
    content_length = char_length(suggestion.original_text)
FROM candidate_ranges candidate
WHERE candidate.id = suggestion.id
    AND (candidate.source_aligned_offset IS NOT NULL OR (
        candidate.first_position > 0
        AND strpos(substring(candidate.normalized_content FROM candidate.first_position + 1), suggestion.original_text) = 0
    ));

CREATE TABLE document_span_modifications (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    normalization_version_id uuid NOT NULL REFERENCES normalization_versions(id) ON DELETE CASCADE,
    span_id uuid NOT NULL REFERENCES document_spans(id) ON DELETE CASCADE,
    source_suggestion_id uuid REFERENCES document_suggestions(id) ON DELETE SET NULL,
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    action text NOT NULL CHECK (action IN ('accepted_suggestion', 'custom_replacement')),
    content_offset integer NOT NULL CHECK (content_offset >= 0),
    content_length integer NOT NULL CHECK (content_length >= 0),
    original_content text NOT NULL,
    replacement_content text NOT NULL CHECK (length(replacement_content) > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX document_span_modifications_document_idx
    ON document_span_modifications(document_id, created_at);
CREATE INDEX document_span_modifications_span_idx
    ON document_span_modifications(normalization_version_id, span_id, created_at);

ALTER TABLE segmentation_runs DROP CONSTRAINT segmentation_runs_status_check;
ALTER TABLE segmentation_runs ADD CONSTRAINT segmentation_runs_status_check
    CHECK (status IN ('processing', 'succeeded', 'failed', 'stale'));
