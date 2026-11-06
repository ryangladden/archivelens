# Discovery search: planned contract and implementation checklist

**Status: Phase 0 design reviewed; Phase 1 interpreter gated; Discovery is not usable yet.**
The authenticated worker endpoint `POST /v1/discovery/interpret` has a preliminary
schema-constrained Ollama interpretation. The Go API has an authorization-scoped validation/Person-resolution service
and worker client. An **interpretation-only** `POST /api/v1/discovery/interpret`
preview is wired behind `DISCOVERY_INTERPRET_PREVIEW=false` by default; it is
not a search endpoint and does not retrieve evidence. The development deployment
has not enabled it. Go recognizes exact supported
relationship terms with explicit direction and expands `relative`, `relatives`,
`family`, and `family member(s)` into **one identical**, versioned family class.
This interpretation alone never confirms a Person or a relationship. The
[Phase 0 search-result contract](discovery-result-contract.md) now proposes a
response/evidence shape, partial-failure semantics, draft request/cursor
lifecycle, and snapshot retention/expiry policy. An unused pure-Go
`discovery-score-v1` implementation now fixes initial numeric weights, topical
floor, bounded and author/general-quota candidate selection, date-interval
and relative-calendar rules, page-range and result-card shape helpers, and a
strict future search-request parser with synthetic invariants. Unused Go
helpers also shape already-authorized preferred/general candidate pools and
reject cosine scoring without an exact, approved embedding-profile calibration.
**No real profile policy is configured or calibrated.** The reviewed Phase 0
contract includes initial weights, TTLs, quotas, response shape, and a
storage/privacy design. Empirical permission-filtered ANN/author-quota
verification, window/snapshot migrations, and revocation tests belong to later
gates. The [Phase 0 examples](discovery-phase0-examples.md) reconcile the historical
query prompt with deployed labels and safe role/date semantics. No Discovery
tab, structured retrieval, result fusion, or saved searches are implemented.
The existing exact, optional fuzzy, and semantic modes at `POST /api/v1/search`
remain independent and unchanged. This document is the canonical product and delivery plan for Discovery;
[search design](search-design.md) documents existing retrieval. The example prompt
in [query-prompt.md](query-prompt.md) is an outdated draft, **not** an executable
schema: it contains unsupported document types and obsolete taxonomy labels.

## Phase 1 interpretation-only preview contract

When explicitly enabled by an operator, `POST /api/v1/discovery/interpret` requires
a valid session and completed password reset. It accepts only
`{"query":"..."}` (1–200 Unicode code points after trimming; request body at
most 1024 bytes). It is **not** a search: no document, segment, relationship
edge, or permission-filtered retrieval result is returned. The response contains
`interpretation_version`, deployed emotion/theme taxonomy versions, provider
model and digest, and the bounded `interpretation` (`author`, `mentioned`,
`emotions`, `themes`, `document_types`, `date`, `semantic_query`). Go adds
`relationship_normalization_version`, `relationship_class_version`,
`author_match` and role-aligned `mention_matches` (`absent`, `unresolved`,
`ambiguous`, `resolved` with `person_id` **only** for one currently accessible
Person), plus `author_relationships` and role-aligned
`mention_relationships`. Each relationship retains its raw phrase and status
(`exact`, `class`, `direction_conflict`, `unresolved`); exact values and class
options use only the versioned, deployed Go vocabulary. Neither a relationship
term nor a model-suggested name confirms a database edge.

Errors use the normal request-ID envelope: 400 for invalid input, 401 for no
session, 403 for required password reset, 502
`invalid_discovery_interpretation` for untrusted/invalid worker output, 503
`discovery_interpretation_unavailable` for provider/worker failure, and 500 for
unexpected database failure. Never echo the query, model response, credential,
or dependency error in a failure or operational log. Unknown identities and
relationships remain visible for user correction, never guessed into filters.
The preview is disabled by default until the remaining contract and release
gates are accepted.

## Experience and query interpretation

