# Error handling and logging

These are the conventions for the current Go API, Python worker, and Svelte
frontend. Keep error details useful to operators without exposing document
content, credentials, or implementation details to users. See
[API design](api-design.md) for the public routes and
[worker protocol](worker-protocol.md) for durable attempts and retries.
The Go API request-outcome, document browser-report and scoped
storage/upload-confirmation and queue-dispatch/reconciliation diagnostic
increments of the [Go API observability plan](go-api-observability-plan.md) are
implemented in the Go API; the scoped portrait browser-observation slice is also
implemented. The v0.0.8 logging alpha adds Discovery outbound worker HTTP,
fixed auth/account operation labels, line-OCR draft source failures,
required-artifact existence checks, post-HTTP Discovery validation labels,
and isolated auth and Discovery-query SQL failure tests. Wider adapter/background phases remain future work.

## Public API and support references

- Public API failures use `{"error":{"code":"...","message":"...","request_id":"..."}}`.
  Validation failures may also include `fields`, keyed by field name. A partial bulk retry
  dispatch failure includes `retried` inside the error to show how many durable retries were saved. Keep codes
  stable, messages safe and actionable, and successful response shapes unchanged.
- The Go request-ID middleware accepts a valid incoming UUID or generates one,
  returns it in `X-Request-ID`, and places it in request context. Error bodies
  include the same ID. A user can give an administrator that ID, the affected
  document/person ID when relevant, and the approximate time of failure.
- Classify expected validation, authentication, authorization, missing-resource,
  and stale-attempt errors at the boundary. Do not turn a database, queue, or
  storage outage into a misleading user-input error. Unexpected server failures
  use a safe response; do not send raw database, storage, provider, stack, or
  panic details to the browser.
- A queue-enqueue failure can return `queue_unavailable` (503) after a durable
  job/attempt has been saved. Preserve that state so reconciliation or retry can
  resume it; clients must not assume the operation was rolled back.

## Go control plane

- Preserve the original error while adding context. Wrap operational errors at
  their first useful source boundary with `diagnostics.At` so `errors.Is/As`
  continue to work and the earliest application location is retained. Do not
  wrap expected sentinel errors just to produce a trace.
- Translate errors once at the HTTP boundary. For 5xx responses, emit a
  structured event with `request_id`, method, route template, status, and error
  code. When available, include `cause_origin`, `code_trace` (application file,
  line, and function only), error types, SQLSTATE, bounded SQL statement position,
  network operation, or timeout/cancellation category. General HTTP operational
  events use the same SQLSTATE allowlist as migration and reconciliation events;
  unknown or secret-like database codes become `unknown`; dependency messages
  never become log fields. Internal job failures
  also include validated document, job, and attempt IDs when available. Panic
  recovery logs the panic type and code trace and returns a generic 500.
  Startup, queue-dispatch, and readiness failures have equivalent safe
  operational logs. Reconciliation emits a separate structured safe event per failed job/attempt
  so a failure in one enqueue does not hide identifiers for the others.
- A lower-level operational failure mapped to a client error, such as an invalid
  stored upload or portrait, still needs a safe diagnostic event with its
  request/resource ID and cause origin. Avoid duplicate routine logs for
  expected 4xx errors.

### Implemented Go API request outcomes (first increment)

Response-path inventory: `httpapi.writeErrorWithCause` and
`writeValidationError` cover most public, internal, auth and authorization
errors; `queueUnavailableError` supplies the code for mixed job/503 responses.
The Discovery query handler also writes direct 422/504/503 JSON payloads; its
codes are explicitly annotated. Readiness and Ollama admission write direct
503 payloads (without the standard error envelope), and some endpoints
return status-only 404s; these now receive safe outcome codes without changing
those response shapes. `safeRecovery` writes a generic 500 after a panic.
The auth, documents, jobs, storage, discovery, startup and reconciliation
adapters already emit selected safe operational diagnostics, but broad
cause-origin repair and background-event parity are not part of this increment.

