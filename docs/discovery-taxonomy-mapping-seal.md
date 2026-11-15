# Private taxonomy-only ranked cursor evidence

Scope: the in-memory `taxonomyMappingSealContext` and `sealTaxonomyCursorMapping` / `openTaxonomyCursorMapping` codec, optional storage in the existing short-lived window, and the default-off-in-code, development-enabled limited taxonomy-search product path. This is not full Discovery search or a saved query. See [the classified-window witness proposal](discovery-classified-window-witness-proposal.md) for the ticket-only gap and the owner's narrowed scope.

- The plaintext is a canonical, bounded list of only `Kind` (`emotion`/`theme`), a deployed label, and `Match` (`exact`/`adjacent`). Duplicate/unsorted/unknown entries and unsupported vocabularies fail. Neither original query nor `RequestedTerm`, Person data, provider output, text, snippets or citations is encoded.
- AES-256-GCM uses a random nonce and a **separate, injected** 32-byte key. Its authenticated tag is the keyed commitment; associated data binds the owner UUID, window UUID, score/order versions, the existing keyed query fingerprint and the database-returned expiry (microsecond precision). Wrong or missing key, changed context, tampering and expiry yield only an invalid-window outcome. The stored form is `nonce || ciphertext || tag`, bounded at 4,124 bytes.
- Migration `000038_discovery_taxonomy_mapping_seal.up.sql` adds optional `taxonomy_mapping_format` (`aes256gcm-v1`) and `taxonomy_mapping_sealed` (29–4,124 bytes) to the existing 15-minute window; NULL/NULL remains valid for older and generic windows. The check also requires a taxonomy-only, uncapped, successful structured window with no Person/semantic dependency. Its down migration deletes sealed windows before dropping the two fields. 000038 was applied to development and its columns/constraint were verified; other existing databases must check their own migration state.
- Only `createOriginalTaxonomyWindow` writes the sealed mapping, using the database-returned expiry after the window insert, in the same repeatable-read transaction as the original rank and excerpt witnesses. A separate `MappingKey` must be injected as exactly 32 bytes and must differ from `FingerprintKey`; the local API's default-off configuration now accepts distinct base64-encoded deployment keys, with no fallback. Distinct keys were provisioned only in ignored development configuration for the pilot; values must never be committed or logged. Missing, wrong-length, reused or unavailable keys refuse checked taxonomy creation. No key is logged or committed. Generic shape-only creation writes neither the seal nor rank witnesses. Failed sealing, SQL insertion or any later ordinal rolls back the whole window and ticket. Old and generic windows without both the seal and every original rank witness remain ineligible for taxonomy continuation.
- `rankTaxonomyMappingTx` does not synthesize a plan or recalculate the query fingerprint: it uses the fingerprint from the owner-scoped, authenticated window only as the original keyed rank binding. It derives the full bounded authorized candidate set and exact/adjacent category winner order from the decrypted, approved mapping. The original creation path still validates the full plan and requested-term identities. Isolated PostgreSQL tests compare complete full-plan and mapping-only ranks for exact, adjacent, duplicate distinct requested terms mapping to one label, overlapping tiers, themes and mixed emotion/theme; unsupported duplicate original identities fail closed.
- Private `readCurrentTaxonomyPage` looks up the owner-bound ticket and seal in one repeatable-read transaction, rejects missing/corrupt/key-rotated mappings or rank witnesses, reranks every bounded authorized candidate, checks every saved ordinal's original rank, source, metadata, full content and actual linked citation pages, then returns **only the selected currently checked in-memory page** and a precommitted next ticket. A verified change deletes the entire window and cursor hashes before returning restart; deletion/commit failure returns an infrastructure error and no page. Tests cover new eligible candidates, competitor/selected labels, content, citations, earlier/later revocation, wrong owner/ticket, expiry, rotation, synthetic shape-only seals and failed deletion. The default-off-in-code exact-label API and minimal source-link UI project this checked evidence only after transaction commit. The limited development pilot is enabled and the owner reports opening a cited source in a real browser; no general `/api/v1/discovery/search` route or release in another environment follows.

