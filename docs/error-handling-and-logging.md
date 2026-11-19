# Error handling and logging

These are the conventions for the current Go API, Python worker, and Svelte
frontend. Keep error details useful to operators without exposing document
content, credentials, or implementation details to users. See
[API design](api-design.md) for the public routes and
[worker protocol](worker-protocol.md) for durable attempts and retries.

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
  line, and function only), error types, SQLSTATE, SQL statement position,
  network operation, or timeout/cancellation category. Internal job failures
  also include validated document, job, and attempt IDs when available. Panic
  recovery logs the panic type and code trace and returns a generic 500.
  Startup, queue-dispatch, and readiness failures have equivalent safe
  operational logs. Reconciliation emits a separate structured safe event per failed job/attempt
  so a failure in one enqueue does not hide identifiers for the others.
- A lower-level operational failure mapped to a client error, such as an invalid
  stored upload or portrait, still needs a safe diagnostic event with its
  request/resource ID and cause origin. Avoid duplicate routine logs for
  expected 4xx errors.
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