`ARCHIVELENS_LOG_LEVEL` is case-insensitive: `ERROR`, `WARNING`/`WARN`,
`INFO` (default), or `DEBUG`. An invalid value stops startup and one-shot
initialization before work begins. The effective level is logged at INFO.
The level filters **diagnostic** zerolog events. At every level, including
ERROR, exactly one `event=request_outcome` JSON event is emitted for each HTTP
error status after the handler, auth middleware, or panic recovery finishes.
This always-on event uses standard JSON `level=warn` for 4xx and `level=error`
for 5xx (a 4xx is still only a request outcome, not an operational failure),
`request_id`, allowlisted method, Gin route template or `unmatched`, final
status, bounded stable `code`, and duration in milliseconds. The code is set
at the response helper or direct handler; direct status-only and other
unannotated errors use a status-derived safe fallback (e.g. `not_found`,
`service_unavailable`). It is never read from the response body. At INFO or
DEBUG, successful API requests also emit one outcome; successful health polls
and static web responses are suppressed. Failed health checks remain visible.
Operational 5xx diagnostics remain separate and retain safe cause metadata;
the audit record alone does not establish why an infrastructure failure occurred.

To investigate an API failure, search the **Go API** JSON logs for the
`X-Request-ID`/body `request_id` and `event=request_outcome`; for a 5xx, look
for the matching safe operational event. Neither DEBUG nor an error outcome
contains raw paths, query strings, credentials, request/response bodies,
filename, document text, presigned URL, or dependency error text. Some direct
legacy response paths still carry only a status-derived reason rather than the
specific public error code, and some infrastructure paths need more precise
cause origins; these are pending later reviewed increments.

A browser PUT directly to RustFS is **not** a Go API request. A failed PUT
cannot itself produce a Go request-outcome or request ID. On successful document
upload preparation the API now returns an ephemeral `upload_attempt_id` UUID
alongside the existing signed items. It is not a durable job attempt. For a
browser-observed failure, the frontend makes one best-effort, time-bounded
`POST /api/v1/documents/:document_id/upload-failure-report` with only that ID,
phase (`preflight_or_network`, `put`, or `confirmation`), safe category
(`fetch_rejected`, `http_rejected`, or `confirmation_unknown`), and a prepared
page number for a PUT. `http_status` is sent **only** if a storage response was
received. The web client now requires a non-nil UUID `upload_attempt_id` in the
preparation response and fails with `invalid_response` (retaining a valid API
request ID) before any PUT if it is missing or malformed. This intentionally
rejects older API preparation responses rather than uploading without
correlation. The endpoint authenticates the session, checks current document
edit permission **before** parsing the report body or checking phase or ticket
state (including after edit access is revoked), validates a 512-byte body and
the issued attempt/page,
and enforces bounded, in-memory per-attempt deduplication and a global rate
limit. Tickets expire after at most 15 minutes; a restart or capacity eviction
can lose an observation without changing upload state. Accepted observations
emit `event=client_observed_upload_failure`, `source=browser`, report request ID,
document ID, upload attempt ID, phase, category, and optional page/status even
at ERROR diagnostic level. This is **browser testimony**, not proof that RustFS
lacks an object or that upload confirmation did not commit. The report POST's
own API request outcome is emitted at INFO or more verbose for success, and at
all levels for errors; failed reports do not retry or block the upload
retry. A direct PUT or unreported failure still requires browser Network,
object-storage and proxy inspection; the UI retains the document ID as support
fallback, never fabricates a Go request ID for a rejected fetch. For investigation, locate the API error response's
`X-Request-ID` in structured `request_outcome` logs first, then inspect the
same ID's safe operational event where available. For storage errors, search
an authorized document ID and the returned `upload_attempt_id` for a
`source=browser` event; inspect browser Network, storage and reverse-proxy logs
for the direct PUT. An absent report or an expired in-memory ticket says
nothing about whether the PUT reached storage. Neither the API nor the browser
report can prove target-host TLS/CORS behavior without a live browser test.

