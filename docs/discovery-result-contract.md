# Discovery search-result contract (Phase 0 reviewed design)

**Reviewed design for the future natural-language Discovery search, not its implemented API.** A separate, default-off-in-code exact-label taxonomy lead route is enabled and browser-checked only in the development pilot; it does not implement this general contract or the interpretation preview. This contract describes the future document-level Discovery *search* response. An unused, permission-scoped metadata/confirmed-Person evidence
loader and an independently bounded preferred/general metadata candidate SQL
reader have begun Phase 2 groundwork. A separate, unused classification
reader additionally rechecks the latest successful transcription/normalization/
segmentation/classification chain, deployed taxonomies, document permission,
and segment hash before returning bounded matching evidence. These readers
are not a final scorer, result card, or public route. A separate permission-
scoped status reader can now distinguish complete current nonmatches from
missing/stale classification in one SQL statement; a bounded-input filter
retains matched candidates only within its supplied document set. A distinct,
independently bounded SQL candidate source can now find complete, authorized,
current taxonomy matches outside metadata candidate windows; it is internal,
unranked, and not a public API. A bounded, internal normalized-segment
excerpt/page-link reader and delivery handoff now recheck current authorized
passage, Person, classification and page evidence; neither provides a score,
public response, or atomicity across a future HTTP write. Public delivery must
still define and test reauthorization/revision behavior at its response boundary. This
contract does not authorize exposing a route. The existing exact/semantic
`POST /api/v1/search` response is unchanged. The principles and delivery gates
in [Discovery search](discovery-search-plan.md) still require authorization
and model-quality verification before any public search release.

## Request, validation, and identity boundary

A future search request submits the user's original query and either a
Go-validated/edited interpretation or a request to interpret it. The latter
calls the service-token worker once; pagination and opening saved results never
silently call a model. Any edited interpretation is **untrusted**, validated
against the same deployed taxonomies, Person permissions, date rules, role and
relationship vocabulary as a worker interpretation. A client-supplied Person ID
must be checked for that user on *every* search, and ambiguous/unresolved names
must never silently become IDs, confirmed author matches, or hard identity
filters. The client cannot submit SQL, embedding vectors, score weights,
classification provenance, evidence IDs, permission decisions, or a
self-constructed cursor; only a server-issued opaque cursor is accepted for a
later page. The user may edit the interpreted intent, including soft/hard date
preference, but Go is the sole source of resolved IDs and normalized classes.

Every data-producing stage must constrain its candidate relation to accessible
**documents and Persons before its limit**. This includes author/mention
association and relationship-edge joins (both endpoints must be permitted),
classification, ANN, page/span, snippet, and navigation queries. Permission to
read a document does not imply permission to see its associated Person. A
private alias is scoped to the requesting user; a resolved name is not evidence
of a confirmed document association. With multiple authors, a requested
mention-to-author relationship must refer to an actual permitted edge to a
**specific associated author**; do not cross-join unrelated authors or invert
its direction. Missing or pending associations/edges are `unknown`, not verified
or proved absent. Unreviewed Person suggestions are never evidence.

## Request lifecycle and validation (proposed)

Reserve a **separate** future `POST /api/v1/discovery/search` route; do not add a
`mode` to the existing `/search` response or reuse the interpretation preview
as a search endpoint. The initial request is either
`{"query":"...","interpret":true,"limit":20}` (interpret once, then search)
or `{"query":"...","interpretation":{...},"limit":20}` (search an edited,
validated interpretation). Exactly one of `interpret` and `interpretation` is
present. A user correction must not automatically trigger another model call.
An interpretation submitted by the browser uses the role/direction/date/
taxonomy shape of the Go-validated preview, **not** its model provenance or
resolved IDs; Go rederives those. An unused Phase 0 Go `ParseSearchRequest`
now enforces exactly one mode, rejects duplicate/unknown JSON fields (including
nested fields), model provenance and Person IDs, and bounds a proposed request
body to **16 KiB**. Its cursor check verifies *shape only*; a future service
must bind/authenticate the token, recheck permissions and revisions, and impose
an HTTP body limit before calling the parser. Require an applicable search
criterion. An all-unresolved identity/relationship/date
interpretation is a clarification request, **not** a request to scan the whole
archive or grant a low-confidence Person filter. The current version's bounded quoted
`unsupported_medium_phrases`, `unresolved_time_phrases`, and
`self_authorship_phrase` are clarification hints, not search criteria; a
request with only hints is rejected by the unused Phase 0 search-request parser.
Any future edited-query route must revalidate these phrases against the
original query before they can affect authorization or filters. Version/tag each accepted edited interpretation. The unused Go
`ValidateEditedInterpretation` shares worker-intent vocabulary/date/role
validation without trusting worker provenance or browser-supplied Person IDs;
a future request handler must still use a strict decoder and re-resolve every
identity against the current user's permissions before retrieval.
For user-supplied exact Person IDs (if an editor later supports selecting one),
introduce a separate explicitly validated selector rather than accepting the
preview's `person_id` field as trusted input. No `hard` Person/type filter is
implied by the current Phase 1 schema; adding one requires a versioned input
field and explicit tests. The request's `limit` is 1–20, default 20.

