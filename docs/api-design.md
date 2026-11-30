# Public API design

The public API is rooted at `/api/v1`. It serves browser clients and enforces normal user authentication and permission checks.

## Conventions

- Use UUIDs for resource identifiers.
- Use pagination for collection endpoints.
- Return explicit processing state for asynchronous operations.
- Transfer binary files with pre-signed object-storage URLs.
- Keep authentication credentials separate from user profile data.
- Use consistent error objects and validation responses.

Failures use `{"error":{"code":"...","message":"...","request_id":"..."}}`;
validation errors may also include `fields`, and bulk retry dispatch failures may include `retried` to report durable partial progress. The same UUID is returned in
`X-Request-ID`. Messages are safe for users; operators correlate that ID with
diagnostic logs. See [error handling and logging](error-handling-and-logging.md)
for classification, privacy, and support conventions.

## Current implementation

- `/auth` — first-user bootstrap, password login, and logout.
- `/users/me` — current account and password change.
- `/admin/users` — administrator account management.
- `/admin/jobs` — administrator job statistics, inspection, and retry.
- `/documents` — creation, pagination, upload, artifacts, processing, transcription, suggestions, classification, and reclassification.
- `/search` — permission-constrained exact/fuzzy or semantic retrieval.
- `/persons` — pagination/search, metadata, portraits, document associations, and relationships.

`GET /documents/{document_id}` includes a `persons` array with each visible
association's Person ID, name, portrait state, and `author` or `mention` role.
Associations to Persons the caller cannot read are omitted. Changing an
association requires `edit`, `share`, or `own` permission on both the Document and
Person; changing a Person-to-Person relationship requires the same permission on
both Persons.

`PATCH /documents/{document_id}` accepts one metadata operation: a day date
`{"date":"YYYY-MM-DD"}`, an **explicit** year-only date
`{"date":"YYYY","date_precision":"year"}`, a location, or a document type.
Dates cannot be silently promoted from a January 1 day to year precision.
Updates require edit/share/own permission for date/location (type requires
edit/own); malformed dates, unknown fields, or precision without a date are
rejected. A document outside the user's edit scope is returned as not found.
`GET` and list responses expose `date_precision` for populated dates; a year
is stored as January 1 but displayed only as `YYYY`. Migration 000033 has
been applied to the existing development database; other existing databases
must apply it before running the updated API. Viewer-only date and
location suggestion controls remain inactive.

The implemented public surface is:

```text
GET    /auth/setup
POST   /auth/register
POST   /auth/login
DELETE /auth/logout
GET    /users/me
POST   /users/me/password
GET    /admin/users
POST   /admin/users
DELETE /admin/users/{user_id}
GET    /admin/jobs
POST   /admin/jobs/retry
POST   /admin/jobs/{job_id}/retry
GET    /documents
POST   /documents
GET    /documents/{document_id}
PATCH  /documents/{document_id}
POST   /documents/{document_id}/upload
POST   /documents/{document_id}/upload-complete
GET    /documents/{document_id}/original
GET    /documents/{document_id}/thumbnail
GET    /documents/{document_id}/preview
GET    /documents/{document_id}/pdf (original PDF or attempt-current normalized PDF)
GET    /documents/{document_id}/continuous_html (attempt-current sanitized text view)
GET    /documents/{document_id}/pages
GET    /documents/{document_id}/transcription
POST   /documents/{document_id}/retranscribe
POST   /documents/{document_id}/recovered-lines/preview
GET    /documents/{document_id}/recovered-lines/drafts
DELETE /documents/{document_id}/recovered-lines/drafts/{draft_id}
POST   /documents/{document_id}/recovered-lines
GET    /documents/{document_id}/suggestions
POST   /documents/{document_id}/suggestions
PATCH  /documents/{document_id}/suggestions/{suggestion_id}
POST   /documents/{document_id}/text-edits
GET    /documents/{document_id}/processing
GET    /documents/{document_id}/classifications
POST   /documents/{document_id}/reclassify
POST   /search
GET    /persons
POST   /persons
GET    /persons/{person_id}
PATCH  /persons/{person_id}
PUT    /persons/{person_id}/relationship-to-you
PUT    /persons/{person_id}/self
DELETE /persons/{person_id}/self
DELETE /persons/{person_id}
POST   /persons/{person_id}/portrait-upload
DELETE /persons/{person_id}/portrait-upload
POST   /persons/{person_id}/portrait-upload-complete
GET    /persons/{person_id}/portrait
GET    /persons/{person_id}/documents
PUT    /persons/{person_id}/documents/{document_id}
DELETE /persons/{person_id}/documents/{document_id}
GET    /persons/{person_id}/relationships
POST   /persons/{person_id}/relationships
DELETE /persons/{person_id}/relationships/{relationship_id}
```