### Scoped storage/upload-confirmation diagnostics

For authorized document upload preparation, a failing S3 `PresignPutObject`
returns safe `storage_unavailable` (503). During upload confirmation,
`Inspect` performs `HeadObject` followed by a ranged `GetObject` and prefix
read. Only a recognized S3 `NotFound`/`NoSuchKey` on object inspection is
classified as a missing original and retains the existing `invalid_upload`
(422) response while retaining the underlying error for `errors.Is/As`;
content-type/size/source validation still uses its existing 4xx codes. A 403, contradictory or unrecognized 404, storage 5xx, transport or
timeout failure does **not** prove absence. It returns `storage_unavailable`
(503), leaving upload pending and creating no job. Neither a failed presign nor
a failed inspection changes permissions, the durable-job/queue-503 behavior,
or automatic job retries. A client may retry confirmation after storage is
available; an already-uploaded document still follows the existing idempotent
job lookup path.

For these storage 503s, the API emits one `operational_failure` with the
request and authorized document IDs, `operation` (`presign_put`, `head_object`,
`get_object`, or `read_object_prefix`), the first application source location
in the storage adapter, recognized `s3_error_code` (otherwise `unknown`),
optional `s3_http_status`, and bounded `transport_category` (`timeout`,
`canceled`, `tls`, `network`, or `unknown`). The separate `request_outcome` retains
the response code and ID at all diagnostic levels. No SDK message, raw URL,
object key, filename, response body, header or credentials enter either event.
Storage startup now records the actual `InitializeBucket` HeadBucket,
CreateBucket or verification branch as its cause origin rather than the shared
`bucketFailure` wrapper. Startup still fails closed; CORS remains
operator-managed, without automatic mutation. Other database, queue,
worker-HTTP and background-event cause locations and classifications
are outside this scoped storage increment; the separate portrait browser-report
slice below covers only observed direct PUTs.

The internal worker-result boundary also returns a fixed, safe
`invalid_worker_result` 422 message for `ErrInvalidState` and
`ErrInvalidArtifact` rather than forwarding wrapped `err.Error()` text.
These authenticated worker routes emit a bounded `worker_result_rejected`
WARN event (including at ERROR diagnostic level) with request ID, validated
available document/job/attempt IDs, and safe cause type/location. The Python
worker's `BackendClient._require_success` uses HTTP status and the validated
request-ID header, not the response message or error code; changing the
message therefore does not change its retry classification. Stale-attempt and queue-503 behavior is unchanged. For artifact completion,
only an explicit S3 `NoSuchKey` without a contradictory status proves a
missing required object and retains 422. An SDK-synthesized `NotFound` from a
`HeadObject` 404 triggers a one-byte ranged `GetObject` confirmation; a
successful GET proves presence, an explicit `NoSuchKey` proves absence, and
any other GET error remains uncertain. A generic 404 alone is **not** proof. Unknown or
contradictory 404, 403, timeout,
and other storage failures return safe `storage_unavailable` 503 without
marking the attempt complete or queuing transcription. A single owning
callback event has fixed `check_required_artifact`, known artifact kind,
allowlisted S3 code/status/transport category, request and claimed
job/attempt/document IDs. The service retains the SDK cause and earliest
storage-adapter origin, but logs no object key, URL or raw error. The worker
can retry the uncertain check; an actual missing result remains a rejected
worker result. No durable attempt is failed by this check alone.

### Scoped queue dispatch and reconciliation diagnostics