**Relative calendar dates are not yet supported by the Phase 1 preview** (its
schema accepts only explicit `YYYY` / `YYYY-MM-DD` bounds and has no captured
reference date). An **unused**, deterministic Go `ResolveRelativeDate` helper
now converts the exact phrases “last year” and “last month” against an explicitly
supplied UTC reference date; it rejects unsupported phrases. Before a future
search accepts these phrases, capture and return a server-chosen UTC
`reference_date` with the validated interpretation and save it with the query;
the worker cannot invent its own clock or silently move the interval on a later
page/open. Convert relative
calendar years/months deterministically against that date and present the
resulting absolute bounds to the user for correction. Because `before`/`after`
are exclusive, to include all of 2025 use `after=2024`, `before=2026` (year
bounds), not `after=2025`, `before=2025`. “Last summer,” ambiguous seasonal
hemispheres, and relative phrases without a deterministic rule stay
`unresolved_date` and require clarification instead of a guessed filter.
A future search must not treat a model-supplied absolute date inferred from a
relative phrase as validated without the captured reference date and a
server-checked calendar conversion; it must not pass an unresolved date off as
verified residual semantic evidence. Explicit refresh may reevaluate a relative period **only** after displaying
and accepting the new reference date; reopening a saved snapshot cannot move
its historical date window. This is a Phase 0 design requirement, not a claim
that the worker or Go implements relative dates today.

A subsequent page uses **only** the opaque cursor, for example
`{"cursor":"<opaque-token>"}`; mixing a cursor with new query, edits, or limit
is invalid. A new or edited search starts a new window. A cursor never calls
interpretation or embedding again. Fresh-search errors use the same request-ID
error envelope as other public APIs: 400 `invalid_discovery_search`, 401/403
for authentication/password reset, 409 `search_revision_changed` for a
non-reconstructible window, 503 `discovery_search_unavailable` if every
applicable retrieval lane fails, and 500 for unexpected infrastructure errors.
The exact error names and route are proposals until authorization and
integration tests exist. A failed model interpretation remains a distinct 503,
not an empty result. Never send raw provider errors, prompts, or query text in
an error body or log.

## Planned response envelope

The search response has a separate version from the worker's interpretation:

```json
{
  "contract_version": "discovery-results-v1",
  "interpretation": { "validated": {}, "resolutions": {} },
  "provenance": {
    "interpretation_version": "discovery-interpretation-v7",
    "model_provider": "openai",
    "model": "gpt-6-luna",
    "model_version": "unavailable",
    "decision_model_provider": "jev",
    "decision_model": "jev-latest",
    "decision_model_version": "jev-1.14.0",
    "gate_yes_threshold": 0.5,
    "emotion_taxonomy_version": "emotions-v2",
    "theme_taxonomy_version": "themes-v3",
    "relationship_class_version": "family-relationships-v1",
    "taxonomy_mapping_version": "discovery-taxonomy-mapping-v3",
    "score_version": "discovery-score-v2",
    "embedding_profile": null
  },
  "lanes": {
    "structured": { "status": "ok", "candidate_limited": false },
    "semantic": { "status": "not_applicable", "candidate_limited": false }
  },
  "pagination": { "limit": 20, "next_cursor": null, "candidate_limited": false },
  "items": []
}
```

Hosted model aliases are not immutable digests: OpenAI currently supplies no
validated immutable version (`model_version: unavailable`); Jev reports its
concrete serving version per request. A change across Jev batches fails closed.
This provenance does not substitute for representative accuracy review.

The example is **a shape**, not an executable request, deployed version, or a
claim that semantic similarity is calibrated. The deterministic initial score
rules are implemented as a **pure, unused** Go contract in
`apps/server/internal/discovery/scoring.go`; they do not retrieve evidence,
check permissions, expose an endpoint, or constitute a released score. `interpretation.validated` contains only the
Go-approved current interpretation (including bounded quoted unresolved
intent, if present); `resolutions` carries per-role statuses
(`absent`, `unresolved`, `ambiguous`, `resolved`) aligned by index to the
mentioned criteria. A `person_id` appears only for a uniquely resolved,
currently permitted Person. Include model name/digest when a worker actually
interpreted the query; for user edits or saved results retain the original
provenance and label the interpretation as edited, never attribute edits to the
model. Do not expose internal prompts, vectors, raw worker responses, or query
provider credentials. `embedding_profile` is null for metadata-only queries;
otherwise it identifies the supported provider/model/version/configuration,
dimensions, metric, and calibration version, but contains no vector.

