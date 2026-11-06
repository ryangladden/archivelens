-- User-owned, untrusted Phase 1 review drafts; never a search grant.
-- Reopening must revalidate payload and current Person permissions before
-- returning private names/IDs. No document evidence is cached here.
CREATE TABLE discovery_review_drafts (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assembly_version text NOT NULL CHECK (length(assembly_version) BETWEEN 1 AND 80),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object' AND octet_length(payload::text) <= 32768),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX discovery_review_drafts_user_created_idx ON discovery_review_drafts (user_id, created_at DESC);
