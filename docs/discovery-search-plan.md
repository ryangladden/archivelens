# Discovery search: planned contract and implementation checklist

**Status: design only.** No Discovery tab, natural-language parser, structured
retrieval, result fusion, or saved searches are implemented. The existing exact,
optional fuzzy, and semantic modes at `POST /api/v1/search` remain independent and
unchanged. This document is the canonical product and delivery plan for Discovery;
[search design](search-design.md) documents existing retrieval. The example prompt
in [query-prompt.md](query-prompt.md) is an outdated draft, **not** an executable
schema: it contains unsupported document types and obsolete taxonomy labels.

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
Relationship classes (e.g. `family member`, `relative`) require explicit,
versioned sets of currently supported relationship values, not arbitrary model
expansions. “Confused” need not be a stored emotion label; an adjacent mapping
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

Interpret `before`, `after`, `between`, and year-only bounds explicitly, with an
inclusive/exclusive rule defined in the validated interpretation. In Discovery,
“before 1970” is a **soft preference** by default: earlier documents satisfy it;
1970 or 1971 may still appear with decreasing proximity, visibly marked **near**,
not ✓. Undated documents say **date unknown**. The UI allows an explicit **Only
before 1970** hard filter. Do not invent missing dates or treat a year-only
document date as a day-specific date. Other explicit metadata filters may be made
hard by the user; the UI must show which are preferences versus requirements.

## Retrieval, location, and scoring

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
searches need no topical floor. Define and tune the exception with a versioned,
tested relevance floor rather than inventing a numerical threshold here. Unresolved or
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

## Delivery plan (complete each gate before the next)

- [ ] **0. Contracts and examples.** Specify validated interpretation and result
  schemas, role/direction semantics, relationship classes, soft/hard date
  semantics, candidate limits, score version/components, saved snapshot
  invalidation, failure behavior, and user-visible language. Reconcile
  [query-prompt.md](query-prompt.md) with live taxonomies, document types, and
  Person relationship values. Write acceptance fixtures for author vs mention,
  relative/absolute dates, ambiguous aliases, and cross-page segments.
- [ ] **1. Query worker and Go boundary.** Add schema-constrained parser/decision
  operation with bounded input/output, versioned model provenance, timeouts, and
  safe error logging. Add Go validation and user-scoped Person resolution; never
  return guessed IDs. Test malformed output, conflicting relationships, stale
  taxonomy labels, prompt injection, unresolved names, and provider failures.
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
  and performance under bounded candidate counts. Update API/data-model/
  frontend/search docs to implemented status **only after** the routes, tests,
  migrations, and browser checks land. Do not remove the existing exact or
  semantic search modes.

**Definition of done:** a user can submit and correct a Discovery query, see
accessible document-level results with explainable scores and clickable matching
chunks/pages, save and reopen the same snapshot without inference, refresh on
request, and never retrieve revoked or unconfirmed identity evidence; all gates
above are checked with corresponding tests. No item on this checklist is yet
claimed implemented.