## Retention and development-pilot gate

A ticket is **logically invalid after 15 minutes** even if its row remains. That is
not physical deletion: the encrypted mapping, references and cursor hashes can
remain until `DISCOVERY_WINDOW_CLEANUP_ENABLED=true` runs the existing bounded
purge. The default-off taxonomy route now **requires** cleanup to be explicitly
enabled in configuration; startup fails safely otherwise. With cleanup enabled,
the API checks all three cleanup tables before registering the route and also
checks the 000038 seal columns and 000037 rank column. The background loop
starts with an immediate pass, then runs on the configured 1–60-minute interval,
with at most ten batches
of 100 expired windows (1,000 windows total) per cycle and a 10-second timeout
per batch. Deletion cascades items and ticket hashes. There is **no exact
15-minute physical deletion guarantee**: errors are logged with safe diagnostics
and retried on the next cycle; a failure, stopped API or backlog beyond the
batch budget leaves expired rows until a later successful purge. Monitor safe
cleanup failures and `SELECT count(*) FROM discovery_result_windows WHERE expires_at<=now()`
without logging seal bytes or document data.

**Development pilot record:** After a job/window/schema preflight, only 000038
was applied to development. Distinct HMAC and AES-256-GCM keys were placed in
ignored development configuration; cleanup and limited taxonomy search were
explicitly enabled. The latest reported API-only rebuild included `eaab0dd`;
readiness, signed-in `joy` search and existing exact search returned 200, while
general Discovery search remained absent. The owner reports a real-browser lead
and cited-source walkthrough. This does not verify other labels, document-only
fallback, another environment, or cleanup latency during an outage; the earlier
isolated retention test proves cascade behavior, not a live physical-deletion
SLA. A development pilot is not a production release. Further deployments,
migrations, keys/flags or pushes require separate owner approval.

## Recovered-line reading-order boundary (development API retested)

A permission-scoped, repeatable-read **READ ONLY** development check found one
selected `joy` candidate among 12 whose first span is a recovered line: its
`(reading_order, ordinal)` bounds are forward, but its machine ordinals are
reversed. The transcription, normalization and segmentation chain is current.
This is consistent with `RecordSegmentation` in `apps/server/internal/jobs/postgres.go`,
which accepts and assembles segment content in `(reading_order, ordinal)` order;
`ordinal` alone is not passage order after recovered lines. No development data
was changed by the diagnosis.

The taxonomy route's `loadStructuredPassageTexts` (used for initial checked
creation, current all-ordinal continuation and keyed excerpt/citation witnesses)
now checks the **same tuple order** and derives linked pages only from that
inclusive tuple range. It still refuses genuinely reversed tuple bounds and
retains current permission/version, complete-run and 500-page witness limits.
An isolated full-schema authenticated HTTP fixture with a confirmed recovered
line shows the old ordinal-only reader refused a valid segment; the corrected
reader cites only its two linked inside pages, not the linked outside page.
This committed correction was included in the development API-only rebuild;
the live `joy` response and owner browser source check are development-only
observations, not proof of every passage or another environment.

**Deferred, blocked for recovered-line cases (not silently treated as fixed):**
`automatic_window_classified_create.go` still uses ordinal-only citation bounds
for the older private classified window creation path; its metadata/classified
cursor result is not authorized by the taxonomy route. `verified_span_ranges.go`
still requires ascending machine ordinals for fused span-range verification;
`ann_passage_text.go` still checks ordinal-only ANN excerpt bounds and page
coverage. Those readers are internal and must not be used as evidence of a
correct recovered-line passage or publicly delivered result until each path is
separately corrected and tested. No ANN/Person-dependent taxonomy cursor or
broader Discovery release is authorized here.