`GET /documents` and `GET /persons` accept `page` and `limit`. Supported limits are
`10`, `20`, `30`, `50`, `75`, and `100`; invalid values fall back to `20`.
`POST /persons` optionally accepts `relationship_to_you` from the controlled Person
relationship vocabulary. The relationship belongs to the authenticated user and is
created atomically with the Person. `GET /persons` and `GET /persons/{person_id}`
include that user's direct `relationship_to_you`, read-only one-hop
`derived_relationship_to_you`, `is_self`, and confirmed `aliases` where present.
`PUT /persons/{id}/relationship-to-you` takes `{"relationship_to_you":"wife"}`
(or `""` to clear); it edits only the signed-in user's private association, not
the shared Person. `PUT /persons/{id}/self` explicitly designates one accessible
Person as the user, replacing their previous selection; `DELETE` clears only
that same designation. A direct relationship must be cleared before designating
that Person as self; `self` is not a relationship option. Derivation follows only
one confirmed directed Person-to-Person edge from the currently accessible
self Person to an accessible target, rechecking both permissions at read time.
Direct and derived values remain separate so conflicts are not silently resolved.
Neither designation nor derivation grants document search access;
`q` searches the user's aliases as well as Person names. Linking a Person suggestion
to an existing Person learns a user-scoped alias when the tagged name differs from
that Person's canonical name. An alias suggests candidates, never auto-accepts a
match. Editors and owners can also `POST /documents/{document_id}/suggestions` with
`type: "person"`, `person_id`, matching `original_text`/`suggested_text`, current
`normalization_version_id`, `span_id`, and Unicode-code-point `content_offset` to
create an accepted inline Person tag without a machine suggestion. The server
validates the current text anchor, document permission, Person visibility and
non-overlap with existing accepted tags, and records the reviewer's alias in the
same transaction. `GET /persons` also accepts `q` for name filtering. Paginated responses contain `items`,
`page`, `limit`, `total`, and `total_pages`.

Portrait creation is optional. When supplied, the browser uploads a 512×512 WEBP portrait
and a 48×48 WEBP thumbnail through the two pre-signed URLs returned by
`portrait-upload`. The completion endpoint validates both objects before making the portrait
available. `GET /persons/{person_id}/portrait?size=thumbnail` returns a short-lived
pre-signed URL and its expiry; the browser fetches the image from object storage.
Document artifact endpoints likewise return `{url, expires_at}`, not file bytes.
An editor can cancel an unfinished portrait upload with `DELETE /persons/{person_id}/portrait-upload`.
This clears the pending portrait metadata and returns the Person. If completion already made the portrait available,
the available portrait is returned unchanged.

The API validates portrait and thumbnail objects as images and currently limits each
stored object to 2 MiB. The Person creation UI permits a source photo up to 25 MB,
then crops and converts it to the two smaller WEBP objects before upload.

Person relationships use the controlled taxonomy and are stored directionally. Creating a
relationship also creates or replaces its gender-aware inverse in the same transaction;
deleting either visible relationship removes the paired rows.

Local bootstrap registration is available only while the installation has no
users. The backend serializes competing registration attempts, creates the first
password identity, and returns an authenticated session. Later user creation is an
administrative operation; the public registration endpoint remains closed.

Document creation establishes a record and ordered source list before upload. The client
requests one pre-signed URL per source, uploads directly to object storage, and calls the authenticated `upload-complete`
endpoint. The completion call is idempotent for the active artifact job.