`lanes.*.status` is `ok`, `not_applicable`, or `failed`; a successfully queried
lane with no hits is `ok`, not `failed`. A hit on one lane does not claim the
other succeeded. `candidate_limited` signals a cap reached, not an estimated
total. If at least one applicable lane succeeds, HTTP 200 can return partial
results and explicit lane failure; if **all applicable** lanes fail, use a safe
503 error envelope and no results. A metadata-only query does not require an
embedding and has `semantic: not_applicable`. Unsupported embedding profiles,
worker failure, and no available profile must never be called a semantic match
or silently converted into lexical matches. A normal empty search is 200 with
`items: []` and no invented evidence.

## Document card and evidence schema

Each `items[]` element is **one currently accessible document**, not one
segment or matching Person. Proposed fields (nullable fields are explicit when
important; field names are not yet a published API):

- `document`: `id`, accessible `title`, `document_type`, and `date` with
  `value` and `precision` (`day`, `year`, `unknown`). Migration `000033` stores
  explicitly edited year precision and marks earlier populated dates as `day`;
  `year` is **not** inferred from a missing day. Existing databases must apply
  that migration before running updated code. Optional metadata is
  subject to document authorization. A document navigation target always exists.
- `relevance`: integer `percentage` in 0–100, `score_version`, `author_tier`
  (`preferred`, `ordinary`, `not_applicable`), `topic_tier`
  (`substantive`, `unsupported`, `not_applicable`), and ordered `components[]`.
  The percentage is **relative relevance within this query**, not a probability,
  confidence in the model, or a verified-fact percentage. The tier is a separate
  ordering decision, not hidden points in the percentage.
- Each component has `criterion` (`context`, `emotion`, `theme`, `author`,
  `mention`, `relationship`, `type`, `date`), `status` (`verified`, `near`,
  `unverified`, `unknown`, `unavailable`, `not_matched`), `earned`,
  `possible`, `reason_code`, and permitted `evidence_ids[]`. `earned` and
  `possible` are bounded nonnegative score units; the displayed percentage is
  `round(100 * sum(earned) / sum(possible))` for active components, capped to
  0–100. A criterion not requested is omitted, not given zero points. A
  requested but missing datum has `unknown`, a failed lane has `unavailable`,
  and a provable metadata mismatch has `not_matched`: none earns verified
  credit. An absent or pending Person edge is `unknown`, not a proved negative. `near`
  is **not** a check mark. Reasons use stable codes plus safe presentation
  labels; model-provided reasons are not verification.
- `people_evidence[]`: a bounded set of **permitted** confirmed author/mention
  association or directed relationship references. Include role, direction,
  associated `person_id`, and `relationship` only if that association/edge and
  both Person endpoints are currently accessible. Link each reason to the
  requested criterion; do not expose hidden names, IDs, aliases, or edges by
  rendering a count or a `hidden` placeholder. If a document is accessible but
  its Person is not, omit Person evidence and score it as unknown, not a verified
  author/mention. An author-tier match requires a permitted, confirmed author
  association (and a permitted edge for relationship-to-user queries).
- `best_passage` and `other_passages[]`: `null` / `[]` for metadata-only hits.
  A passage includes bounded plain-text `snippet`, `lanes` (`structured`,
  `semantic`, or both), one to 16 current `segment_ids`,
  `segmentation_run_id`, `normalization_version_id`, `first_span_id`,
  `last_span_id`, `pages` (sorted unique positive page numbers), and a
  permission-checked navigation target (`document_id`, `span_id`, optional
  `page_number`). A passage derived only from document metadata is forbidden;
  a structured *segment classification* can be passage evidence. A classification
  match must cite a current compatible classification run. A semantic match
  must cite a current profile-matched embedding run. No passage may cite an old
  revision to fill a current evidence gap.
- `matching_page_ranges[]` and `page_coverage_truncated`: ordered
  `{ "first": 2, "last": 2 }` intervals derived from **shown matching
  passages**, not every page in a document. The pure Go Phase 0 helper
  `SummarizeMatchingPages` bounds the union to the first 500 sorted unique
  pages and explicitly sets `page_coverage_truncated` if more are present;
  a UI must say “Page coverage incomplete” rather than imply exhaustiveness.
  Only immediately consecutive pages collapse. The unused Phase 0
  `ValidateCardShape` checks source revision/anchor IDs, declared lane and
  corresponding classification/embedding run references, document-bound
  navigation targets, consistent segmentation/normalization and
  per-lane classification/embedding run references per card, nonduplicated
  source segments, bounded snippets/page lists, displayed
  passage count, and that page coverage equals the union of **shown** passages
  with an explicit flag if a cited page list was capped. This is a structural
  check, **not** proof that
  IDs or text are authorized/current; retrieval must establish that first. The UI may format `pp. 2, 5, 20`;
  it may not claim a word-level hit or exact highlighting from an embedding
  window. Continuous documents with no meaningful pages have an empty range
  list but retain a span/passage navigation target. Do not manufacture `page 1`
  for metadata-only results. An exact-text anchor, if added later, must have
  its own verified offset/provenance.