Discovery lives under **Collections → Discovery** (planned route
`/collections/discovery`). Collections and collection-derived permissions do not
exist yet; the Discovery navigation and user-owned saved searches must not assume
or silently implement collection membership or collection permissions. The screen
has a query box, editable **What Discovery understood**, saved-search list, and
one result card per accessible document. The user can submit a query, revise the
interpretation, save/rename/delete the search, reopen saved results without a
model call, and explicitly **Refresh results**. Existing exact and semantic search
remain accessible while Discovery is built.

One schema-constrained **query interpretation** operation in the Python worker
extracts names, roles, relationship phrases/classes, document type, temporal
bounds, emotion/theme intents, and residual semantic intent. The decision
component proposes exact and *adjacent* taxonomy labels, each distinguished with
weight/reason, in the **same structured response**. This is one API contract, not
a license for the model to produce SQL, database IDs, permissions, arbitrary
enums, or an authoritative score. The Go API authenticates the request, validates
all fields against the *deployed*, versioned `emotions-v2` and `themes-v2`
vocabularies and supported document/relationship types, and resolves names only
against Persons and aliases accessible to this user. It preserves ambiguous and
unresolved names for display and correction; it never guesses a Person ID. Model
text and saved interpretations are untrusted input, not permission decisions.
The general words `relative`, `relatives`, `family`, and `family member(s)`
share the same broad `family-relationships-v1` class: currently supported
blood/adoptive/step/foster relations, in-laws, guardians/wards, and current
spouses/partners/fiancés. Former partners, dating relationships, and social
roles are excluded by default; a specific requested relationship still uses
its exact value. A new supported relationship does not silently join the class
without a new version. Cousins are not yet a supported stored relationship and
cannot match until that vocabulary is added. Expansion uses the Go-approved
set, not arbitrary model labels. “Confused” need not be a stored emotion label; an adjacent mapping
must be identified as an approximation, not an exact classification. Anger is an
emotion, not automatically every conflict-related theme. Taxonomy versions and
expansion rules are recorded with the saved interpretation.

Represent people **by role and direction**, separately:

- author name and/or author's relationship **to the searching user**;
- mentioned name and/or mentioned Person's relationship **to the searching user**;
- mentioned Person's relationship **to a document author** (including the
  possibility of multiple authors; never invert the edge silently).

Use reviewer-confirmed Person associations and persisted relationship edges.
Pending Person/relationship suggestions or an unreviewed text occurrence are not
confirmed identities. A missing relationship is **unknown**, not proof of a
negative. A name match does not bypass document or Person access controls.