The backend accepts one PDF; one UTF-8 text/Markdown, RTF, DOC, DOCX, ODT, or FODT document; or
up to 100 JPEG, PNG, WebP, TIFF, BMP, and HEIC/HEIF images, subject to a 250 MB aggregate limit.
It rejects non-image mixtures, macro-enabled DOCX containers, unsafe relative filenames,
unsupported extensions, and disagreements between declared, stored, and detected content.
Directory selection is a browser feature; relative paths and their natural-sort order are sent
as the ordered source list. The worker independently validates every source.
The PostgreSQL `document_type` enum currently permits only `letter` and `journal`.

`POST /admin/jobs/retry` accepts `job_type` as `all`, `artifacts`, `transcription`,
`normalization`, `segmentation`, `classification`, or `embedding`. Individual and bulk manual
retries can create the next attempt after the automatic five-attempt limit while retaining the
same stable job ID. If bulk dispatch fails partway through, the safe error response reports the
number of durable retries already created and identifies the attempt whose enqueue failed.

## Internal API

Worker-only endpoints are rooted at `/internal/v1` and use service credentials. They cover job state, artifact URL exchange, batched transcription, normalization, segmentation, classification and embedding input/result submission, processing completion, and Ollama admission. They are not an alternate public API.

The current internal surface is:

```text
GET   /internal/v1/jobs/{job_id}
GET   /internal/v1/jobs/{job_id}/input
GET   /internal/v1/jobs/{job_id}/classification-input
GET   /internal/v1/jobs/{job_id}/embedding-input
POST  /internal/v1/ollama-admission/{acquire|renew|release}
PATCH /internal/v1/jobs/{job_id}
POST  /internal/v1/jobs/{job_id}/heartbeat
POST  /internal/v1/jobs/{job_id}/artifact-outputs
POST  /internal/v1/documents/{document_id}/artifacts
POST  /internal/v1/documents/{document_id}/transcription
POST  /internal/v1/documents/{document_id}/normalization
POST  /internal/v1/documents/{document_id}/segmentation
POST  /internal/v1/documents/{document_id}/classification
POST  /internal/v1/documents/{document_id}/embeddings
POST  /internal/v1/documents/{document_id}/processing-complete
```

`POST /api/v1/documents/{document_id}/upload-complete` confirms that the original upload is available for validation and processing. The backend validates the file before creating the artifact job. This is a public, authenticated operation because the browser performs the direct upload; workers cannot begin processing an unconfirmed upload.

Suggestion submission accepts `normalization_version_id`, `span_id`, `type`, `content_offset`,
`original_text`, and `suggested_text`. Text offsets count Unicode code points. A reader may submit
for a document they can access; the selected original text must match the current normalized span.
The active `normalization_version_id` is returned with the transcription response. The response
is a pending suggestion ID and state. Submission never changes document text. Suggestion listings
include `source` (`machine` or `user`); source offsets and confidence are null for user proposals.

Suggestion review accepts JSON with `action: "reject"`, `action: "accept"`, or
`action: "change"` and a non-empty `replacement_text` for `change` (maximum 2,000 Unicode
characters). Machine transcription suggestions may expose up to eight `options` with `text`
and `source` (`spellcheck`, `llm`, or `both`); for those, `accept` must include the exact
`option_text` from the current suggestion. A legacy suggestion with no options retains its
original single-choice acceptance behavior. Options are persisted and validated, but the
worker generates multi-choice OCR correction suggestions when LLM suggestions are enabled. Historical spellcheck options remain reviewable. Reject only updates review state; accept applies `suggested_text`; change rejects the
proposal and records/applies the custom replacement. Decisions affect the shared
document text, so only `edit` and `own` permissions may review. The response includes the updated
span content, review state, whether text changed, and any newly queued segmentation job.

An editor or owner can apply a direct OCR text correction with
`POST /api/v1/documents/{document_id}/text-edits`, supplying the active
`normalization_version_id`, `span_id`, Unicode `content_offset`, `original_text`, and
`replacement_text`. The server checks edit permission and the current OCR normalization
version, verifies the selected text still matches, then records a `custom_replacement`
modification without creating a suggestion. The change and suggestion-offset rebasing are
atomic; dependent segmentation is queued for rebuilding.