After an authorized mutation or internal completion has saved a durable job,
a failed enqueue retains the existing `queue_unavailable` 503 response and its
job/attempt identity. The one owning HTTP `operational_failure` includes the
request ID, `operation=enqueue_job`, authorized document ID where known,
`dispatch_state=durable_pending`, `retryable=true`, bounded queue category,
and earliest recorded application enqueue location. This does **not** mark the
job failed or undo a durable attempt. Partial follow-up and bulk-retry paths
identify the attempt whose enqueue failed; successful earlier enqueues are not
rolled back. Enqueue conflicts already treated as idempotent success remain so.
Where reviewed text or a recovered line is saved and the HTTP response remains
successful, the service emits one matching deferred-dispatch event instead of
also emitting an HTTP failure event. Reconciliation continues attempting other
pending jobs and emits one event per failed job/attempt with that attempt's
own cause location and document ID; background events do not invent request IDs.
The Asynq worker-delivery error handler emits one safe `dispatch_worker`
operational event with validated task identifiers and whether the worker
response is retryable. It does not log queue payloads, worker responses,
credentials, object keys, document content or raw dependency errors.
Queue status category is an allowlist (`timeout`, `canceled`, `transport`,
`unknown`); `retryable=true` on `durable_pending` describes dispatch recovery,
not the processing attempt's failure/retryability. Database failures inside reconciliation now have a separate bounded diagnostic
slice; queue startup/close, other worker-HTTP clients and background
attempt-failure parity remain future increments.

### Scoped worker callback and dispatch diagnostics

`/internal/v1` is protected by the internal-service token. Its job lookup and
input routes, state/heartbeat callbacks, artifact-output preparation, result
batches, completion, and Ollama admission use the existing authentication and
request-outcome boundary. For unexpected failures in the job callbacks,
`writeJobError` emits one `operational_failure` with a fixed operation derived
from the registered route template, request ID, and validated available
job/attempt/document IDs. The earliest available adapter or service call-site
cause is retained for `errors.Is/As`. Expected stale attempts remain 409 without
an operational event; invalid worker results retain their fixed safe 422
response and bounded rejection event. No change is made to durable attempts,
queue-503 follow-ups or the worker's retryability contract.

The Asynq worker-delivery HTTP boundary (`/v1/jobs/*`) now retains transport
causes and records a safe `worker_http_status` (when a response exists), bounded
`transport_category`, call-site origin and validated task/job/attempt/document
IDs in its single dispatch failure event. Worker 409/422 still signal
`asynq.SkipRetry`; other non-202 statuses and transport timeouts retain their
existing retry behavior. No worker response body, URL, payload, token, provider
output or document text is logged. The separate query-embedding and
missing-line OCR client slice below covers those two boundaries; portrait
validation is covered by its own slice. Discovery outbound clients are covered in the subsequent scoped increment;
broader database adapter cause-origin parity and other background diagnostics
remain future work.

### Query embedding and missing-line OCR worker HTTP (local increment)

The Go query-embedding client (`/v1/embeddings/query`) and draft line-OCR client
(`/v1/transcribe/line`) retain transport/request-construction/decode causes and
first application call sites. HTTP 422 is a rejected worker result, 401/403 is
worker authorization failure (not caller authorization), and 5xx, connection
failures and timeouts are worker unavailability. The HTTP owning boundary emits
one `operational_failure` with a fixed `operation`, bounded `worker_category`,
actual `worker_http_status` if received, genuine request ID, and available
authorized IDs. Semantic search still returns its existing safe
`semantic_search_unavailable` 503; worker rejection does not become a 422 for
the user or bypass search permissions. The Discovery confirmed-query use of
the same embedder retains its existing 503/504 response and explicit search
authorization and evidence checks.

