BEGIN;
-- Optional 15-minute owner-scoped taxonomy-only continuation evidence.
-- Payload is AES-256-GCM nonce || encrypted canonical public labels/tiers || tag.
-- Old/generic windows remain NULL and MUST NOT be used for taxonomy cursor pages.
ALTER TABLE discovery_result_windows
    ADD COLUMN taxonomy_mapping_format text,
    ADD COLUMN taxonomy_mapping_sealed bytea;
ALTER TABLE discovery_result_windows
    ADD CONSTRAINT discovery_result_window_taxonomy_mapping_check CHECK (
        (taxonomy_mapping_format IS NULL AND taxonomy_mapping_sealed IS NULL) OR
        (taxonomy_mapping_format IS NOT NULL
         AND taxonomy_mapping_format = 'aes256gcm-v1'
         AND taxonomy_mapping_sealed IS NOT NULL
         AND octet_length(taxonomy_mapping_sealed) BETWEEN 29 AND 4124
         AND taxonomy_dependent AND NOT person_dependent
         AND structured_status = 'ok' AND semantic_status = 'not_requested'
         AND NOT candidate_limited AND NOT semantic_approximate)
    );
COMMIT;