For OCR documents, `POST /api/v1/documents/{document_id}/recovered-lines/preview` accepts a
`page_number` and four relative `[x,y]` polygon points in any order. It requires edit or own
permission, stores a queued OCR draft, and returns `202` with its ID, state, canonical polygon,
page, and transcription version. `GET /recovered-lines/drafts` returns only the current editor's
drafts; `DELETE /recovered-lines/drafts/{draft_id}` dismisses one. The browser can reload while
OCR is running. `POST /api/v1/documents/{document_id}/recovered-lines` confirms reviewed `content`
with the same page/polygon/version, optional `draft_id` and optional `after_span_id` on that page. The API rejects
stale versions, wrong-page anchors, malformed polygons, and read-only access. It atomically
adds the user-owned line and queues segmentation; a failed queue dispatch leaves the durable job
for reconciliation and reports `segmentation_dispatch_deferred`. Repeating the same confirmation
for the same polygon and text returns the existing span without queueing another job; a different
line at the same corners is rejected so the user can reload and edit the existing line.

`POST /documents/{document_id}/retranscribe` requires edit or own permission and JSON
`{"keep_recovered_lines":true|false}`. It creates a new durable transcription job only
for an already-transcribed OCR document with no active processing jobs. A new transcription
retains older versions and their corrections as history; old edits and suggestions are not
applied to the new version. The choice controls whether confirmed add-a-line records are
materialized into the new version (the records themselves are never deleted). The response
is `202 {"job":...}`. A queue outage after durable creation returns `503` with both the
safe `queue_unavailable` error and the durable job for reconciliation; the caller must not
retry as if no job was created. The viewer requires confirmation before queuing the job, defaults to keeping recovered lines,
and stores an optional per-user/browser preference to skip future warnings.

The document processing view exposes the document's jobs and current attempt number, state,
latest heartbeat, current error, provider/model/version, and configuration version through
`/processing`. It returns the latest current attempt, not full attempt history.

## Planned public surface

The following resource groups and operations remain planned: session refresh, passkeys, OIDC,
profile editing, collaborators, collections, segment retrieval, enrichment retrieval, Person
metadata suggestions, and date/location suggestions. Planned routes must be added to this
document only when their server authorization and behavior are implemented.
The [older general Discovery result contract](discovery-result-contract.md) remains a deferred design; it does not describe the implemented confirmed query route.

## Implemented search

Authenticated, separately gated `GET /api/v1/discovery/query/options`, `POST /api/v1/discovery/query`, and (when assisted entry is enabled) `POST /api/v1/discovery/query/suggestions` implement the confirmed form and proposal-only LLM entry. Query suggestions cannot retrieve or authorize documents; only an explicitly confirmed criteria request runs permission-checked, bounded scoring and source-linked result delivery. Manual Search makes no interpretation-model calls. See [confirmed query v1](discovery-query-v1-spec.md) and [assisted entry](discovery-assisted-criteria-alpha-spec.md) for the precise request, response, work limits and coverage semantics. These are separate from `/api/v1/search` and the older preview and taxonomy/Person pilots. There is no general `/api/v1/discovery/search` route.

### Older interpretation-only preview and pilots