In the v1 interpretation, `before` and `after` are **strict/exclusive** calendar
bounds: `before 1970` means strictly earlier than January 1, 1970;
`after 1970` means strictly later than December 31, 1970. A full date excludes
that day. `between` supplies both bounds, and ranges with no possible whole
calendar day between them are invalid. The interpreter defaults `hard=false`;
`hard=true` is for explicit-only/strict requests or a user-edited requirement.
A partial stored year cannot prove a day-specific hard filter; the future
retrieval lane must represent unknown precision rather than invent a day.
Relative dates are **not implemented** in the current interpreter. An unused
Go helper deterministically resolves the exact phrases “last year” and “last
month” from a supplied UTC reference date; a future search must capture and
return that date, show normalized absolute bounds, and leave ambiguous seasons
unresolved rather than guessing. See the [result contract](discovery-result-contract.md#request-lifecycle-and-validation-proposed).
In Discovery,
“before 1970” is a **soft preference** by default: earlier documents satisfy it;
1970 or 1971 may still appear with decreasing proximity, visibly marked **near**,
not ✓. Undated documents say **date unknown**. The UI allows an explicit **Only
before 1970** hard filter. Do not invent missing dates or treat a year-only
document date as a day-specific date. Other explicit metadata filters may be made
hard by the user; the UI must show which are preferences versus requirements.

### Acceptance examples for interpretation (not model-quality benchmarks)

| Query | Validated intent | Safe resolution / later retrieval expectation |
| --- | --- | --- |
| “Letters from my brother about moving” | author relationship **to user** = `brother`; type `letter`; residual topic `moving` | Only a confirmed permitted relationship and author association can establish the author tier; no name is inferred. |
| “Letters mentioning the author's wife” | mention relationship **to author** = `wife` | Never interpret as the searcher's wife or reverse the edge. Multiple authors require an explicitly matching permitted author–mention edge. |
| “Letters from a family member” / “Letters from a relative” | identical versioned `family` author-to-user class | A class is a set of *possible stored relationship values*, not a Person identity or confirmation. |
| “Letters by Ada” | author name `Ada` | Multiple accessible exact-name/alias candidates are `ambiguous` with no Person ID; hidden aliases and Persons do not appear. |
| “Letters before 1970” | `before=1970`, `hard=false` | Earlier is preferred; later documents may remain with a **near** cue, not a check mark; unknown date remains unknown. |
| “Only letters after 1969 and before 1971” | `after=1969`, `before=1971`, `hard=true` | Exclusively 1970 dates can satisfy the future hard range; a year-only date must not be turned into an invented day. |
| Topic in a segment crossing pages 2, 5 and 20 | segment evidence, not a model-supplied page number | Later retrieval must derive the page union from current authorized span/page links and display `pp. 2, 5, 20`, not a fabricated 2–20 range. |

These are acceptance **fixtures to implement** at the retrieval/fusion gates, not
claims of current search behavior or measured model accuracy. The preview does
not fetch documents, persisted relationship edges, pages, or classification
matches.

## Retrieval, location, and scoring

The [planned search-result contract](discovery-result-contract.md) is the
working response schema for the following rules. It is **not** the implemented
interpretation preview or a live search route.

For each interpreted query, embed the residual query using the configured profile
matching stored segment vectors. Run two logically independent authorized lanes:

1. **Structured:** current document metadata, confirmed authors/mentions and
   permitted Person/relationship edges, and current-version *segment*
   classifications for emotions/themes. A document-only criterion (author/type/
   date) does not imply that every segment matches a subject criterion.
2. **ANN:** current, profile-matched *segment* HNSW retrieval by context. Apply
   document authorization inside candidate retrieval **before** the ANN limit;
   never retrieve a global top-k and filter inaccessible rows afterward.

Both lanes must return useful evidence and explicit partial failure status if one
is unavailable; never silently relabel lexical output as semantic output. Do not
assume summaries or summary embeddings exist. Rank matching **segments** first;
combine overlapping segmentation windows representing the same passage. Present
**one card per document**: use its best segment for topical relevance, show a
bounded list of other matching segments and their lane(s), and do **not** sum or
reward the number of hits. Preserve stable segment IDs, first/last span IDs,
current revision IDs, snippets, and accessible navigation targets. A document
can appear from either or both lanes; a missing classification or embedding is
unknown/unavailable, not a negative result. For a metadata-only query (for
example, “letters by Ada”), allow a document-level result without inventing a
matching segment, snippet, or context percentage; supply document navigation
and known metadata instead.

Derive page coverage for each matching segment from the segment's first-to-last
ordered span range and page-span links, then union, sort, deduplicate, and
compress **only consecutive page numbers** across relevant segments. Display,
for example, `pp. 1–7`, `pp. 2, 5, 20`, or `pp. 4–9, 18, 23–24`. Each segment has
a clickable page/span target. Semantic chunk coverage is not an exact word-level
highlight and must not imply the requested phrase occurs on *every* covered
page; exact-text matches keep their more precise anchors. Continuous documents
without meaningful pages use passage locations instead.

Scoring must be documented, versioned, and testable. Expose a **0–100 relative
match percentage**, not a probability of correctness, plus per-component
contributions: best-chunk context, exact vs adjacent emotion/theme match,
author/mention/relationship evidence, document type, and date/proximity. Normalize
active components so absent criteria do not count against a document; define how
missing data differs from a failed match. Calibrate vector similarity to a
bounded context contribution rather than displaying raw cosine as a probability.
Do not double-count the same author or evidence from both lanes. Date proximity
falls off with distance from a soft boundary; hard constraints actually exclude
out-of-range results.

**Author is a strong preference, not a mandatory filter.** Give requested-author
(or confirmed requested author-relationship) documents with substantive topical
relevance priority, ranking *within that tier* by the best segment's relevance.
Strong context/theme/emotion matches by other authors remain visible. An author
match with essentially no topical relevance loses priority to a strong other-
author match **when the query expresses a topical intent**; metadata-only author
searches need no topical floor. The initial pure-Go
`discovery-score-v1` floor is 25% of active topical support **from one passage**;
it is a synthetic-test baseline, not empirical model calibration. Unresolved or
ambiguous names never earn the author tier. Display author-priority tier/reason
separately from the numeric relevance score so ordering is explainable. Define
stable ties, pagination, and bounded candidate overfetch before implementation:
segment top-k alone can hide lower-ranked documents in a preferred tier.

Each result card displays the best snippet and a percentage; ✓ only for verified
criteria (e.g. confirmed author or actual classified emotion). Adjacent matches,
near dates, and missing/unclassified evidence have distinct cues. Show a
best-chunk context percentage, match reasons, page coverage, and other matching
passages. Never present a model-suggested Person as a confirmed author/mention.

## Saved searches and privacy

Saved searches are **private and user-scoped**. Save original query, edited
validated interpretation, versioned parser/taxonomy/relationship-expansion and
scoring configuration, embedding profile, creation/refresh time, ordered result
snapshot, component scores/reasons, and segment/page/revision references. Opening
a snapshot does not call a model or rerank by default. Do not store credentials,
presigned URLs, or raw provider output. Fetch current authorized document data
for display; recheck document *and Person-field* visibility on **every** read.
Revoked results disappear, not merely receive a “stale” badge. If a source
normalization/segmentation/classification/embedding revision changes or its
navigation anchors no longer apply, mark the saved result **stale**, omit
unsupported evidence, and offer explicit refresh. Never show a stored snippet or
Person name after access is revoked. Define retention/deletion and bounded
snapshot sizes when designing the migration. A saved result is historical search
evidence, not a permanent grant or an automatically updated index.

## Delivery plan (complete each gate before exposing the next)

The Phase 0 **design** gate was reviewed against deployed vocabularies,
synthetic contract tests, safe identity/date rules, retention/privacy choices,
and the future response shape. It passes as an **initial versioned contract**,
not model-quality or authorization evidence. The preliminary Phase 1 preview
remains disabled by default. No Discovery *search* endpoint may use these
contracts until later permission-filtered retrieval, profile calibration,
end-to-end authorization tests, and release gates pass.

- [x] **0. Contracts and examples (reviewed initial design).** Interpretation preview,
  relationship classes/direction, strict date-bound meaning, and safe failure
  codes are specified below. The [reviewed initial search-result design](discovery-result-contract.md)
  defines evidence fields, soft/hard date treatment, component/status meanings,
  permission-safe failure and cursor semantics, draft cursor/window TTL,
  bounded saved-snapshot retention and invalidation. The unused pure-Go
  `discovery-score-v1` fixes an initial numeric component table, 25% topical
  floor, date proximity curve, bounded candidate/author-quota selection,
  deterministic ordering, strict partial-date checks, bounded page coverage, structural
  result-card checks, and a bounded/strict future request parser; synthetic
  invariant tests pass. Verify/tune profile-specific
  Reviewed the proposed result shape, initial weights/budgets/floor,
  calibration-policy mechanism (**no actual profiles approved**), cursor expiry,
  retention and revocation semantics. Fixed a quota-overlap issue: preferred
  documents cannot consume general-alternative slots, including before SQL
  limits. SQL permission/ANN coverage, window
  migration, revocation/concurrency tests, and representative model calibration
  are **later implementation/release gates**, not prerequisites for writing a
  Phase 0 contract. User-visible language and failure states have draft copy
  in the result contract.
  The historical [query-prompt.md](query-prompt.md) has been reconciled as a
  **non-executable** comparison against live taxonomies, types, and Person
  values; [Phase 0 acceptance examples](discovery-phase0-examples.md) cover
  author vs mention, relative/absolute dates, ambiguous aliases, unsupported
  media and cross-page segments. Convert those fixtures to retrieval and
  permission tests in Phases 2–3; do not treat them as model-quality results.
- [ ] **1. Query worker and Go boundary (in progress).** A preliminary service-token-
  protected worker parser/decision endpoint and model override exist. A
  feature-gated Go service validates the current taxonomy, document types, roles,
  bounds, and worker response size and resolves *exact* names/private aliases
  only through user-scoped Person permissions; ambiguity remains unresolved.
  Go also distinguishes exact supported relationship terms, unresolved phrases,
  direction conflicts, and the versioned broad family class without turning any
  of them into Person IDs. The authenticated, password-reset-protected
  interpretation-only preview route is feature-gated off by default and returns
  validated interpretation plus user-scoped identity statuses, never documents
  or relationship edges. Its contract remains subject to gate 0. The worker
  retrieves a model digest from Ollama and Go validates it; a missing digest
  fails rather than inventing provenance. The broad family class is versioned
  and has identical membership for “relative” and “family member.” Complete
  broader public search wiring and end-to-end retrieval authorization before
  exposing Discovery search; never return guessed IDs. Continue testing malformed output,
  conflicting relationships, stale taxonomy labels, prompt injection,
  unresolved names, provider failures, and Go-side authorization.
- [ ] **2. Structured retrieval.** Add ordered migrations/indexes as needed;
  retrieve only authorized, current-revision author/mention/relationship,
  metadata, and segment classification evidence. Test role direction, private
  aliases, relationship classes, unknown vs absent, revoked Person/document
  permissions, multi-author documents, partial dates, and soft/hard ranges.
- [ ] **3. ANN + document fusion.** Reuse profile-matched query embedding and
  authorized ANN SQL. Add bounded candidates from both lanes, overlapping-chunk
  deduplication, best-chunk scoring, page union/range formatting, tiered author
  priority, stable pagination, component explanations, and explicit degradation
  on one-lane failure. Test no count-based score boost, multi-page/noncontiguous
  ranges, insufficient ANN candidates, extreme irrelevance, and revision changes.
- [ ] **4. Saved-search API/storage.** Add private saved-query and bounded result
  snapshot migration plus create/list/open/rename/delete/refresh endpoints. On
  every open, reauthorize and suppress revoked content before sending any cached
  fields. Test repeat-open without model calls, stale marking, explicit refresh,
  concurrent changes, retries, and permission revocation.
- [ ] **5. Collections → Discovery UI.** Add navigation without implying
  collections themselves are implemented. Build editable interpretation,
  soft/hard toggles, saved-search management, per-document percentage/evidence
  cues, best/other passages, compressed pages, click-through navigation, loading
  and partial-error states. Verify keyboard/screen-reader cues (not color alone),
  mobile layout, and browser flows across images, scanned/digital PDFs, and
  continuous typed documents.
- [ ] **6. Release verification.** Run Go/Python/web suites and permission-aware
  PostgreSQL integration tests. Review a representative annotated query set for
  parser accuracy, ranking, page navigation, date behavior, score explanations,
  profile-specific semantic calibration, and performance under bounded candidate
  counts. Do not run model benchmarks without explicit authorization. Update API/data-model/
  frontend/search docs to implemented status **only after** the routes, tests,
  migrations, and browser checks land. Do not remove the existing exact or
  semantic search modes.

**Definition of done:** a user can submit and correct a Discovery query, see
accessible document-level results with explainable scores and clickable matching
chunks/pages, save and reopen the same snapshot without inference, refresh on
request, and never retrieve revoked or unconfirmed identity evidence; all gates
above are checked with corresponding tests. Only the Phase 0 **design** gate is reviewed; Phases 1–6 and the user-facing
Discovery definition of done remain incomplete.
