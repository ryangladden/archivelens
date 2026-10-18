# Archive Lens server

This directory contains the Go control plane for Archive Lens. It owns PostgreSQL,
object-storage access, queue submission, the public API, and the worker callback API.

## Current processing path

The implemented slice accepts supported images, PDFs, and typed documents:

1. `GET /api/v1/auth/setup` reports whether the installation has no users.
2. `POST /api/v1/auth/register` atomically creates and signs in the first local user;
   the endpoint closes after that account exists.
3. `POST /api/v1/auth/login` establishes an HTTP-only session.
4. `POST /api/v1/documents` creates document metadata and ownership.
5. `POST /api/v1/documents/{id}/upload` issues a pre-signed PUT request.
6. The browser uploads directly to object storage with the returned headers.
7. `POST /api/v1/documents/{id}/upload-complete` validates the stored object and creates a durable artifact job and attempt.
8. Workers report state, heartbeats, artifacts, and completion through `/internal/v1`.
9. The public processing, artifact, and transcription endpoints expose the result to the frontend.
10. Transcription completion creates normalization work through external Ollama;
    segmentation then creates overlapping windows from normalized spans.

The public API also supports pending user correction proposals, reviewed OCR text
corrections, direct OCR text edits for editors/owners, and confirmed missing-line
recovery. See the [API design](../../docs/api-design.md) for request contracts and
authorization rules.

Retryable worker failures create a new durable job attempt and are re-enqueued up
to five attempts. The original job ID remains stable across those attempts.

Database migrations are explicit and must run before the server starts. The server
does not create or alter schema during startup.

The worker queue payload contains only `job_id`, `attempt_id`, and `document_id`.
It never contains database or object-storage credentials.

Public errors carry safe codes/messages and `X-Request-ID`. Operational logs
record request context and code locations without raw dependency messages. See
[error handling and logging](../../docs/error-handling-and-logging.md).