The opt-in `POST /api/v1/discovery/interpret` preview is disabled by default
(`DISCOVERY_INTERPRET_PREVIEW=false`). When enabled, it requires a session and
completed password reset, returns only a Go-validated interpretation,
permission-scoped Person resolution statuses (only for explicitly role-cued
names in the query) and clarification codes (including **worker-quoted** unsupported media,
unresolved relative/decade time, or self-authorship phrases; an unanchored
model-proposed date/type/taxonomy criterion; a missing explicit directed date
bound; a date-scoped hard-cue disagreement; or an unreviewed model `exact`
taxonomy mapping). The Go API checks proposed phrases against the query but
does not infer missing type/media/time intent from raw keywords. If the worker
proposes self-authorship and the query independently contains a narrow
first-person author cue (for example “I wrote” or “by me”), Go can offer the
user's explicit, currently permitted self Person as a review-only author
candidate. One exactly normalized and role-cued “my wife” relationship can
also offer a unique, currently permitted Person from a confirmed one-hop edge
from that self Person; ambiguous edges and unsupported role cues remain unresolved.
Neither candidate is silently selected or treated as a document match. Saved
review drafts recheck selected Person access, but **do not confirm a durable
relationship edge**; a future search must recheck live relationships separately.
Missing model
hints remain possible and never authorize a future search. Unreviewed exact mappings become `adjacent` suggestions, not verified
matches. Every preview response explicitly reports `criterion_coverage: "unverified"`
and `search_ready: false`, even when its clarification list is empty. A
`discovery-review-v1` checklist lists all eight supported criterion categories
with `proposal_present` or `no_proposal` after Go validation; these states
report proposals, not completeness or confirmed user intent. Go captures a
UTC `reference_date` once and sends it to the worker; quoted `last year` and
`last month` can produce review-only `resolved_time_suggestions` with
calendar period and exclusive bounds. They never become automatic date filters.
The same opt-in gate also protects `POST /api/v1/discovery/review-date`:
`{"query":"...","reference_date":"YYYY-MM-DD","phrase":"last month","decision":"accept"}`
(or `reject`). Go requires an exact quoted supported phrase and the current
UTC reference date, rejects duplicate/unknown fields and client-supplied
bounds, and re-derives the review-only proposal without another model call.
An expired UTC day returns 409 `discovery_date_review_expired`; the user must
refresh the preview. The result is neither persisted nor search-ready. This
is not an interpretation edit API or an authorization to retrieve documents.
The distinct guarded `POST /api/v1/discovery/review-date-bounds` accepts
`{"query":"...","reference_date":"YYYY-MM-DD","before":"1971","after":"1969","hard":true,"confirm_user_edit":true}`.
The explicit user edit can use year or day bounds; both strings are required
and `""` clears one bound. Go validates the exclusive interval, rejects
impossible or free-form bounds, and returns `origin: "user_edit"` with a
review-only `selected_date`, not a search filter. Stale UTC references
return 409 `discovery_date_bounds_review_expired`. No model call or persistence
occurs, and `search_ready` remains false.
A second guarded, stateless `POST /api/v1/discovery/review-criteria` accepts
`{"query":"...","reference_date":"YYYY-MM-DD","document_types":["letter"],"semantic_query":"...","confirm_user_edit":true}`
for explicit edits limited to supported document types and bounded residual
subject context. It returns only `origin: "user_edit"`, the bounded edit,
`criterion_coverage: "unverified"`, and `search_ready: false`; duplicate or
unknown fields, client Person IDs/model provenance, unsupported types and
stale reference dates fail closed. No provider/Person call, storage or search
occurs. An additional guarded, stateless `POST /api/v1/discovery/review-person`
accepts `{"query":"...","reference_date":"YYYY-MM-DD","role":"author","name":"Ada","person_id":"<canonical-UUID>","confirm_user_edit":true}`
(or role `mentioned`). Go rechecks the selected name/ID against this user's
**current** Person permissions and private aliases without returning other
candidates; an inaccessible ID and an invalid edit have the same safe 400
response. The selected ID is marked `origin: "user_edit"`, not model evidence;
no relationship edge, document retrieval or search authorization is created.
The UTC reference must still be current, and a later review must recheck
permission after revocation. Guarded `GET /api/v1/discovery/status` reports
that the experimental preview is enabled, whether the separately gated plan
diagnostic is enabled, and `search_ready: false`;
`GET /api/v1/discovery/taxonomies` exposes deployed emotion/theme label names
for user edits, never archive contents, Person candidates, or model scores.
The development-only `POST /api/v1/discovery/plan-diagnostics` is registered
only when both `DISCOVERY_INTERPRET_PREVIEW=true` and
`DISCOVERY_PLAN_DIAGNOSTICS=true` (both default false). It accepts the same
strict `{"query":"..."}` body as `/discovery/interpret` and makes a **fresh**
model interpretation and currently permission-scoped Person expansion. Its
versioned result shows the API-owned proposed criteria, exact permitted Person
possibilities, unserved codes and cap status, with
`criterion_coverage: "unverified"`, `search_ready: false` and
`document_retrieval_ran: false`. For an unambiguous self-authorship cue, the
diagnostic may show the user's **rechecked explicit self designation** as a
review-only `self_author_proposal` and report
`self_authorship_requires_confirmation`; it does not choose an author for
search. “About me” and a conflicting author cannot become self-authorship.
The web panel never calls retrieval. The
query may be sent to the configured model providers, but archive documents
and private Person candidates are not sent to them. Sequential Person scope
rechecks are not an atomic response-time search grant. This endpoint provides
no result cards, scores, excerpts, search cursor, or authorization to call an
internal Discovery reader. It does not apply edits to an existing review or
turn drafts into searches.
The guarded, stateless `POST /api/v1/discovery/review-taxonomy` accepts
`{"query":"...","reference_date":"YYYY-MM-DD","kind":"theme","requested_term":"politics","label":"political_civic_life","match":"exact","confirm_user_edit":true}`
(or `kind: "emotion"`, `match: "adjacent"`). Go checks that the selected
label belongs to the **current deployed** catalog for that kind. The response
records `origin: "user_edit"` and its taxonomy version, but no model score,
confirmed document match, search permission or persistence. The guarded
`POST /api/v1/discovery/review-relationship` accepts
`{"query":"...","reference_date":"YYYY-MM-DD","role":"mentioned","direction":"to_author","term":"author's wife","confirm_user_edit":true}`.
Go normalizes only supported, direction-consistent exact or family-class
*intent*; `author` cannot use `to_author`. It does not inspect or create a
Person edge, and rejects client-supplied Person IDs, normalized values and
class options. The guarded `POST /api/v1/discovery/review-medium` accepts
`{"query":"letters about audio","reference_date":"YYYY-MM-DD","phrase":"audio","decision":"topic_only","confirm_user_edit":true}`
(or `decision: "unsupported_medium"`). The phrase must be an exact
word-boundary quote from the query; requested unsupported media remain
blocked, and topic-only is not an automatically applied semantic query or a
whitelist of media support. A durable, assembled confirmation contract still
requires separate review. The gated `POST /api/v1/discovery/assemble-review`
requires one `selected`/`not_requested`/`needs_review` decision per checklist
category, matching user-edited values and current permissions for every
selected Person. Its response remains `criterion_coverage: "unverified"` and
`search_ready: false`. `POST /api/v1/discovery/reviews` persists that same
validated input as a user-owned **draft** (`201` with opaque ID and review
status); `GET` and `DELETE /api/v1/discovery/reviews/:id` require the owner.
`GET /api/v1/discovery/reviews` uses a bounded `limit` (1–50, default 20)
and optional canonical keyset `cursor` to list only the owner's opaque IDs
and creation times. No query or Person input is selected on list. An individual
GET revalidates current Person/alias permissions and the draft vocabulary
before returning any saved names, IDs or query. Revoked or incompatible
drafts return safe 409; missing or other-user IDs return 404. Drafts retain
the original UTC reference date when opened, cannot authorize retrieval,
and do not contain results or confirmed document evidence. Apply migration
`000031` before opting in. None of the review endpoints returns search results; clients cannot use these fields
as a grant or bypass a future independent search authorization review. See [the Discovery preview contract](discovery-search-plan.md#phase-1-interpretation-only-preview-contract).

`POST /api/v1/search` accepts `mode: "exact"` or `mode: "semantic"`, a query, and pagination
(exact mode also accepts optional `fuzzy: true`). Exact matching runs in the backend against the
latest successful normalized text; optional trigram-fuzzy results are labeled separately and
exact matches rank first. Semantic mode obtains a query embedding from the authenticated worker
and uses permission-constrained HNSW retrieval over the latest eligible, profile-matched segment
embeddings. Query-provider failure is explicit; semantic mode never falls back to lexical results.
Natural-language parsing, structured filters, and hybrid ranking remain planned.

The backend must apply authorization before returning any result, regardless of search mode.
