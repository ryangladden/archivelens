# Worker protocol

The worker protocol defines how the Go backend schedules work and how Python workers report results.

## Job lifecycle

```text
queued → dispatching → accepted → running → succeeded
                         │           ├── failed
                         │           ├── cancelled
                         │           └── timed_out → retry scheduled
                         └──────────── rejected → cancelled
```

The persisted job states are `queued`, `dispatching`, `accepted`, `running`, `succeeded`,
`failed`, `cancelled`, and `timed_out`. A rejection is a worker response that causes the
backend to persist a terminal state; `rejected` is not itself a database job state.

Jobs have stable IDs, while every attempt has a unique ID and monotonically increasing attempt
number. `accepted` means the worker accepted responsibility for the attempt; `running` means
processing began. Every state update, heartbeat, result batch, and completion request identifies
the attempt so an earlier attempt cannot modify a newer one.

## Interaction

The backend queues a job and sends the worker the job type, job ID, attempt ID, and document
ID. Artifact and transcription dispatch details include ordered pre-signed object-storage requests.
Normalization and segmentation obtain structured source spans from
`GET /internal/v1/jobs/{job_id}/input`; they receive no database or object-storage credentials.
The input includes the source transcription method so Tika text can use a typed-text
normalization prompt without transcription-correction suggestions. The backend rejects such
suggestions for Tika attempts, and the public suggestion response excludes any older ones.

The private Python worker exposes these authenticated dispatch endpoints:

```text
POST /v1/jobs/artifacts
POST /v1/jobs/transcription
POST /v1/jobs/normalization
POST /v1/jobs/segmentation
```

Each accepts `job_id`, `attempt_id`, and `document_id`, resolves the current dispatch details
from the backend, and safely resumes duplicate delivery for the same current attempt. Artifact
jobs validate every source before returning `202 Accepted`.

The worker also provides authenticated `POST /v1/validate/person-portrait` for the Go API.
It receives a short-lived pre-signed read URL and expected dimensions, validates the stored
portrait or thumbnail, and returns success without exposing worker credentials or storage
access to the browser.

The worker also provides authenticated `POST /v1/transcribe/line` for the Go API's missing-line
review flow. The public API first stores a durable line-OCR draft and returns `202 Accepted`; a
Go background processor claims it, signs a short-lived `transcription_source` URL, and sends
four normalized relative corner points to the worker. The worker validates the PNG,
perspective-crops the selection, and returns OCR text only. The background processor stores the
result for later review, with bounded retries and lease recovery. The worker does not write
document data; the user must confirm the draft before the backend changes transcription and
rebuilds segmentation.

After accepting an attempt, the worker marks it running, starts heartbeats, performs the work,
submits results, and reports completion. After conversion and rendering determine the page count, an artifact
worker requests attempt-scoped upload URLs from `/internal/v1/jobs/{job_id}/artifact-outputs`.
Paginated typed documents request an attempt-scoped normalized PDF. Continuous TXT, Markdown,
and RTF documents request `continuous_html` and `extracted_text` instead, without PDF conversion.
Tika-readable PDFs request an
`extracted_text` artifact and omit page previews; PDFs with no meaningful Tika body and image
documents request contiguous preview/transcription-source pairs. The backend verifies the
thumbnail and exactly one valid continuous-text/PDF-text/OCR output mode before marking the stage successful.
Successful completion creates the next
durable job in this order:

```text
artifacts → transcription → normalization → segmentation
```

The backend monitors the Asynq queue and dispatches queued jobs to the matching worker endpoint.
A periodic reconciler redispatches durable queued jobs, including jobs that could not be
enqueued during a temporary Valkey outage. The backend owns durable job state and attempt
records. A retry reuses the stable job ID, creates a new attempt ID, and uses a distinct queue
task ID. If dispatch of a retry created by a worker's failed-state update is unavailable,
the state-update endpoint returns `503 queue_unavailable` with a request ID. The failed
attempt and new retry remain durable; operators can use the request ID to find the job and
attempt IDs in server logs.

## Reliability

Workers send `POST /internal/v1/jobs/{job_id}/heartbeat` for the active attempt. Accepting or
starting work establishes a three-minute expiry, and each valid heartbeat extends it. The
reconciler locks and rechecks the current attempt before expiring it, marks the attempt timed
out, marks attempt-scoped derived versions failed, and creates a new durable attempt when the
automatic five-attempt limit has not been reached. A late heartbeat or completion from an old
attempt is rejected as stale.

Administrators may manually retry failed jobs individually or in bulk. Automatic failures
remain capped at five attempts; a manual retry after that limit creates the next numbered
attempt on the same stable job. Manual retry never overwrites an earlier attempt or derived
version.

Transcription and normalization batches include the expected total span count and are stored
against an attempt-scoped version. Transcription completion requires exactly the expected
contiguous ordinals. Normalization completion requires one normalized result for every source
span. Segmentation batches include the expected segment count; the backend validates source
span boundaries and reconstructed content, then requires contiguous segment ordinals before
completion. Failed-attempt results cannot satisfy a later retry.

Retryability is explicit on failed attempts. Transport failures, timeouts, HTTP 408/429, and
provider server errors may be retried automatically. Missing configuration and non-transient
provider 4xx responses fail once and require correction before an administrator retries them.

Worker endpoints require the worker-service bearer token; backend internal endpoints require the
internal-service bearer token. Backend HTTP responses carry `X-Request-ID`; workers preserve valid
IDs in safe failure reports so admins can correlate worker logs with backend logs. Worker dispatch
request IDs, explicit cancellation delivery, and a separate idempotency-key header remain planned.
Current idempotency is based on stable job IDs, current
attempt IDs, deterministic object keys, unique attempt-scoped versions, and upserted result
identities. Partial artifacts are retained after failed or timed-out attempts and may be
replaced or reused by a later attempt.

See [error handling and logging](error-handling-and-logging.md) for safe worker
summaries, durable failure fields, and support references.
