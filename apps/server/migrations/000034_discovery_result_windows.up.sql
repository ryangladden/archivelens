-- Short-lived, user-owned Discovery candidate references. NOT a public search
-- route, a cached permission grant, or a saved search. No query text, snippets,
-- Person identifiers/names/aliases, page contents/links or provider credentials.
CREATE TABLE discovery_result_windows (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    query_fingerprint bytea NOT NULL CHECK (octet_length(query_fingerprint) = 32),
    cursor_nonce bytea NOT NULL CHECK (octet_length(cursor_nonce) = 32),
    score_version text NOT NULL CHECK (length(score_version) BETWEEN 1 AND 80),
    order_version text NOT NULL CHECK (length(order_version) BETWEEN 1 AND 80),
    profile_fingerprint bytea CHECK (profile_fingerprint IS NULL OR octet_length(profile_fingerprint) = 32),
    page_size smallint NOT NULL CHECK (page_size BETWEEN 1 AND 20),
    item_count smallint NOT NULL CHECK (item_count BETWEEN 0 AND 200),
    structured_status text NOT NULL CHECK (structured_status IN ('ok','partial','failed','not_requested')),
    semantic_status text NOT NULL CHECK (semantic_status IN ('ok','failed','not_requested')),
    candidate_limited boolean NOT NULL,
    semantic_approximate boolean NOT NULL,
    person_dependent boolean NOT NULL,
    taxonomy_dependent boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at AND expires_at <= created_at + interval '15 minutes'),
    CHECK ((semantic_status = 'ok') = (profile_fingerprint IS NOT NULL))
);
CREATE INDEX discovery_result_windows_owner_expiry_idx ON discovery_result_windows (user_id, expires_at, created_at, id);
CREATE INDEX discovery_result_windows_expiry_idx ON discovery_result_windows (expires_at);

-- Ordinals are consumed positions, not SQL offsets into an unbounded search.
-- References remain even if a document is deleted, so page readers can detect
-- the change without shifting ordinal positions. They expire with the window.
CREATE TABLE discovery_result_window_items (
    window_id uuid NOT NULL REFERENCES discovery_result_windows(id) ON DELETE CASCADE,
    ordinal smallint NOT NULL CHECK (ordinal BETWEEN 0 AND 199),
    document_id uuid NOT NULL,
    document_updated_at timestamptz NOT NULL,
    metadata_fingerprint bytea NOT NULL CHECK (octet_length(metadata_fingerprint) = 32),
    best_segment_id uuid,
    excerpt_status text NOT NULL CHECK (excerpt_status IN ('metadata_only','checked_classification','checked_ann','ann_excerpt_unavailable')),
    PRIMARY KEY (window_id, ordinal),
    UNIQUE (window_id, document_id),
    CHECK ((excerpt_status = 'metadata_only') = (best_segment_id IS NULL))
);

-- Only a digest of a random 256-bit browser ticket is stored. No token, query,
-- snippet, Person field, URL or raw embedding may enter this table.
CREATE TABLE discovery_result_window_cursors (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    window_id uuid NOT NULL REFERENCES discovery_result_windows(id) ON DELETE CASCADE,
    consumed smallint NOT NULL CHECK (consumed BETWEEN 0 AND 200),
    UNIQUE (window_id, consumed)
);