For background line OCR, only a claimed draft's validated draft/attempt IDs
are available, not a fabricated document or request ID. After recording the
attempt outcome with the existing retryability, one bounded event at the draft
owner includes those IDs, retryability, worker category/status and cause
origin; rejected text retains non-retryable behavior, and unavailable workers
retain retryable behavior. An actual propagated request ID is logged only if it
is a valid UUID. Neither client logs search query, transcribed line, object
key, presigned source URL, worker payload/response body, service token or raw
dependency error, including at DEBUG. The separate Discovery outbound worker clients now preserve fixed operation,
HTTP status/category, first application call-site, and transport/read/decode
causes while keeping interpretation/proposal response contracts unchanged.
The suggestion HTTP owner emits one request-correlated operational event;
the legacy preview uses its existing error owner. Rejected worker HTTP
responses do not become caller validation or authorization failures. Auth,
session and admin-account request failures have fixed operation names with
existing adapter origins, without adding email, credentials or user IDs to
pre-authorization logs. Managed-user creation treats only the known
normalized-email unique index as `email_exists`; other unique violations
retain their PostgreSQL cause and return a safe infrastructure error. After a failed line-OCR source presign, the saved
draft's retryable outcome has one background event with draft/attempt IDs;
there is no fabricated request ID. Wider request-facing database adapters,
other background attempts remain deferred.

### Post-HTTP Discovery validation (scoped v0.0.8 increment)

After the authenticated worker returns HTTP 200 and its JSON has been decoded,
Go's assisted translation emits one `operational_failure` plus the usual
`request_outcome` for a safe `discovery_suggestions_invalid` 502. Fixed
`validation_stage`/`validation_reason` values are:
- `assisted_intent`: `invalid_shape` (form-intent envelope).
- `assisted_provenance`: `invalid_reference_date`, `invalid_worker_header`.
- `assisted_interpretation`: `invalid_shape` (decision-only legacy fields).
- `assisted_inspection`: `invalid_inspection` (call sequence, provenance,
  input, output or byte limit).
- `assisted_mapping`: `invalid_relationship_field`,
  `invalid_relationship_value`, `invalid_document_type`, `invalid_date_range`.

Supported but uncertain names, relationships, labels and context remain
editable proposal fields, not errors or document evidence. Invalid worker
transport/decode responses retain their separate worker-HTTP diagnostics.

The legacy preview's successful-parser Go checks likewise retain safe
`invalid_discovery_interpretation` 502 with one owning event:
`legacy_provenance/invalid_worker_header`,
`legacy_criteria/invalid_criteria` (deployed vocabulary, direction, text and
date checks), or `legacy_anchor/unquoted_phrase` (unsupported/time/self
warnings without a matching query phrase). Errors from Person permission or
candidate lookup occur later and do **not** become model-validation labels.
Unauthenticated and password-reset-blocked requests never call the worker;
no proposal authorizes a Person or automatically confirms a search. The event
uses the actual API request UUID and first Go validation call site, never
model/query values or the inspection payload. The pair is allowlisted again
at the HTTP logger (unknown pairs become `unknown/unknown`); only one
operational event is emitted for a 502. `errors.Is/As` retain the validation
sentinel and typed stage. Checks that fail inside either worker HTTP client's
response-body reading, duplicate-key checking or JSON decoding are **not**
post-HTTP Go validation; they remain worker-response failures. The legacy
preview's optional Person/relationship resolution and review actions, and
assisted proposals' semantic correctness or completeness, are not certified
by these labels. Inspection subchecks (including omitted batches, mismatched
model input/output and byte ceilings) share one `invalid_inspection` reason;
legacy criteria subchecks share `invalid_criteria`. Some mapping branches for
malformed relationship/type values are already rejected by the earlier
`assisted_intent/invalid_shape` guard; their later defensive reasons are
allowlisted but not independently reachable from a valid intent envelope.

### Startup migration and reconciliation database failures (local increment)

