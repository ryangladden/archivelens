BEGIN;
-- A current classification cannot reconstruct the ORIGINAL checked rank.
-- Retire temporary classified windows rather than fingerprinting today's labels.
DELETE FROM discovery_result_windows WHERE id IN (
    SELECT window_id FROM discovery_result_window_items
    WHERE excerpt_status='checked_classification'
);
-- This optional column is schema groundwork. A classified reference without a
-- ranking witness MUST remain non-deliverable. The checked creation path must
-- capture original bounded evidence before writing this fingerprint; the
-- existing shape-only store cannot establish that proof.
ALTER TABLE discovery_result_window_items
    ADD COLUMN classified_rank_fingerprint bytea;
ALTER TABLE discovery_result_window_items
    ADD CONSTRAINT discovery_result_window_classified_rank_check CHECK (
        classified_rank_fingerprint IS NULL OR
        (excerpt_status='checked_classification' AND octet_length(classified_rank_fingerprint)=32)
    );
COMMIT;