Overlapping segmentation windows representing the same passage are merged for
presentation. Retain their source IDs, select the strongest *single* chunk as
that passage's topical score, and do not add points for overlapping chunks,
additional passages, duplicated author associations, or the same evidence in
both lanes. Show at most one best passage and a small bounded set of alternatives
(initial design budget: four); never let snippet or page coverage claim more
than the returned authorized evidence supports.

## Scoring and ordering rules awaiting calibration

The draft `discovery-score-v2` fixes **initial** active-component weights
(context 40; emotion 15; theme 15; author 15; mention 10; type 5; date 5),
rounding to the nearest integer, soft-date proximity and author floor. The
unused pure scorer bounds one input to five coherent passages, 33 distinct
requested criteria (12 emotions, 16 themes, five other categories), and at
most 66 raw entries per criteria/evidence collection including duplicates.
These caps are structural; they do not authorize any evidence. An
author-to-user relationship is part of the verified author criterion and a
mention-to-author relationship is part of the verified mention criterion;
`relationship` may be a separately explained **zero-weight** diagnostic
component but cannot add points again for the same Person/edge. For multiple
distinct requested labels in one category, divide that category's possible
points evenly across those labels; exact duplicates collapse. Absent criteria
are omitted and active weights renormalize in the percentage. An adjacent
emotion/theme label can earn at most **20%** of that criterion's points, and
only when a current compatible segment classification supports it. An adjacent-only
theme therefore cannot meet the 25% topical floor by itself; it may appear as
a related alternative, never as an exact-theme match. A soft
date beyond the boundary earns a fraction `0.49/(1 + days/365)` of the date
component; `days` is the nonnegative number of whole calendar days past the
strict bound, so a near date never receives a verified check mark. The
versioned topical author floor is **25% of the active topical possible points
from one passage**. This is a heuristic contract with offline invariants,
**not** model-quality calibration or a claim that 25% is an empirically optimal
cutoff. Changing it requires a new score version and tests. Profile-specific
cosine-to-context calibration is still required before a semantic result can
use this score. The unused Go `CalibrateContext` requires an exact match between
query profile, stored profile, and a reviewed deployment policy (provider,
model/version, configuration, dimensions, cosine metric and policy version).
It fails closed with no policy; **none is approved/configured yet**. A policy
maps cosine similarity into bounded relative context strength, with weak
matches unverified and all semantic matches below exact credit. Synthetic
thresholds in tests are not real-model settings. Never pass raw cosine,
confidence, or an invented probability to the scorer. No weight, cosine threshold, or floor is assigned by the query
model. A context component uses the *best eligible
segment*, not a sum of segment similarities or a raw cosine reported as a
probability. An exact taxonomy request can be `verified` only when a current
segment classification supports it. A model-suggested exact synonym without
an explicitly versioned Go mapping is downgraded to adjacent for review; a
mapping alone does not prove document evidence. An adjacent proposal with supporting
classification remains `near` (the *mapping* is approximate), never ✓;
without support it is `unverified` or `unknown`. Classifications are
independent of document metadata: an author match cannot manufacture a topical passage. A missing
classification or embedding is unknown/unavailable, not evidence of absence. Classification runs
carry catalog/definition provenance and a per-label complete-score manifest. A current, hash-checked
stored positive for a requested key remains positive evidence across definition revisions; preserve
the old definition hash and do not imply the old and current definitions had identical meaning. A
missing label may be called `not_matched` only if that key was scored for every segment in the
complete current run. Otherwise its per-label status is `unknown`—not a verified negative. OR
alternatives combine so any checked positive wins, while unassessed alternatives remain unknown.
The query response reports per-label coverage counts over the current classified cohort and each
returned card reports each selected label's `matched`/`not_matched`/`unknown` status. Historical
secondary-emotion candidate scores were not stored, so their absence cannot establish a legacy
negative. Migration 000041 removes unsupported historical secondary-label completeness claims but
does not invent scores or change stored positive winners.
Author, mention, and document type criteria cannot earn fractional `near`
credit: only confirmed permitted roles/types are verified, while missing or
unconfirmed roles remain unknown. `near` applies only to calibrated context,
adjacent emotion/theme, or explicitly soft dates. Only active components contribute to `possible`; requested but unavailable
components stay in that denominator with zero earned credit **and an explicit
status**, rather than being quietly dropped and inflating the percentage.
If no active criteria can be scored, return `percentage: null` and explain why,
not 100. Date soft proximity may earn partial credit labelled `near`; a hard
constraint excludes out-of-range or not-provably-in-range records rather than
awarding proximity. An undated document under a **soft** date stays eligible as
`unknown`; under a hard date it is excluded. For day-precision stored dates,
`before` and `after` are exclusive; a stored year interval qualifies for a hard
bound only if its **entire possible interval** satisfies every bound. The
unused Go `EvaluateDate` / `ParseDocumentDate` contract tests day/year
intervals, exclusive boundaries, hard exclusion, missing dates, and
ambiguous partial dates. The committed migration 000033, applied to the existing development database, adds
explicit day/year precision; it backfills prior populated dates as `day` and
requires a distinct user edit for `year`. A year-only date is stored as January 1
with `date_precision: "year"`, but its evidence interval covers the whole year.
The internal Phase 2 metadata reader and both hard-date candidate sources use
that explicit precision. Neither this migration nor the internal reader releases
public Discovery results. An empty date criterion is rejected
by both the worker and Go, rather than becoming a misleading hard filter.