The one-shot `--init-db` and opt-in auto-init paths remain fail-closed. The
migration connector, advisory lock, schema and history inspections, baseline
and versioned transactions now retain the original database cause with the
first useful call-site. The owning startup failure emits **one**
`operational_failure` with a fixed migration operation, bounded `db_category`
(`database_unavailable`, `schema_refusal`, `migration_execution_failed`, or
`commit_uncertain`), allowlisted
`sql_state` or `unknown`, and a verified bundle version where available.
Unexpected schema/history shape is a refusal requiring manual review, not a
connection outage; an unsuccessful `Commit` is **uncertain**, not proof that an
upgrade applied or rolled back. Do not retry an uncertain upgrade without
inspecting database history. No advisory lock, migration SQL, history contents,
transactional boundary, or upgrade policy has been relaxed.

The reconciliation service distinguishes database failure in timeout expiry
from loading pending jobs. Each failure emits one bounded background event at
the reconciliation owner with its fixed operation, safe SQLSTATE and earliest
available store or service call-site. No request ID or job/attempt ID is
fabricated when a failed store query has not yielded a validated job; existing
per-attempt enqueue-failure events retain their identities. No raw PostgreSQL
error, connection string, SQL text/parameters or table content is logged.
Worker callback and storage failures retain distinct `operation` and
`storage_operation` fields; operational `method` uses the same allowlist as
`request_outcome` (unknown methods become `OTHER`). Migration and reconciliation
error strings are fixed and safe even if a caller accidentally formats the
error; `Unwrap` still retains the original cause for `errors.Is/As`.

### Scoped portrait browser observations (local increment)

Authorized portrait preparation returns an ephemeral `upload_attempt_id` UUID
alongside the existing portrait and thumbnail signed PUTs. It is not a job
attempt or proof that either PUT reached storage. The browser **requires** a
non-nil UUID before starting either PUT; older APIs without this field now
produce `invalid_response` (preserving a valid API request ID) rather than
uploading without correlation. Deploy compatible API and web versions together.

After authentication, `POST /api/v1/persons/:person_id/portrait-upload-failure-report`
checks current Person visibility and edit/share/own permission **before**
parsing the bounded 512-byte observation, examining portrait state, or looking
up the issued ticket. Only the issuing user may report against the Person.
Tickets expire within 15 minutes, are memory/capacity bounded, and accept at
most one observation per `portrait` or `thumbnail` PUT plus one uncertain
confirmation, with a global rate limit. A restart can lose observations.
The browser bounds each concurrent PUT to 90 seconds (for stored objects of
at most 2 MiB), then waits for both bounded outcomes. Timed-out or aborted
PUTs are **unverified**, not HTTP rejections or proved network failure.
It separately reports only an observed rejected fetch (`preflight_or_network`,
`fetch_rejected`) or an actual non-2xx storage response (`put`,
`http_rejected`, with its status) for each variant. A successful sibling is
never reported as failed. If both PUTs
succeeded but confirmation has an unknown transport/server/response outcome,
it reports `confirmation`, `confirmation_unknown` without a variant or status.
Known confirmation 4xx rejections do not masquerade as uncertainty. Portrait
report attempts settle or time out within 2.5 seconds before the original
upload error returns. A delayed, failed, aborted, or stalled report cannot
replace that error or loop. The upload helper supports an optional abort
signal and treats an observed `AbortError` as unverified, but the production
Person-creation presenter does **not** pass a route-lifecycle signal. Navigating
away therefore does not explicitly cancel its upload; the per-PUT 90-second
uncertain-outcome timeout remains the backstop. Do not interpret any browser
abort as proof a PUT failed to reach storage or that confirmation failed.

Accepted reports emit `client_observed_portrait_upload_failure` at every log
level with report request ID, Person and upload attempt IDs, fixed phase,
category, optional variant and browser-observed HTTP status. They do **not**
assert object absence or failed confirmation, change portrait state or CORS,
or contain signed URLs, image bytes, filenames, PUT headers, cookies, or raw
exception text. Inspect browser Network, RustFS and proxy logs to diagnose
unreported or direct-PUT failures; absent reports do not imply success.

### Portrait preparation and confirmation diagnostics (local increment)

