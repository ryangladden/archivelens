# Processing cleanup: remaining work

This tracks the cross-stack review following document search, embedding, classification,
and worker serialization. Keep changes in small, tested slices; the working tree contains
uncommitted feature work. Do not delete historical runs or weaken permission checks.

## 1. Durable inference admission (highest priority)

Ollama-bound stages now request admission from the Go internal API. Go exclusively
owns the Valkey lease shared across worker replicas, with owner checks, renewal,
expiry, and release; Python has no Valkey dependency. Remote OpenAI/Jev stages do not wait. Waiting
attempts remain `accepted` and heartbeat, becoming `running` only after admission.
`CompleteSegmentation` still creates classification and embedding jobs at once.

Follow up with end-to-end tests of restart/worker loss, renewal failures, cancellation,
multiple worker replicas, and long jobs. A waiting attempt is `accepted`, not `queued`;
if queue-only reporting matters, move admission into durable dispatch rather than
marking the worker attempt accepted. Query embeddings can time out at the API while
waiting behind a long Ollama job. A naive Asynq concurrency setting is insufficient
because dispatch returns on FastAPI acceptance, not completion.

## 2. Processing state and retries

`RetryFailed` and `RestartFailed` in `apps/server/internal/jobs/postgres.go` now
share one atomic `requeueFailed` transition (the bounded five-attempt policy is
retained). PostgreSQL integration tests cover failed and timed-out states, exhaustion,
stale attempts, restart numbering, and document-state updates for all six stages.
Timeout/reconciliation paths still change the same states independently; cover
duplicate dispatch, cancellation, and worker loss with integration tests before
consolidating those paths.

## 3. Focused module boundaries

* `workers/python/archive_worker/main.py`: keep HTTP routes and authentication there;
  move stage execution into stage modules with one shared lifecycle owner. Do not
  introduce a generic provider hierarchy: existing normalization, classification,
  and embedding providers have different contracts.
* `apps/server/internal/jobs/postgres.go`: split persistence by stage and review
  operations within the existing `jobs` package; maintain document-level transaction
  ordering and lock order.
* `apps/web/src/routes/documents/[id]/+page.svelte`: split cohesive viewer and review
  interactions into tested components/state helpers, preserving existing permission
  guards and keyboard/overlay behavior. Navigation to spans/references/suggestions
  now shares `viewer-marker.ts`, avoiding URL-derived IDs in CSS selector syntax;
  suggestion grouping also lives in the tested `document-suggestions.ts` helper.
  Pure OCR availability and status rules now live in `document-viewer-model.ts`;
  re-transcription and Person refresh requests live in `document-viewer-presenter.ts`.
  The correction draft type and Unicode-aware selected-word calculation live in
  `document-suggestions.ts`; measured page aspect is in `viewer-pages.ts`.
  The route retains reactive state, DOM navigation, and user interactions. The
  remaining page orchestration still needs decomposition.

## 4. Search integration coverage

The SQL in `apps/server/internal/documents/postgres.go` enforces authorization inside
semantic candidates. PostgreSQL tests now cover exact/fuzzy search with distinct
owners, revoked permissions, superseded normalization, and reviewed text, plus
semantic retrieval with grants/revocations, superseded normalization and segmentation,
and model-version matching. These use isolated temporary tables and exercise the
production queries (not HNSW index-plan behavior). Still cover semantic pagination,
failed revisions, and ANN index behavior with production-like indexes before
simplifying the SQL. Ensure inaccessible snippets never leave the database query. Keep exact/fuzzy/semantic labels separate.

## 5. Outbound request diagnostics

`httpx` INFO request logging included full presigned artifact URLs. The Python worker
now suppresses `httpx`/`httpcore` INFO logs and has a regression test. When adding
outbound clients, log method/status and sanitized path only; never log request bodies,
Authorization headers, or signed query strings.

No new direct dependencies were needed for the first cleanup slice. After each slice,
run Go tests, Python tests, web checks, and `git diff --check`.