The *topical* components (`context`, `emotion`, `theme`) must come from **one
best coherent passage** for the document. Pick it by the highest eligible
versioned topical score after overlap deduplication; never take the best
context from chunk A, emotion from B, and theme from C and add them as though
one passage proved all three. Other passages explain additional possible
matches but cannot raise the document's score or author-priority tier. Distinct
requested labels may be scored within that best passage; repeated synonyms or
duplicate model proposals for the **same** criterion/label collapse to one
component. Metadata (`author`, `mention`, permitted relationship, type, date)
is document-level and counted once per unique criterion; it cannot be used to
manufacture topical support. Exact classification support can earn more than
an adjacent-label approximation, while neither can become verified without a
compatible current classification. For a soft date, near credit must be
strictly less than verified credit and monotonically decrease as distance from
the satisfied boundary increases; unknown earns none but remains visible.
These deterministic, benchmark-free invariants have synthetic tests for the
versioned `discovery-score-v2` (replacing the unshipped v1's 50% adjacent credit);
its weights and ANN profile calibration
still require representative verification before release.

For several explicitly reviewed People in either role, interpret each role
as **OR**: one currently permitted confirmed author or mention satisfies that
role; additional matches are separately explained. A document satisfying at
least one requested author **and** at least one requested mention should lead
among comparably topical documents. More matched People within a role may
break a tie *after* coherent-passage topical strength and normal score, but
must not add score points, override a stronger relevant alternative, or turn
an unverified Person/edge into a match. If context is unavailable, do not
pretend that semantic relevance was checked; exact compatible emotion/theme
evidence can still establish structured topical support. Never combine one
requested Person's alias with another's edge, or count hidden associations.
This is a reviewed ordering policy, not a calibrated or released ranker.

For a requested author/author-to-user relationship, a **verified** permitted
association with substantive topical support enters `preferred`; the other
results remain `ordinary` and visible. With no topical criterion, a verified
author may be preferred without a passage or invented context score. An
essentially irrelevant author hit must not outrank a strong topical alternative.
Ambiguous/unresolved names and pending relationships never earn `preferred`.
The 0.25 topical floor is an initial, versioned parameter tested against
synthetic cases; it still needs representative-query calibration before release.
For queries with a topical intent,
order (1) verified preferred-author **and** substantive-topic cards,
(2) substantive-topic alternatives, then (3) unsupported-topic cards, even
when category 3 has a matching author. For metadata-only queries there is no
topical floor: verified author matches lead without a fabricated passage.
Within each ordering group, compare coherent best-passage topical strength
first; among comparably topical documents prefer verified coverage of both
requested Person roles, then the calibrated score, then additional *distinct*
permitted selected People as a tie-breaker, then stable `document_id` ascending.
Do not add a new score bonus for Person count. The unused pure Go Phase 0
`BetterScoreWithRoles` now enforces this ordering from bounded, independently
verified distinct-Person counts; its predecessor `BetterScore` cannot infer
extra People from one verified role component and assumes at most one per role.
Neither helper checks permissions or grants access. The current internal diagnostic
uses exact emotion/theme categories in one shown segment as a limited proxy,
not a calibrated topical score or semantic retrieval.
The `author_tier` and `topic_tier` explicitly explain this ordering separately
from the percentage; score alone is not a claim that the first card wins on
every component.

## Limits, pagination, and revisions

Request `limit` is 1–20, default 20. Return a bounded number of document cards,
up to four additional passages per card, bounded plain-text snippets (proposed
max 400 Unicode code points each), and no unbounded Person arrays or page lists.
Initial `discovery-score-v2` bounded budgets: up to **200 distinct authorized
structured documents**, reserving up to **100** for confirmed preferred-author
candidates and filling unused slots from general candidates; up to **600
authorized ANN segment candidates**, reserving up to **300** for an independently
author-scoped ANN candidate relation when a confirmed requested-author identity
exists, and filling unused slots with general ANN candidates. After deduping,
retain at most **200 distinct semantic documents** and at most **three
segments per document** in the initial candidate window. The unused pure Go
`SelectStructuredCandidates` and `SelectSemanticCandidates` enforce these
post-authorization window quotas on supplied ranked IDs, deduplicate repeated
segments, enforce initial per-document diversity, return unused capacity to
preferred candidates, and flag observed/upstream truncation. They do **not** prove that the
source SQL checked permissions before either quota, or that ANN returned enough
diverse accessible candidates; those require Phase 2–3 integration tests.
A relationship-to-user
criterion can qualify for the preferred-author pool only after its actual
permitted edge is verified, never from an unresolved name or class alone.
The preferred-author and general-alternative pools are **document-disjoint**
when an author intent is active: a general pool must exclude confirmed
preferred-author documents **inside its permission-scoped SQL candidate
relation, before ANN limiting**. Otherwise overlap can consume alternative
slots and hide strong other-author results. The pure selector defensively
excludes overlap by document ID but cannot recover alternatives that SQL already
limited out. Both subqueries must authorize documents/Persons **before** their
own ANN limit; do not take a global top-k and post-filter inaccessible or
nonpreferred rows.
Query plans and representative authorization-heavy fixtures still must verify
that these quotas do not hide strong alternatives; increase them under a new
version if necessary. Do not silently treat the first 600 segments as an
exhaustive corpus. The cap applies **after** authorization.
When any cap is hit, set `candidate_limited` even if the page is full; do not
return a misleading total or `has_more=false` based on a truncated ANN pool.
Provide an opaque, authenticated next cursor; no raw SQL offsets, document IDs
from inaccessible rows, snippets, or secrets in it. It binds the user, validated
query/interpretation fingerprint, score/profile versions and ordered candidate
window. Its encoding and lifetime are an implementation detail. Stable ties
must use the same ordering on every page. Recheck document and Person access
*before each cursor response* and suppress revoked fields; a cursor or saved
snapshot is never an access grant. If source revisions or ranking inputs change
so the ordering cannot be preserved, return a safe `search_revision_changed`
conflict asking for an explicit fresh search, rather than silently reranking
page 2 under a different query. A revoked document result simply vanishes and must not leak through a total,
cursor, stale snippet, or page count. If a **Person permission** changes for an
otherwise accessible document and its cached score, rank, or author tier used
that Person, do not show the old component or silently rerank under the same
cursor: invalidate the window with a generic 409 and require a fresh authorized
search. A fresh search can still show the document with Person evidence
`unknown`. The response need
not promise an exhaustive total under bounded candidate retrieval.

### Candidate-window and cursor policy (proposed)

Materialize a bounded, **user-owned**, short-lived ordered candidate window
on the server; store authorized document/revision references, score and reason
provenance, not snippets, presigned URLs, or Person names. An opaque random
cursor refers to that window and the next *consumed* position. Window IDs,
user IDs and candidate IDs must not be predictable or exposed as cursor
payload; sign/bind cursors to the authenticated user and the query, validated
interpretation, profile, score version and page-size fingerprint. The cursor
also has an expiry and cannot be replayed after an explicit refresh. Reopen
under a different account -> 400/403 without confirming the target exists;
expired window -> 409 `search_revision_changed` with an explicit rerun action.
Use a database-backed/otherwise multi-instance-safe window rather than local
API process memory; define cleanup/migration at the retrieval gate. See the
storage/privacy design below.

Proposed initial operational limits (not yet performance-validated): 15-minute
window TTL, at most five open windows per user (evict the oldest on a sixth
fresh search; evicted cursors expire with a generic restart response), 20 cards
per response, four additional passages and 400 Unicode code points per snippet. A window may
contain only the configured per-lane candidate budget; if it is exhausted,
`candidate_limited=true`, and `next_cursor=null` means **end of this bounded
window**, *not* that no other authorized results exist. It must not report a
fabricated total. The **sufficiency** of candidate and distinct-document/author-priority
budgets remains open until realistic authorization-filtered retrieval tests
establish an overfetch strategy; changing the initial constants requires a new
score/budget version. Do not promise page 2 if there are fewer
than `limit` *authorized, current* cards left. Consume skipped/revoked entries
before producing the next cursor so they cannot reappear or alter already-seen
positions. New grants are seen only on a fresh search; revocation is applied
immediately at the next read of the window. A revision change invalidating
ranking returns 409; it does not reuse old snippets, regenerate an unseen
window, or silently change page ordering. Avoid raw hit counts, timing-based
hidden-resource messages, and Person-name placeholders in cursor errors.

### Window/snapshot storage and privacy review (Phase 0 design; no migration yet)

At the Phase 3 migration, use separate user-owned window and ordered-item
records. The window stores random ID, `user_id`, creation/expiry, validated
interpretation/query fingerprint, score/calibration/taxonomy/relationship
versions, embedding profile, page size, lane statuses, and cap flags. Ordered
items store only the permitted document ID, ordinal, revision IDs, bounded
segment/page references, numeric component/reason **codes** needed for stable
pagination; **never** save snippets, object URLs, model raw output, credentials,
Person names or private aliases. If cached Person IDs/edge references are needed
for scoring, treat them as sensitive, minimize them, and never return a cached
reason without fresh access to *both* Person endpoints and the current edge.
Do not log full cursor/window/query fingerprints or candidate IDs.

Use a random, unguessable cursor secret (at least 256 bits) and store only a
hash/MAC; scope lookup to the authenticated `user_id` and bind the consumed
ordinal, fingerprint, score/profile versions and expiry. Another user's cursor,
a forged token, and a nonexistent window get the **same generic invalid-cursor
response** without an existence oracle. Only an authenticated owner of an
expired/invalidated window can receive the 409 restart response. A cursor is
not a grant. Recheck document and relevant Person permissions *inside the
transaction that reads the current snippets and metadata*, before serializing
each page; use one consistent database snapshot for evidence and permission
checks. A revocation committed after that read cannot retroactively retract an
already in-flight response, but every later read must observe it. No cursor
lookup can enumerate rows for another user.

Enforce five-window-per-user eviction atomically (serialize creation/eviction
per owner), delete window/items when an account is deleted, and purge expired
windows/items on a bounded schedule. Make retries and concurrent page fetches
idempotent at an ordinal: the same cursor cannot disclose a different order
because another request advanced an in-memory offset. A revision invalidation
must clear/expire the whole window or mark it unusable before another page
returns cached evidence. A migration must add ownership/expiry indexes and
cascade cleanup; merely mounting SQL init files will not migrate old volumes.

Phase 4 uses separate saved-query and bounded result-reference records:
owner ID, edited intent, original query, immutable snapshot creation/expiry,
versions, ordered IDs/revision refs/score reason codes, and partial/cap flags.
Reopen reauthorizes **before** any cached rank, score, Person field, snippet,
or page is returned. Deleting a saved search/account removes its snapshots;
expired snapshots retain the private query but return no cards. Use atomic
refresh to create a new snapshot while preserving user edits; never mutate the
old snapshot into a grant. Gate tests must cover concurrent revocation and
cursor reads, stolen cursor from a second user, forged token, expired window,
forced eviction, provider outage after page 1 (no inference), snapshot expiry,
partial Person revocation, and deletion cleanup. These are proposed storage
constraints, not claims of existing tables or API behavior.

## User-visible language and accessibility (draft)

No badge or icon is based solely on the percentage. Use text and an accessible
label, not color alone:

| Status | Suggested copy and restriction |
| --- | --- |
| `verified` | “Confirmed [author/type/exact emotion/date]” **only** when the cited current authorized association, classification, or date proves the requested criterion. |
| `near` | “Related topic” for an adjacent taxonomy mapping or “Near requested date” for a soft boundary; **never** ✓. |
| `unverified` | “Suggested interpretation; not confirmed by this document.” Do not show it as a matching Person or verified theme. |
| `unknown` | “Not recorded / not available to you.” Never imply a relationship or Person was checked and found absent. |
| `unavailable` | “This part of the search is temporarily unavailable.” Preserve any successful lane with a visible partial-results notice. |
| `not_matched` | “Does not match the requested [provable metadata]”; never claim an unconfirmed Person edge does not exist. |

At the page level say “Results may be incomplete” if a lane failed or a
candidate budget was reached; distinguish these causes in accessible details.
For saved results, say “Document changed; refresh to check again” on stale
evidence and “Saved results expired; refresh to search again” after the
snapshot TTL, without displaying any revoked content. Describe the percentage
as “relative match for this query,” **not** “X% likely correct.” Do not show a
page number, snippet, highlight, or passage percentage for a metadata-only hit.

## Result-level acceptance fixtures (to turn into tests)

| Fixture | Required response behavior |
| --- | --- |
| “Letters by Ada” with no topical text | A confirmed, permitted author may produce a metadata-only card; `best_passage=null`, `other_passages=[]`, `matching_page_ranges=[]`, no fabricated context component. |
| Two overlapping segments on the same passage, and a third on pages 2, 5, 20 | One merged best passage plus a bounded alternative, **not three score bonuses**; page union compresses only consecutive numbers, yielding `pp. 2, 5, 20`. If over 500 distinct matching pages, label coverage truncated. |
| Context in passage A and classification in disjoint passage B | Do not mix A's context and B's label into one inflated topical score. One passage determines the document's topical score; the other can be shown as an alternative with its own reasons. Duplicate matching segments must leave the score unchanged. |
| Repeated model-suggested synonyms for one requested emotion | Collapse to one active criterion/label; repeated proposals or matching chunks must not increase its possible or earned points. |
| Strong semantic match by another author vs a requested author with no topical match | The irrelevant author is not automatically preferred over the strong alternative; both may remain visible, with separately explained author tier and score. |
| Requested author's wife as a mention, document with two authors | Attribute a matching directed edge only to the actual permitted associated author. A mention association, author's identity, or Person permission alone cannot manufacture the edge. |
| Soft “before 1970” with 1969-12-31, 1970-01-01, 1971-01-01, and undated documents | 1969 is `verified`; 1970-01-01 and 1971-01-01 are `near` with strictly decreasing proximity credit, not ✓; undated is `unknown`, not a false positive or verified date. A hard bound excludes unprovable dates. |
| “Last year” on a server UTC reference date in 2026 | A future relative-date parser shows `after=2024`, `before=2026`, and its captured reference date; saved opens/page 2 do not shift the interval. “Last summer” without hemisphere/context stays unresolved. The current Phase 1 preview must not pretend to support either. |
| Top ANN neighbors belong to other users | Authorization is inside the candidate relation **before** its limit. No unauthorized ID, snippet, Person name, count, or page can enter a result or be used to suppress an accessible neighbor. |
| Structured lane succeeds, embedding provider fails | 200 with `structured: ok`, `semantic: failed`, only structured evidence, and a visible partial-results warning. If both applicable lanes fail, safe 503; metadata-only search has `semantic: not_applicable`. |
| Access revoked after page 1 or after saving a result | Subsequent cursor/open drops revoked documents and Person fields without a count or placeholder; stale authorized evidence may be labelled stale but cannot show its old snippet. A cursor from another user yields a generic error without existence confirmation. |
| Candidate budget reached before all accessible documents can be ranked | `candidate_limited=true`, no fabricated total; `next_cursor=null` can end the bounded window without claiming exhaustive search. |
| Cursor expires or classification changes between pages | A safe 409 requires explicit rerun; no silent interpretation, embedding, old snippet reuse or mid-stream rerank. |
| Classification or segmentation replaced since saving | Authorized snapshot entry is `stale`; unsupported old component proof, snippet, pages, and anchors are omitted until explicit refresh. No inference on open. |

These fixtures do not assert model performance or any implemented route. Numeric
score and candidate budgets are initial tested contracts, not measured
retrieval quality or proof of permission-filtered ANN coverage.

## Saved snapshot and failure semantics

A saved result stores an ordered, bounded reference snapshot (document IDs,
current revision/segment/page references, scores, component reason codes, and
version provenance), not raw provider output, pre-signed URLs, or cached Person
names. Opening it does not infer, embed, or rerank. Fetch permitted current
metadata, snippets, and Person fields from the database only *after* checking
current document and Person permissions. Drop revoked documents and related
fields entirely. If **Person** permission was lost and the saved card's old
score/tier/order depended on that Person, suppress the **entire card** rather
than leaving its old rank as an identity side channel; a fresh search can
show the permitted document with unknown Person evidence. If a
normalization/segmentation/classification/embedding
revision or page anchor no longer matches, mark the **authorized** result stale,
omit unsupported evidence, and offer explicit refresh; never display an old
snippet or claim the old score remains a current verified match. An unavailable
lane on fresh search is visibly partial. A snapshot is historical provenance,
not a way to silently repair or enlarge current search coverage.

**Proposed retention policy:** the saved query/edited interpretation persists
until its owner deletes it or their account is deleted; the bounded **result
snapshot** expires 90 days after its last explicit search/refresh. Expiry does
not invoke a worker, silently rerun search, or erase the saved query: show
`results_expired` with an explicit Refresh action and no cached card contents.
At most the first 200 ordered documents and their bounded evidence references
may be saved (never claim an exhaustive archive total). Record the original
candidate-limited/partial-lane flags and the exact taxonomy, relationship,
scoring, embedding and current-revision versions. Refresh creates a new
immutable snapshot, preserving prior user edits to the saved interpretation;
it must not overwrite user-owned text or silently re-interpret. Delete a saved
query/account and its snapshots together; purge expired result references on a
bounded schedule. These limits and retention length need storage/privacy
review before migration; saved snapshots are not the short-lived cursor
window and **neither** grants access after revocation.

Phase 0 review approves these **initial, versioned design choices**: response
shape, safe error/cursor behavior, 15-minute window/90-day snapshot retention,
200-document bounded snapshots, synthetic score weights/floor and disjoint
candidate quotas. They are not empirically calibrated ranking or ANN
guarantees. A real profile-specific cosine policy, SQL authorization/coverage,
window/snapshot migrations, concurrency and revocation tests, and
representative-query tuning remain later gates. Do not advertise this contract
as an implemented API or enable Discovery search until those authorization
and quality gates pass.