After an authorized Person lookup, portrait preparation and confirmation retain
safe causes at the failing store, S3 adapter, or validator call site. One
`operational_failure` plus one `request_outcome` is emitted for a recognized
missing object (422) or infrastructure failure (503/500), with request and
Person IDs, fixed operation and variant, bounded category, recognized S3
code/status or validator HTTP status, and first useful application location.
Expected invalid image content, oversize images, authentication failures,
read-only users and missing/inaccessible Persons do **not** produce an
operational-failure event. Recognized S3 `NoSuchKey`/`NotFound` on inspection
retains `invalid_portrait` 422, `errors.Is(ErrInvalidPortrait)`, and its
underlying storage cause. S3 403, unknown or
contradictory 404, 5xx, presign failure and network/timeout errors instead
return `storage_unavailable` 503; worker 422 remains invalid image data, while
worker transport errors and all other validator statuses return
`portrait_validator_unavailable` 503. The portrait stays pending after these
failures; no failure falsely promotes it to available, and the editor can
retry. Errors are classified at the HTTP owner without a duplicate store log.
Signed validator URLs, object keys, worker bodies, raw dependency error text
and credentials are excluded at ERROR and DEBUG. CORS remains operator-managed.

- Never log raw `err.Error()` from an untrusted dependency, request bodies,
  document text, presigned URLs, bearer tokens, cookies, passwords, or worker
  response bodies. Static code locations and bounded identifiers are the
  preferred diagnostic trail.

## Python worker and durable failures

- Keep source validation separate from infrastructure/provider failures.
  Reject invalid sources before accepting an attempt where possible. Preserve
  exception causes with `raise ... from error` when translating exceptions.
- Log at the job/attempt boundary with operation, job ID, attempt ID, and a safe
  exception summary. The worker's `job_reporting.safe_log_summary` includes exception type,
  safe status/request ID when available, and up to eight worker-only source locations
  across at most three chained exceptions (including safe cause types). It does not
  include exception text, external frames, source lines, traceback arguments, or locals.
  A backend `X-Request-ID` is accepted only if it parses as a UUID. Do not log upstream
  response bodies, source content, or presigned URLs.
- Record background failure on the current durable attempt with `error_code`,
  a safe `error_message`, and explicit `retryable`. If reporting that failure
  itself fails, log the reporting failure with job and attempt IDs. Heartbeat
  failures must also be visible in logs; a missed heartbeat can ultimately
  time out the attempt.
- Transient transport, timeout, HTTP 408/429, and provider 5xx failures may be
  retried. Missing configuration and non-transient provider 4xx failures should
  not consume automatic retries. Automatic retries are capped at five attempts;
  an administrator may retry later after correction. Do not overwrite previous
  attempt or derived-version records.

## Svelte frontend

- Use the shared `ApiError` and `formatApiError` for HTTP failures. Display the
  server's safe message and valid request ID, or a safe fallback when the
  response is malformed or the error is not an `ApiError`. Never display raw
  exception objects, response bodies, tokens, or presigned URLs.
- TypeScript response types are not runtime validation. Check the shape of
  response fields before using security-sensitive signed URLs, upload
  preparation, or viewer data that drives client workflows. An unexpected
  successful payload is an `invalid_response` `ApiError`; preserve a valid
  `X-Request-ID` for support and do not echo malformed response content.
  Reserve 204 success for endpoints whose contract has no response body.
- Direct object-storage uploads may fail without an API request ID. When known,
  show the affected document or Person ID so support can find the operation;
  do not invent a request ID. Do not imply an uncertain upload confirmation
  definitely failed: the server may already have saved a durable job.

## When changing a failure path

Test the success path and the relevant invalid-input, authorization, dependency,
and retry cases. Check that the user sees a safe reason/reference, the admin can
trace an operational failure to the relevant request or job attempt and code
location, and no secret or source content appears in logs or responses. Add only
the fields needed for that slice; avoid broad logging or exception rewrites.
