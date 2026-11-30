# Historical Discovery search plan (deferred general path)

**Status: design history, not the current confirmed-query specification.** The gated `/api/v1/discovery/query` and assisted proposals are implemented separately; see [query v1](discovery-query-v1-spec.md), [assisted entry](discovery-assisted-criteria-alpha-spec.md) and [current status](current-status-roadmap.md). This older automatic/cursor plan describes deferred `/api/v1/discovery/search` behavior. Its dated deployment and model-status paragraphs below are historical snapshots, not current rollout instructions.

**Current cost-control direction:** the default-off-in-code, authenticated exact-label taxonomy OR search and ticket-only checked continuation are committed locally. Migration 000038, separate keys, cleanup and the taxonomy gate are in place **only in the development pilot**; the reported API-only rebuild included `eaab0dd`. The owner reports a useful lead opening its cited source in a real browser. The larger contract and chronological checklist below remain a future product target, **not** authorization for general `/api/v1/discovery/search`, interpretation completeness, another environment or production release. Stop cursor infrastructure work; no natural-language story discovery, semantic percentages, Person/ANN cursors, saved searches, narratives, Collections, new weights or further relationship/date breadth is implied.

The authenticated worker endpoint `POST /v1/discovery/interpret` defaults to
schema-constrained OpenAI extraction plus hosted Jev content decisions (an
explicit Ollama-only pair is also available). The Go API has an
authorization-scoped validation/Person-resolution service
and worker client. An **interpretation-only** `POST /api/v1/discovery/interpret`
preview is wired behind `DISCOVERY_INTERPRET_PREVIEW=false` by default; it is
not a search endpoint and does not retrieve evidence. The development API/web
preview was explicitly enabled for experimental review after the UI build;
default configuration remains disabled. Go recognizes exact supported
relationship terms with explicit direction and expands `relative`, `relatives`,
`family`, and `family member(s)` into **one identical**, versioned family class.
The **development-deployed** v8 interpreter receives the complete public relationship
vocabulary directly from Go, quotes original phrases and may propose a
separate canonical mapping. Go checks mapping values against its own versioned
normalization (v3), including narrowly approved `grandpa` → `grandfather` and
`grandma` → `grandmother` spellings. An unfamiliar quoted relationship may
carry a canonical, role-anchored **model proposal**, explicitly marked
`proposed` and unresolved; it cannot silently become a verified search filter
or a Person identity. The internal Phase 2 to-user readers now use an explicit,
private user-to-Person relationship selection first and a permitted, directed
self-Person edge only when no direct selection exists for that Person. Direct
selections remain distinct evidence (`to_user_direct`), not fabricated
Person-to-Person edges. Changes/revocations are rechecked on later reads.
An **internal Phase 3 planning diagnostic** now expands a freshly parsed,
role-anchored author/mention name against each currently permitted Person's
complete first name, last name, full name, and only the searching user's exact
private alias. It ORs all permitted People within the role; an exact to-user
relationship can scope the same Person, while to-author remains document-
dependent. Direct private relationship labels take precedence over self edges.
Each independently bounded Person read reports the 65th match instead of
claiming that the first 64 were all People; later reads recheck detected
permission/alias/relationship changes. Model-only mappings, semantic wording,
unsupported media and unresolved time remain explicit unserved intent.
A separate **internal Phase 3 segment ANN source** accepts only a finite,
nonzero worker query embedding with an exact supported cosine profile (provider,
model, model version, configuration, dimensions, cosine metric, and the exact
operator-managed embedding-space ID). It filters currently permitted, uploaded
visual documents, current transcription
→ normalization → segmentation, active succeeded embedding runs, matching
segment content hashes, and explicit hard dates **before** its HNSW candidate
limit. It returns at most 256 current segment references with raw cosine,
never snippets, calibrated relevance, or a claim of complete recall; overflow
is explicit. The semantic handoff sends only residual query wording to the
authenticated worker, not archive documents or private Person candidates.
An additional pure internal candidate-fusion helper reserves independent
structured/ANN document quotas, collapses the same document across lanes, and
marks per-document passage and per-lane truncation or degradation. This only
shapes IDs and raw segment references; it does **not** prove passage overlap,
refresh permissions, rank hits, or deliver results. A separate internal handoff
reloads all selected authorized documents, rereads active ANN embeddings/profile
and segment hashes for selected references, then repeats document/Person/edge
snapshot checks; observed revocation or revision changes fail closed. Private
aliases, classification evidence, citations and the eventual HTTP response
still need their own rechecks; these sequential reads are **not atomic**.
An additional internal current-span reader verifies ordered first/last span
ordinals against the latest permitted transcription and segmentation for each
selected segment. It fails closed on changed/missing references. Candidate-only
passage grouping uses pairwise ≥80% overlap of the shorter window within one
document and segmentation run, avoiding transitive chain collapse and never
pooling distinct segments' classifications or semantic scores. It is a display
deduplication hint, not ranked or response-authorized evidence. An internal
best-segment handoff now checks the structured classification window against
fusion and overlap groups, preferring exact verified categories over adjacent
support and leaving uncalibrated ANN evidence as a semantic candidate. It
selects one segment per document. A second internal topical-only ordering
places verified exact support before adjacent and uncalibrated semantic
candidates, with Go-owned reason codes and explicit failure/cap states;
ties retain checked candidate order. Existing validated structured Person-role
explanations now break comparable topical ties; a verified author is preferred
only with an exact topical match or a metadata-only query. Extra permitted
People break ties rather than adding points, and ANN-only documents cannot
borrow unchecked author/mention evidence. This remains an internal diagnostic,
not final date/semantic ordering or a calibrated score. A further internal
handoff reuses Phase 2's permission/revision/alias/classification/citation
rechecks for chosen classified segments. An independently bounded ANN-only
excerpt reader checks current document permission, exact embedding profile,
active segment hash, hard date and actual span-linked pages before showing an
ANN best passage; the handoff rereads it and rechecks earlier classified
coverage. Without a configured ANN reader, that excerpt stays explicitly
unavailable; metadata-only candidates have no invented passage. These later
internal increments were not deployed by the earlier development API build.
A narrow internal automatic taxonomy/residual-semantic runner now wires a
validated plan into both bounded lanes, checked fusion, span grouping and
best excerpts with one reused query embedding. It refuses People, types, dates,
limited Person scopes and all other unserved clauses instead of silently
searching a weaker interpretation. Lane failures and approximate/capped ANN
status remain explicit. This is **not** a complete automatic query shape,
model-quality finding, HTTP response grant or public search. These committed
Go increments through `a7d0ca0` were subsequently pushed and rebuilt in the
development API alone after checking zero active/pending jobs and migrations
000031–000033. The worker, web and backing services were not recreated.
Readiness and `/discovery` returned 200, unauthenticated review returned 401,
and `POST /api/v1/discovery/search` remained 404. A subsequent internal increment adds validated one/two-type letter/journal OR to that runner:
it connects permission-scoped metadata candidates, retains independent metadata
and taxonomy source failures, and labels current document-level type evidence
(including different-type ANN results) without inventing a passage. PostgreSQL
fixtures exercise mixed and type-only searches. A further internal increment serves a single author or mentioned role with at most twelve
currently permitted name/private-alias or to-user relationship alternatives.
A subsequent increment composes one author **and** one
mentioned role with independently bounded OR alternatives (up to twelve each),
including private aliases. A further committed increment serves several
ordered mentioned clauses within twelve total selections, retaining each
clause's own name/relationship, checked positional statuses, and an explicit
selection-to-clause map. A subsequent increment permits one
Person in distinct, separately rechecked automatic clauses (including an exact
name and the user's private alias) without additive Person credit; exact
repeated selections and reviewed duplicate IDs remain invalid. ANN-only People
stay not checked and metadata failure stays unavailable. Each complete Person
scope is rechecked on both sides of retrieval. Larger or empty scopes,
named dependent clauses needing more than 24 complete author × named mention
pair sources, loosely tied name/relationship phrases, other mixed or more than
two dependent clauses, unquoted dates and unconfirmed strict dates still fail instead of silently using a subset. Internal
increments serve one unnamed, explicitly role-cued “mentioning the author's …”
clause using only current permitted directed same-document author→mention edges,
never a preselected Person or a reverse edge. One named clause may instead bind
all permitted exact-name/private-alias alternatives when the query explicitly
apposes the quoted name and author relationship; revoked names/aliases abort a
stale plan, and each Person needs their own document-specific edge. An additional
internal increment composes that named clause with one complete permitted
selected-author scope. The next internal increment serves plural author and
named mention alternatives through up to 24 independently permission-bounded
pair sources, checking each same-document directed edge and failing before
retrieval if the full cross-product exceeds the source bound. A further as-yet-
undeployed internal increment keeps a first unnamed author-relative clause and
one later independently named mentioned clause separate, with checked positional
status and full alias rechecks; it does not serve a second dependent clause or
mix this shape with a selected author. Another as-yet-undeployed internal
increment keeps two distinct, independently role-cued **unnamed** author-relative
clauses as separate positional checks and rejects duplicate or unanchored clauses;
it does not run a selected-author cross-product for them. A further internal
handoff snapshots the API-owned attempted criteria and all permitted selected
Person alternatives with independent source-failure status, shared structured
window cap and ANN cap/approximation status only
after a successful bounded window; it is neither verified overall criterion
coverage nor permission to disclose private fields. An undeployed internal
increment now accepts only quoted soft absolute date bounds alongside another
served criterion and checks current document date intervals on bounded
structured/ANN results; it never applies soft SQL exclusion, claims an
in-range absence or enables the five-calendar-year fallback. Another internal
ordering increment uses those current date checks only to prefer in-range over
near/unknown among otherwise comparable topical/role/type candidates; an exact
topic still wins over a date preference. A further internal handoff runs **explicitly cued hard absolute bounds** before each candidate-source limit, including hard date-only search; it admits only date-eligible checked documents, gives no fallback, and refuses ambiguous or unconfirmed strict bounds. Ambiguous and relative dates and soft date-only search remain unserved. Sequential rechecks are not an
atomic response-time grant. A separately gated development
plan-diagnostic route and `/discovery` panel now display a fresh API-owned
interpretation, current permission-scoped Person possibilities, and explicit
unserved/cap indicators. Both operator flags default off. It sends only query
text and public vocabulary to model providers, reads no archive documents, and
always says `criterion_coverage: "unverified"`, `search_ready: false`, and
`document_retrieval_ran: false`; it is not the internal retrieval runner or a
public search response grant. A subsequent correction displays an
unambiguous, permission-rechecked explicit self designation only as a
review-required author proposal; “about me” does not become authorship.
The development API and web were rebuilt through
`f20d80a` with both flags enabled after checking zero active/pending jobs and
migrations 000031–000033; the worker and backing services were not recreated.
Readiness and `/discovery` returned 200, an anonymous plan request returned
401, and `POST /api/v1/discovery/search` remained 404. The development API and
web were subsequently rebuilt through `1bacdff`, including the rechecked
self-designation diagnostic correction, after zero active/pending jobs and
migration checks; readiness and `/discovery` returned 200, anonymous plan
requests returned 401, and the search route remained 404. No authenticated
model-call smoke test or release claim follows from these checks. Internal author-relative increments through `bf09538` were pushed and the development API only was rebuilt after checking zero queued/active jobs and migrations 000031–000033; web, worker and backing services were not recreated. API readiness and `/discovery` returned 200, anonymous diagnostics returned 401, and the search route remained 404. Both local diagnostic flags remained on; no authenticated provider-call smoke test was run. The sources still need current authorized **ranking** of document results,
classification/citation rechecks, profile-specific calibration, stable
pagination, response/cursor rechecks and the agreed five-calendar-year soft-date
fallback. These diagnostics are **not**
a search grant or response-time authorization. No general natural-language Discovery search route or response grant for these review-only diagnostics exists; the separate exact-label taxonomy pilot has its own checked HTTP path.
This interpretation alone never confirms a Person or a relationship. The
[Phase 0 search-result contract](discovery-result-contract.md) now proposes a
response/evidence shape, partial-failure semantics, draft request/cursor
lifecycle, and snapshot retention/expiry policy. An unused pure-Go
`discovery-score-v2` implementation now fixes initial numeric weights, topical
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
query prompt with deployed labels and safe role/date semantics. An experimental
standalone `/discovery` interpretation-and-review page is available only when
the opt-in API preview is enabled; it cannot search or show results. The planned
Collections → Discovery search tab, structured retrieval, result fusion, and
saved searches are not implemented.
The existing exact, optional fuzzy, and semantic modes at `POST /api/v1/search`
remain independent and unchanged. This document is the canonical product and phase-gate plan for Discovery;
[the focused execution checklist](discovery-execution-plan.md) tracks the
remaining vertical implementation sequence without changing these gates.
[Search design](search-design.md) documents existing retrieval. The example prompt
in [query-prompt.md](query-prompt.md) is an outdated draft, **not** an executable
schema: it contains unsupported document types and obsolete taxonomy labels.

## Phase 1 interpretation-only preview contract

When explicitly enabled by an operator, `POST /api/v1/discovery/interpret` requires
a valid session and completed password reset. It accepts only
`{"query":"..."}` (1–200 Unicode code points after trimming; request body at
most 1024 bytes). Go rejects duplicate, differently cased, unknown, or
non-string JSON fields before contacting the worker. It is **not** a search: no document, segment, relationship
edge, or permission-filtered retrieval result is returned. The response contains
`interpretation_version`, deployed emotion/theme taxonomy versions, focused
LLM and decision-model provider/name/version provenance (not invented digests), and the bounded `interpretation` (`author`, `mentioned`,
`emotions`, `themes`, `document_types`, `date`, `semantic_query`, plus quoted
`unsupported_medium_phrases`, `unresolved_time_phrases`, and an optional
`self_authorship_phrase` for clarification only). Go adds
`relationship_normalization_version`, `relationship_class_version`,
`taxonomy_mapping_version`,
`author_match` and role-aligned `mention_matches` (`absent`, `unresolved`,
`ambiguous`, `resolved` with `person_id` **only** for one currently accessible
Person), plus `author_relationships` and role-aligned
`mention_relationships`. Each relationship retains its raw phrase and status
(`exact`, `class`, `direction_conflict`, `unresolved`); exact values and class
options use only the versioned, deployed Go vocabulary. Go also returns
`clarification_required` and bounded, Go-owned `clarifications[].code` for
unresolved/ambiguous Person or relationship candidates, quoted model-proposed
unsupported media, time or self-authorship phrases, and unsafe model-proposed
date/type/taxonomy criteria. **Separately**, every Phase 1 response carries
`criterion_coverage: "unverified"` and `search_ready: false`, including responses
with zero clarifications: validation of proposed fields cannot prove the worker
did not omit a requested criterion. The Go-owned `discovery-review-v1`
`review_checklist` always lists author, mentioned people, document type,
date/time, medium, emotion, theme, and semantic context as either
`proposal_present` or `no_proposal`, **after** Go discards invalid proposed
filters. `no_proposal` does not mean the user did not request it, and
`proposal_present` does not mean verified intent. The checklist is a bounded
review aid, not an automatic completeness verdict or an edit/save API. These
fields are not a future search grant that a client can flip; search authorization
must have its own reviewed contract.
An unsupported-media hint blocks author-ID lookup;
an unresolved-time hint suppresses any date filter until review. Go captures one
UTC `reference_date` per interpretation and passes it to the worker prompt;
for an exact quoted `last year` or `last month` it separately offers bounded,
Go-derived `resolved_time_suggestions` with the human-readable calendar period
and strict date bounds. For example, at `2026-11-06` UTC these are `2025`
and `2026-10`. They are **proposals**, not applied date filters. The same
operator preview gate also protects `POST /api/v1/discovery/review-date`, an
authenticated, password-reset-protected, **stateless** accept/reject action
for the exact quoted `last year` or `last month` phrase. It re-derives bounds
in Go, rejects client-supplied dates/Person IDs, and returns a selected date
only as a review artifact (`search_ready: false`). The original UTC date must
still equal the current UTC date; a midnight rollover returns a safe 409 and
requires a fresh interpretation rather than silently changing the period.
A separate gated `POST /api/v1/discovery/review-date-bounds` accepts an
**explicit user edit** to exclusive `before` and/or `after` calendar bounds
(`YYYY` or `YYYY-MM-DD`) with an explicit `hard: true/false` choice. Both
string fields must be supplied, using `""` to clear a bound; empty, invalid,
ambiguous, or impossible ranges fail. It does not infer bounds from model
proposals or free-form calendar phrases. Its `selected_date` is a stateless
review artifact, **not** an applied filter or a claim about document dates;
no search becomes ready. The gated `POST /api/v1/discovery/review-criteria` separately accepts an
explicit authenticated user edit of only `document_types` (`letter`/`journal`)
and bounded residual `semantic_query` for the same current UTC reference date.
It requires `confirm_user_edit: true` and at least one remaining criterion;
there are no Person IDs, date bounds, model provenance or taxonomy labels in
this input. Its `origin: "user_edit"` response is stateless, remains
`criterion_coverage: "unverified"` and `search_ready: false`, and never calls
a provider or Person resolver. A third gated, stateless
`POST /api/v1/discovery/review-person` accepts an **explicit user selection**
of one canonical UUID and name for only an author or mentioned role. Go checks
that this *specific name and ID* are currently permitted together for this
user, including their private aliases; the two-row ambiguity limit on model
preview candidates cannot prevent choosing a third permitted Person. Hidden,
revoked and other users' aliases produce the same safe invalid-review error;
infrastructure failures are not disguised as missing identities. No
relationship edge, document evidence, search permission or model provenance
is inferred. The user edit is not required to appear as a role/name cue in
the original query, unlike an untrusted worker proposal. The gated
`POST /api/v1/discovery/review-taxonomy` lets a user explicitly choose one
currently deployed `emotions-v2` or `themes-v3` label and an interpretation
`exact`/`adjacent` mapping for a bounded requested term. Go rechecks the
label's **correct** deployed catalog; it accepts no provider score, reason,
Person ID or document evidence. A user-selected `exact` *intent* is not an
exact classification in any document. All review actions require the current
UTC reference date, supply no durable confirmation, and return
`search_ready: false`. The guarded `POST /api/v1/discovery/review-relationship`
accepts one explicit author/mentioned role, `to_user`/`to_author` direction,
and supported relationship term. Go derives the versioned exact value or
broad family class itself, rejects unsupported terms and direction conflicts,
and cannot express the author's relationship to themselves. It accepts no
Person IDs, stored edges, client-normalized values or evidence. This is
**requested relationship intent**, not a claim that either selected Person is
related to the user or author; any future search must join only current,
authorized persisted edges after the whole interpretation is reviewed. The
same gate protects `POST /api/v1/discovery/review-medium`: an authenticated
reviewer marks an **exact phrase in the original query** as an
`unsupported_medium` request or `topic_only`. The former stays
`blocked_unsupported`; the latter is merely `user_says_topic_only`, **not**
a semantic filter, a deleted worker warning, or permission to search that
medium. Both are stateless and not search-ready. Neither decision lets a
client declare that audio, interviews or another medium is supported. The
`POST /api/v1/discovery/assemble-review` contract accepts a single
user-authored inventory of **all eight** criterion categories, each explicitly
`selected`, `not_requested`, or `needs_review`, together with the actual
user-edited values. An edit cannot coexist with `not_requested` or
`needs_review`, nor can `selected` omit its value. All-eight `not_requested`
without a selected or unresolved criterion is invalid. Unsupported medium requests
must stay `needs_review`; medium `topic_only` does not add semantic context.
Go rechecks current Person name/ID permission, deployed taxonomy labels,
relationship directions, calendar bounds and the frozen current UTC day.
Version `discovery-review-assembly-v3` permits explicit relationship-only
author/mention intent with **both name and ID absent**; it never fabricates a
Person to satisfy that request. A partially supplied name or ID is invalid.
It also permits a *mutually exclusive* quoted `last year`/`last month` date
selection with no client-supplied bounds or hardness: Go re-derives a
review-display period from the frozen UTC date on both save and reopen.
Ambiguous phrases remain unselected and this display is never a filter.
`needs_review` is reported explicitly; even with every category answered,
`criterion_coverage` stays `unverified` and `search_ready` stays false.
The assembly itself is stateless, but private drafts can now be persisted via
`POST /api/v1/discovery/reviews` and reopened or deleted with
`GET`/`DELETE /api/v1/discovery/reviews/:id`. A bounded, owner-scoped
`GET /api/v1/discovery/reviews` lists only opaque draft IDs and timestamps,
with a canonical keyset cursor; it never selects or returns the stored query,
Person names, or IDs. Draft creation validates the
whole assembly and checks every Person name/ID against current permission;
opening scopes the ID to the current user and **revalidates the untrusted
stored JSON, current taxonomy, and current Person/alias permission before
returning private input**. Revocation or an incompatible draft yields a safe
409 without the stored query or identities. An old draft reuses its frozen
UTC reference date, not the day of opening; a *new* save still requires the
current day. Delete works even after revocation. No document, relationship
edge, result, embedding or model output is stored in a draft. Drafts are
user-owned, not saved searches, confirmation that someone clicked each
checkbox, or permission to retrieve; all remain non-search-ready. The
migration `000031_discovery_review_drafts` was applied and schema-verified on
the existing development database; this did **not** enable the preview, apply
it to any other environment, or authorize deployment.
The preview does not infer the user's local timezone; unrecognized seasons or
conflicting relative phrases continue to require review. Go no longer
scans query keywords to infer omitted author, mention, media, type, theme,
relative-date, or self-authorship intent. For the **model-proposed preview**, Go resolves a name only if its exact
phrase occurs at a Unicode word boundary **and an explicit matching
author/mention cue** in the user's query; a model-invented or role-swapped
name never triggers a Person lookup. The deliberately narrow cue list can leave legitimate names unresolved
for reviewer correction. Relationship terms require both a quoted phrase and
an explicit matching direction (“my …” versus “author's …”) before Go
normalizes them; the broad author-as-family-member/relative cue is also
recognized. Model-translated colloquialisms and role-swapped relations stay
unresolved. For a model-proposed self author, Go never resolves the word
“self” as a relationship or searches names: it offers the user's explicitly
selected, currently accessible self Person **only** when the query also has a
conservative Go-owned first-person author cue and no conflicting author or
unsupported-medium proposal. Otherwise it retains `self_identity_unavailable`.
The reviewer must explicitly choose that Person; opening a saved draft
rechecks permissions. One exact, role-cued “from/by my wife” or “mentioning my wife”
relationship can likewise offer a *unique* accessible Person from a confirmed,
directed edge from the user's currently accessible self Person. Multiple matches
stay ambiguous; conflicting names, classes, unquoted roles and unconfirmed edges
never become identities. The reviewer must choose the offered Person. A draft
remains user-owned intent, not evidence of a lasting relationship or document
match; future search must independently recheck live edges and document access.
It suppresses a model-proposed absolute date without the same
explicit before/after direction and literal value in the query, or if the
worker omits an explicit directed bound (`date_requires_clarification`). A
relative or decade expression receives `unresolved_time_requires_review`
only when the worker supplies an exact quoted phrase; Go does not infer one
from keywords. The warning is not a date filter. Only the narrow, versioned
Go calendar resolver may suggest `last year`/`last month` intervals using
the captured UTC date. UTC is the Phase 1 calendar convention; no user-local
timezone behavior is planned here. Ambiguous seasons, decades, and
confirmation before applying suggested bounds require a later reviewed,
durable search contract. The user-edit date-bounds review above supplies no
persisted confirmation or retrieval permission.
A model-proposed hard date filter without a **date-scoped** user cue becomes
soft with `hard_date_requires_confirmation`. A user-requested hard date the
worker left soft is also flagged rather than silently upgraded.
Inferred year/decade bounds need a later versioned calendar parser. Go still
drops a worker-proposed type or taxonomy term whose requested phrase is absent
from the query (`unanchored_document_type` / `unanchored_taxonomy_term`), but
no longer scans for omitted literal document types. This does not establish
that a remaining suggested taxonomy mapping is correct. A worker's `exact` synonym mapping
without an explicitly versioned Go rule is downgraded to `adjacent` with
`taxonomy_mapping_requires_review` (the v3 map permits literal label identity,
`politics` → `political_civic_life`, `moving` → `moving_relocation`, and the
explicit phrase “loved one’s passing” → `bereavement`, not `upset` → `angry`
or grief without a death cue). Go no longer supplies keyword-based omission
warnings for explicit bereavement, politics, author or mention cues; worker
quality and user review must handle omissions. Even an approved mapping is not
verified document evidence. **No clarification** is not permission to search:
future retrieval must independently revalidate the original query, edits,
identities, unsupported media/date intent, and access. Neither a relationship term nor a
model-suggested name confirms a database edge.

Errors use the normal request-ID envelope: 400 for invalid input, 401 for no
session, 403 for required password reset, 502
`invalid_discovery_interpretation` for untrusted/invalid worker output, 503
`discovery_interpretation_unavailable` for provider/worker failure, and 500 for
unexpected database failure. Never echo the query, model response, credential,
or dependency error in a failure or operational log. Unknown identities and
relationships remain visible for user correction, never guessed into filters.
The preview remains disabled by default. The development API/web were
explicitly deployed with the **experimental, review-only** preview enabled;
unauthenticated status/taxonomy requests returned 401, and the web page served.
An initial synthetic worker smoke exposed a stale worker image rejecting
`reference_date` (422); after checking that no jobs were running or accepted,
the Python worker was rebuilt and became healthy. A repeat synthetic,
authenticated worker request returned 200 with v7 OpenAI/Jev provenance.
The opted-in development flag is recorded only in ignored local `.env` and
`deploy/.env` files so subsequent local Compose rebuilds do not silently
turn the review page off; the committed example remains disabled by default.
The subsequent explicit-self/one-hop relationship candidate changes and compact
review form were deployed to the development API/web after confirming migration
000032 and zero active jobs. The worker was not restarted. Unauthenticated
Discovery status/interpret/review routes returned 401; the web Discovery page
served 200. A signed-in browser walkthrough of this update remains for the
reviewer; this smoke does not establish model quality or search authorization.
This smoke is **not** a representative accuracy evaluation, and deployment is
not Phase 1 accuracy approval or permission to enable Discovery search.
After commit `3862e4c`, the development API, Python worker and web were
rebuilt/recreated together with zero accepted/running/dispatching attempts;
PostgreSQL, Valkey and RustFS were not restarted. Go tests (including temporary
PostgreSQL fixtures), web checks, and Python Discovery worker tests in the
built image passed. Readiness and `/discovery` returned 200, unauthenticated
review returned 401, and `/api/v1/discovery/search` remained 404. No live v8
model-quality finding or public Discovery result route is implied.
The committed internal Go Phase 3 work through `3862da4` was later rebuilt
in the development **API alone** after verifying no accepted/running or
queued/dispatching jobs and confirming migrations 000031–000033. The worker,
web, PostgreSQL, Valkey and RustFS were not recreated. API readiness and the
web `/discovery` page returned 200; unauthenticated review returned 401;
`POST /api/v1/discovery/search` remained 404. This deployment does not
establish end-to-end search, calibration, provider accuracy or a public grant.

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
all fields against the *deployed*, versioned `emotions-v2` and `themes-v3`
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
`discovery-score-v2` floor is 25% of active topical support **from one passage**;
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
end-to-end authorization tests, and release gates pass. The user has accepted
Phase 1 preview usability and requested Phase 2 implementation; this is not an
independently adjudicated model-quality finding. The representative v7 corpus
and preapproved accuracy thresholds are still missing, so no document-search
release is authorized by that acceptance alone.

- [x] **0. Contracts and examples (reviewed initial design).** Interpretation preview,
  relationship classes/direction, strict date-bound meaning, and safe failure
  codes are specified below. The [reviewed initial search-result design](discovery-result-contract.md)
  defines evidence fields, soft/hard date treatment, component/status meanings,
  permission-safe failure and cursor semantics, draft cursor/window TTL,
  bounded saved-snapshot retention and invalidation. The unused pure-Go
  `discovery-score-v2` fixes an initial numeric component table, 25% topical
  floor, date proximity curve, bounded candidate/author-quota selection,
  deterministic ordering, strict partial-date checks, bounded page coverage, structural
  result-card checks, and a bounded/strict future request parser; synthetic
  invariant tests pass. The reviewed design covers the proposed result shape,
  initial weights/budgets/floor,
  calibration-policy mechanism (**no actual profiles approved**), cursor expiry,
  retention and revocation semantics. Pure Go shape checks now also require
  declared passage lanes, compatible run references, document-bound navigation,
  and honest per-passage page truncation; the unused score comparator puts
  coherent topical strength before both-role coverage and numeric score, with
  independently verified extra distinct People only breaking ties. Neither
  helper authorizes a document or supplies calibrated ranking. Fixed a
  quota-overlap issue: preferred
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
  bounds, duplicate/nested worker JSON keys, and worker response size and
  resolves *exact* names/private aliases
  only through user-scoped Person permissions; ambiguity remains unresolved.
  Preview-level PostgreSQL tests recheck both permission and private-alias
  revocation on a subsequent request; this is not document retrieval authorization.
  The v7 worker can propose only one author; the review-only browser now makes
  this limitation explicit and lets the reviewer manually add extra selected
  authors. Review assembly rejects repeated canonical relationship terms or
  indistinguishable relationship-only alternatives within the same role,
  while preserving different directions and selections. None of this infers
  an omitted author from a query or establishes document evidence.
  Go also distinguishes exact supported relationship terms, unresolved phrases,
  direction conflicts, and the versioned broad family class without turning any
  of them into Person IDs. Names must occur in the user's query before a Person
  lookup with a matching author/mention cue, and speaker/self-author cues
  cannot resolve an author ID. The preview
  now carries worker-quoted unsupported media, unresolved time and
  self-authorship clarification hints. Go may offer an explicitly designated
self Person as a review-only author candidate after checking the query's
first-person author cue and current Person permission; no relationship called
`self` is created and the reviewer must choose the candidate. Go validates each quoted phrase against
  the original query, blocks unsupported-media/self author-ID resolution and
  unresolved-time date filters, and continues to check explicit date-bound
  provenance and hard-date exclusions. Unrequested document types and taxonomy
  terms are dropped with clarification; Go does **not** infer missing cues
  from query keywords. The preview can still omit a user criterion; its
  `discovery-review-v1` checklist exposes every category for review but cannot
  detect omissions automatically. A future search must not treat no
  clarifications or a proposed checklist item as a readiness grant.
  Unreviewed model `exact` taxonomy synonyms become flagged `adjacent`
  suggestions, not verified matches. The [Phase 1 evaluation protocol](discovery-phase1-evaluation-protocol.md)
  defines the remaining model-quality gate; a [small live-model probe](discovery-phase1-model-evaluation.md)
  measured schema validity and interpretation errors for Qwen 9B/4B and Gemma
  12B against Phase 0 examples; **none passed** the Phase 1 accuracy gate.
  The authenticated, password-reset-protected
  interpretation-only preview route is feature-gated off by default and returns
  validated interpretation plus user-scoped identity statuses, never documents
  or relationship edges. Its contract remains subject to gate 0. The worker
  defaults to hosted OpenAI `gpt-6-luna` for people/date/type plus hosted Jev
  `jev-latest` for a Python-only content-intent gate and bounded taxonomy
  decisions. Go validates provider pairs, model names and truthful versions:
  OpenAI has no immutable digest here, while Jev reports its serving version
  per request. The explicit local Ollama pair still requires model digests.
  Missing credentials fail closed; query text is sent to both hosted services,
  not archive documents or permission-scoped Person candidates. Decision
  scores are suggestions, not calibrated probabilities or document evidence. The broad family class is versioned
  and has identical membership for “relative” and “family member.” Complete
  broader public search wiring and end-to-end retrieval authorization before
  exposing Discovery search; never return guessed IDs. Continue testing malformed output,
  conflicting relationships, stale taxonomy labels, prompt injection,
  unresolved names, provider failures, and Go-side authorization.
- [ ] **2. Structured retrieval (internal evidence slice started).** An unused,
  bounded PostgreSQL evidence loader now rechecks document permission and
  uploaded visual state before returning metadata; confirmed author/mention
  associations require separate current Person permission, and directed
  self-to-Person and associated-author-to-mention edges recheck both endpoints.
  SQL applies per-document caps only **after** permission filtering. Temporary-
  table tests cover hidden documents/Persons, direction and multi-author
  joins, revocation, hidden rows ahead of caps, and explicit truncation.
  An additional unused metadata candidate SQL reader now produces independently
  bounded preferred-author and general-alternative pools for an explicitly
  selected author, exact to-user author relationship, mention ID, or document
  type. It rechecks document/Person/self-edge permissions **inside the SQL
  candidate relation before each source limit**, excludes preferred documents
  from general alternatives before the general limit, and applies the existing
  100/100 quota helper. PostgreSQL tests cover revoked identities/documents,
  role direction, ineligible media/upload state, permission filtering before
  caps, and quota reservation. A third unused SQL reader now loads bounded
  selected segment emotion/theme evidence only from the latest successful
  transcription → normalization → segmentation → classification chain, with
  deployed taxonomy versions and an exact stored segment-content SHA-256 check.
  It rechecks document permission before the per-document passage cap; tests
  cover revision changes, stale hashes, incompatible taxonomies, revocation,
  and cap reporting. A separate, unused, single-statement status query now
  distinguishes a current positive `matched` classification, a `not_matched`
  status only when every requested label was scored on every segment, and
  `unknown` for unassessed labels, missing/incomplete runs, stale hashes or
  taxonomy, or a newer transcription. It combines OR labels per key: one
  hash-checked positive wins while unassessed alternatives remain unknown.
  Run manifests preserve historical catalog keys and definition hashes
  separately from per-label full-segment score coverage; same-key positive
  evidence survives a definition override without rewriting provenance or
  asserting identical meaning. Migration 000041 now persists candidate scores
  for new runs and repairs historical emotion completeness using only stored
  base-score maps; it never fabricates missing secondary scores or changes
  selected labels. Unstored legacy secondary-candidate scores cannot establish
  a negative. A bounded-ID filter retains
  only verified current matches from
  an input candidate set. A new **independent** taxonomy-only
  candidate SQL source shares that same permission/current-run/completeness
  relation but scans the user's authorized documents for deployed emotion/theme
  matches before applying its 201-row source limit; it flags truncation and
  never filters a global top-k after the limit. A 235-document temporary-table
  probe includes hidden newer documents, stale hashes, incomplete runs,
  incompatible versions, and revocation. This is still unranked internal
  retrieval, not a public result/score, Discovery search release, or search
  grant. The metadata candidate source also supports an explicit
  `family-relationships-v1` class (never an unversioned substring match) and
  directed mention-to-user or mention-to-associated-author edges, requiring
  permission on every Person and an actual document role. PostgreSQL tests
  cover reversed edges and revoked endpoints. Still add result-level semantic
  fusion, final public response/cursor reauthorization, and representative
  EXPLAIN/performance tests.
  Both structured candidate sources now validate reviewed date bounds and
  apply **hard**, exclusive UTC day/year boundaries inside SQL before source
  limits; unknown stored dates fail a hard filter. Soft bounds never exclude
  candidates. Committed migration `000033_document_date_precision` explicitly
  stores user-selected year-only dates (and backfills existing populated dates
  as `day`); it has been applied to the existing development database only.
  Other existing databases must apply it before the updated API runs. The
  updated API and web were separately authorized, rebuilt, and deployed to
  development after that migration; the existing Python worker and backing
  services were not rebuilt. This did not expose Phase 2 document search.
  After `1fd57fd`, the committed API and web (including the manually reviewed
  additional-author UI and unused internal Phase 2 evidence handoff) were
  explicitly rebuilt and deployed to the same development stack with its
  existing interpretation-preview toggle preserved. The worker and backing
  services were not rebuilt or restarted. Readiness and unauthenticated 401
  checks passed; the unregistered Discovery document-search route returned
  404. This is not a Discovery document-search release.
  Both source SQL hard bounds compare the entire stored year interval, while the
  permission-scoped metadata assessment reports year overlap as `unknown`
  rather than inventing January 1 evidence. The document editor requires an
  explicit year-only selection and displays just the year.
  The metadata candidate SQL now requires the reviewed exact selected name
  alongside each explicit Person ID, and rechecks canonical name or the
  viewer's current private alias and Person permission in the **same**
  permission-scoped candidate statement. Removed aliases do not resolve;
  another viewer's alias cannot substitute. Structured metadata/Person/edge
  evidence loads now use a read-only repeatable-read snapshot and carry a
  document revision timestamp. An unused revalidation method repeats that
  permission-scoped snapshot and rejects changed documents, visible identities,
  or edges before they could be returned. A future response must also recheck
  selected aliases and classification status after cross-source assembly;
  no route invokes these methods or grants access from a review draft. An
  unused, deterministic window merge now reserves 100 slots for metadata
  (including its author preference), 50 for independent taxonomy candidates,
  deduplicates both sources, backfills up to the 200-document cap, and reports
  either source's truncation. It takes already-authorized bounded IDs only;
  the merge alone does not join evidence, perform response-time
  alias/classification checks, or produce a relevance score. A separate
  **internal** window loader now invokes both candidate sources with identical
  reviewed date bounds, loads current authorized metadata/Person/edge evidence,
  compares a fresh document/identity snapshot, rechecks selected names/aliases,
  and checks classification status for each included document. A document
  originally selected by taxonomy must still have complete current `matched`
  status; metadata alternatives may remain `unknown`. One-lane failures carry
  explicit unavailable flags and retain their internal causes; both failing
  sources fail the window. Unit and PostgreSQL tests cover these paths, hidden
  and stale taxonomy rows, aliases, and unknown metadata classification. This
  is **not** a fully scored, explainable result or public search response.
  A bounded, permission-scoped per-label reader distinguishes current
  positive `matched`, fully-scored `not_matched`, and `unknown` for
  **each** requested emotion and theme. A run-level manifest records catalog
  keys/definition hashes and which labels were scored on every segment; it
  does not gate positive same-key evidence. A missing key or incomplete
  coverage leaves its absent match `unknown`.
  Migration 000041 removes historical secondary-label completeness claims
  unsupported by persisted per-segment maps. Legacy secondary-emotion scores
  were not persisted, so historical absence cannot prove a negative and those
  scores cannot be reconstructed. The window cross-checks per-label results against
  its independent document-level status read and fails closed on missing,
  duplicate, or contradictory coverage; PostgreSQL tests cover secondary
  emotions, themes, hash/taxonomy/transcription changes, missing runs, and
  revoked documents. A three-passage preview is never treated as
  a complete nonmatch. The internal window can now attach up to three matching
  **segment references** per document only for a fully verified current run;
  each cited run ID and requested label must agree with independently checked
  per-label coverage. A repeated coverage read rejects a revision occurring
  while passages were loaded. An unknown or incomplete run can never turn its
  partial matching rows into verified evidence. It does **not** return passage
  text/snippets or page citations yet. Internal metadata assessments now
  report author, mention, type, and date criteria from the currently permitted
  document/Person/edge snapshot. An author/mention relationship must have the
  requested direction and same confirmed role (and the requested author when
  one is selected); absent or truncated Person evidence stays `unknown`, never
  a verified nonmatch. Known document types can prove type nonmatches, while
  soft dates preserve near/unknown and hard dates fail closed on a changed or
  missing stored date. These are not public explanations or calibrated scores.
  An internal, fail-closed review-to-structured binder now requires the
  explicit eight-category assembly inventory, rejects unresolved decisions,
  and checks every selected Person name/ID/alias again. It converts only
  supported single author/mention, either or both reviewed document types
  (one OR criterion), absolute date, exact taxonomy, and directed/versioned
  relationship criteria. Adjacent taxonomy mappings now retain the user's
  reviewed phrase and deployed label separately: a current matching label is
  explained as `near`, never `verified` for the original phrase; absence of
  that mapped label does not prove the original phrase absent. Multiple terms
  sharing one label use one underlying classification read, not multiple
  document matches. The binder still refuses (rather than drops) semantic
  context and review-only relative-date suggestions as **evidence**. When
  either appears alongside a supported structured criterion, the internal
  request now retains it and each document explanation says `unavailable`:
  semantic content is not retrieved, and an unaccepted relative suggestion
  is not used as a filter. The latter is rederived from the frozen UTC date,
  never a client-supplied interval. A semantic-only or unaccepted-date-only
  request fails explicitly rather than returning a misleading empty result.
  This is partial-lane accounting, **not** semantic-search implementation or
  relative-date acceptance. A frozen UTC `last year`
  suggestion can already enter this internal lane after the reviewer explicitly
  replaces the phrase with validated absolute soft/hard bounds; a test checks
  the accepted 2026 reference yields `after=2024`, `before=2026`. A bare
  suggested phrase still cannot silently become a filter. Multiple selected
  mentioned Persons now run independently bounded, permission-filtered
  metadata sources, with a round-robin 200-document shared window; every
  selected name/alias is rechecked before the window returns. Their confirmed
  mention criteria remain separate by reviewed position, so one Person's
  association or directed edge cannot prove another's match. A failed
  selected-Person source cannot be silently dropped: if taxonomy retrieval
  survives, all affected Person criteria stay unavailable and every selected
  alias is still rechecked before any other evidence is returned. This does
  not assert that all mentioned Persons must appear in one document. The
  review assembly now also accepts optional extra, individually permission-
  rechecked author selections without breaking existing single-author
  JSON/drafts. The experimental review-only browser can manually add and
  reopen these selections; model proposals do not populate extra authors and
  no document search is enabled. Each selected author and mention now receives an independently
  bounded, permission-filtered metadata source, positional evidence and a
  final alias recheck; a directed mention-to-author edge can verify only
  against a selected author associated with that same document.
  The reviewed product rule now explicitly makes selected People **OR within
  each role**. A later ranker must put coherent topical relevance first,
  prioritize documents with at least one matched author and mention among
  comparably topical results, and use extra permitted matches only as a
  tie-breaker, never additive score or invented semantic evidence. An internal
  ordering diagnostic now uses shown, verified segment references to order
  exact coherent emotion/theme coverage before role coverage and extra
  distinct selected People. It is not a calibrated scorer or public result.
  Multiple explicitly
  reviewed relationship terms **for the same author or mention** now remain
  alternatives within their original direction; to-user and to-author
  requirements stay separate. SQL and metadata evidence require a current
  permitted confirmed association and the correct directed edge before a
  verified match. A family-class term retains its version and expands only
  through the deployed Go-owned relationship set.
  PostgreSQL tests exercise binding a current private alias, a reviewed
  letter-or-journal disjunction, and date/taxonomy through the internal window,
  then revoking that alias. The type OR is checked inside permission-scoped SQL
  before source limits and explained once per document, without an inferred
  type or a duplicate score component. This
  binder is not an API, a saved-search grant, or Phase 1 search readiness.
  A separate internal explanation shape now lists every requested document
  criterion with a Go-owned reason code and keeps verified, near, unknown,
  unavailable, and complete-run nonmatch distinct. It refuses inconsistent
  window data, retains independent source failures, and marks capped passage
  previews without making them proof of absence. The reviewed private-alias,
  date, and taxonomy PostgreSQL fixture exercises this handoff. It carries
  no score, private Person fields, snippet, page citation, or HTTP response
  authorization. A separate internal, permission-scoped reader now retrieves
  only bounded excerpts of current classification-verified normalized segments
  and citations from their actually linked transcription spans. It does not
  infer pages for unlinked spans; a 501st page flags truncation. An internal
  delivery handoff repeats document/Person, selected-alias, classification
  run/label/passage, and excerpt/citation reads before returning any assembled
  output. An isolated PostgreSQL fixture checks nonconsecutive pages, a
  revoked document, a changed segment hash, a 501st distinct-span linked-page
  cap, wrong-document page links, page changes between excerpt reads, and
  degraded one-source delivery. The final check now repeats segment-level
  labels as well as run/criterion coverage: a different segment in the same
  run must not validate the earlier excerpt. Final alias/coverage checks follow the
  excerpt read; a two-session test also revokes document access during
  internal delivery. This is not a public route,
  scored result, or atomic HTTP response guarantee: a later public response
  still needs an explicitly tested response-boundary strategy.
  Representative EXPLAIN plans, page citations, and
  concurrent HTTP response-time guarantees remain outstanding. The internal
  window now repeats document/Person evidence and selected-alias checks after
  taxonomy/passage reads; stub interleavings fail closed on a revocation
  between the first and last checks. A later HTTP route must still define
  its response and cursor revision/authorization contract explicitly.
  **Phase 2 profiling (internal, not a release):** reproducible, indexed
  PostgreSQL fixtures at several authorized-document and segment counts now
  capture `EXPLAIN (ANALYZE, BUFFERS)` for both independent candidate queries,
  the per-label status query, and evidence/recheck reads. They record sizes,
  cardinalities, truncation, and source limitations; synthetic timings are
  not representative archive latency or model-quality evidence. An opt-in
  temporary-table profile now records the **taxonomy-only candidate query's**
  actual top-201 plan, time, and local buffer counts at both 235-document/
  235-segment and 2,235-document/6,235-segment indexed synthetic sizes. A
  second opt-in probe captures the
  **actual metadata source SQL and arguments** and runs indexed EXPLAIN at
  265 and 2,265 synthetic documents, checking preferred/general row bounds
  and that newer hidden documents cannot consume a slot. Neither probe is a
  pass threshold or archive latency claim. The same indexed taxonomy fixture
  now traces the actual per-label completeness SQL over 200 authorized
  documents (joy matched, sadness proved nonmatched by the complete current
  run) and records its top-400 EXPLAIN/buffer plan. A separate opt-in probe
  traces the actual document metadata, permitted association, and directed
  edge SQL for both the initial evidence read and repeated revalidation at
  230 and 2,230 synthetic documents (200 authorized, two associations and two
  edges per included document); it also checks a revoked document fails the
  recheck. These are still not representative archive timings or an atomic
  public response guarantee. Representative multi-distribution archive plan
  review and preapproved performance thresholds remain outstanding. Add a new
  ordered index migration only for an observed bottleneck and rerun the plan.
  An opt-in, isolated-schema, two-session PostgreSQL test now pauses an
  internal window between reads and commits a document-permission revocation,
  private-alias revocation (including the **second** of multiple selected
  mentioned Persons during the last recheck), or a new complete classification
  revision on a separate backend; the window fails closed and the test removes
  its schema.
  A PostgreSQL-backed window test now forces either candidate source to fail
  while the other real source and all later permission/alias/date checks still
  run; internal explanations mark only the failed criterion unavailable.
  Both failed sources return no evidence, and revoking the selected private
  alias fails closed even in either degraded path. Still test the eventual
  public response path under concurrent changes and one-source failure/cap
  behavior without disclosing stale identity or
  classification evidence. A separate PostgreSQL integration test now
  applies the actual `000033` SQL to an isolated pre-migration temporary
  document table, proves legacy January 1 remains **day** precision, rejects
  invalid year-only/undated writes, checks partial-year hard-bound exclusion
  and explicit-year soft ambiguity, then revokes document access. Keep the
  taxonomy source and eventual response path in the migrated-schema
  verification gate; do not rely on a Compose mount for existing volumes.
- [ ] **3. ANN + document fusion.** Reuse profile-matched query embedding and
  authorized ANN SQL. Add bounded candidates from both lanes, overlapping-chunk
  deduplication, best-chunk scoring, page union/range formatting, tiered author
  priority, stable pagination, component explanations, and explicit degradation
  on one-lane failure. Test no count-based score boost, multi-page/noncontiguous
  ranges, insufficient ANN candidates, extreme irrelevance, and revision changes.
  The internal Phase 2 handoff can be used while building this phase, but the
  HTTP response/cursor authorization contract and response-time concurrency
  checks must accompany the first public search route. Internal rechecks do
  not by themselves make that route safe. Representative archive profiling
  remains separately authorized work, not a consequence of synthetic tests.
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
