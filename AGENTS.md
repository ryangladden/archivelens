# Archive Lens contributor guidance

## Project shape

Archive Lens is split into a Go control plane and Python processing workers.

- `apps/server` is the Go API, authentication layer, job store, Asynq dispatcher, PostgreSQL client, RustFS client, and public API.
- `apps/web` is the Svelte frontend.
- `workers/python` contains stateless workers. Workers communicate with the Go API through authenticated internal HTTP endpoints and use pre-signed object-storage URLs. They must not connect directly to PostgreSQL, Valkey, or RustFS with service credentials.
- `deploy/compose.dev.yaml` runs the development stack: PostgreSQL/VectorChord, Valkey, RustFS, Adminer, Valkey Admin, the API, the Python worker, and the frontend. Tika is opt-in for PDF extraction comparisons (`pdf-compare` profile).
- `docs` is the architecture and protocol source of truth. Read `docs/overview.md`, `docs/document-processing.md`, `docs/worker-protocol.md`, and `docs/data-model.md` before changing processing behavior.

## Error handling and logging

Follow [`docs/error-handling-and-logging.md`](docs/error-handling-and-logging.md)
for all three stacks. Keep public errors safe and stable, return/propagate request
IDs, and include resource or job/attempt IDs when a request ID is unavailable.
Log operational failures with safe code locations and identifiers, not raw
dependency errors, request/response bodies, document content, credentials, or
pre-signed URLs. Preserve error causes for classification, distinguish expected
user errors from infrastructure failures, and record background failures on
their durable attempt with explicit retryability. Test failure and authorization
paths when changing behavior.

## Current processing slice

The implemented visual path supports ordered images, PDFs, and typed documents:

```text
upload → artifacts → transcription → normalization → segmentation
```

Artifact processing creates a thumbnail and branches for PDFs, paginated typed documents,
and continuous text documents. DOC, DOCX, ODT, and FODT are converted with headless LibreOffice
to an attempt-scoped normalized PDF. TXT, Markdown, and RTF receive a sanitized, attempt-scoped
HTML view and extracted text without PDF conversion; RTF uses LibreOffice HTML conversion.
PDFium extracts page-aware text and line geometry from PDFs, storing an attempt-scoped
extracted-text artifact and only a first-page thumbnail when text is available. The browser
uses PDF.js to view the PDF, while PDFium text becomes `text_block` spans for normalization,
segmentation, and reviewable Person suggestions. If PDFium returns no meaningful text on a
page, it renders per-page previews and transcription sources and PaddleOCR runs on CPU. Images use the per-page preview and PaddleOCR
path. Transcription versions, spans, pages, and page-span links are stored in PostgreSQL.

Normalization uses deployment-configured providers (Ollama by default); Compose does not manage Ollama. It produces versioned normalized spans and reviewable suggestions. Segmentation creates overlapping whole-span windows, after which classification and embeddings run as independent versioned stages. Exact/fuzzy and indexed semantic search are separate from the gated, confirmed `/api/v1/discovery/query` search, which ranks permission-checked document evidence and can use exact, profile-matched context similarity. Assisted interpretation proposes editable criteria only; users must explicitly confirm before document search. Older interpretation/diagnostic previews and the separately gated taxonomy and Person pilots do not grant general `/api/v1/discovery/search` or Person/ANN cursor delivery. Audio remains future work. For verified feature status and remaining operational/test work, see [`docs/current-status-roadmap.md`](docs/current-status-roadmap.md).

## Database migrations

Migrations are explicit and ordered in `apps/server/migrations`. The current latest migration is
`000041_secondary_classification_scores.up.sql`. The existing development database has
received 000034–000041 in order after 000033; migrations 000038–000041 were verified there. Other existing databases must verify and apply their unapplied migrations in order. Migration 000037 adds
optional keyed rank-witness schema and retires older classified windows; migration 000038 adds
only optional 15-minute sealed taxonomy mapping storage. Neither schema alone proves ranking or
authorizes a page. The window store remains internal; these migrations alone do not enable any route. Migration 000039 adds embedding-space identity; 000040 adds classification taxonomy manifests and backfills historical label coverage; 000041 persists secondary candidate scores and removes historical secondary-label completeness claims that cannot be reconstructed. The ordered set through 000041 has passed isolated disposable PostgreSQL integration tests and is now applied to the existing development database. The development API, worker, and web were rebuilt/restarted in development after explicit approval. API and worker read the same read-only taxonomy file and report matching hash `64b501cad307ce0122c58047066890ee21044a4a72d47cdd7b64a6db0f00d7fd`; all three service health checks passed. Legacy classification-only fields were removed locally from the untracked provider-routing file; provider routing and credentials remain worker-side and uncommitted. The full Python suite passes on the worker's supported Python 3.11 runtime; local Python 3.10 runs are incompatible with the worker's use of `asyncio.timeout`. The separately gated development taxonomy pilot is not the general `/api/v1/discovery/search` route or a production release.
Compose mounts initialize only fresh volumes.

Compose mounts every current migration for a fresh PostgreSQL volume. Any existing database must apply only its unapplied migrations in order; development is verified through 000041. Do not assume that changing the mounted init files migrates an already-initialized volume.

## Discovery handoff

Read [`docs/discovery-agent-handoff.md`](docs/discovery-agent-handoff.md) for the current boundaries. For confirmed-query retrieval and assisted proposals follow [`docs/discovery-query-v1-spec.md`](docs/discovery-query-v1-spec.md) and [`docs/discovery-assisted-criteria-alpha-spec.md`](docs/discovery-assisted-criteria-alpha-spec.md). The older [`Discovery search plan`](docs/discovery-search-plan.md), [`execution plan`](docs/discovery-execution-plan.md), [`general result contract`](docs/discovery-result-contract.md) and [`classified-window witness proposal`](docs/discovery-classified-window-witness-proposal.md) are historical/deferred guidance for their respective internal paths, not instructions to wire those paths into confirmed query. There is no general `/api/v1/discovery/search` route; generic classified pages and Person- or ANN-dependent cursors remain blocked.

## Worker and PaddleOCR rules

- Keep worker jobs idempotent. A stable job ID may receive multiple attempt IDs, and transcription batches may be resent.
- Preserve typed originals and keep converted normalized PDFs attempt-scoped.
- Set PaddleX cache variables before importing `paddleocr`. The worker uses writable `/tmp` paths through `PADDLE_PDX_CACHE_HOME`, `PADDLEX_CACHE_DIR`, `PADDLE_HUB_HOME`, and related environment variables.
- The worker image must include the OpenCV runtime libraries installed in `workers/python/Dockerfile` (`libgl1`, `libglib2.0-0`, `libsm6`, `libxext6`, `libxrender1`, and `libgomp1`).
- Workers validate source content before accepting an attempt, heartbeat long-running work, report structured results through `/internal/v1`, and never expose a database connection.
- Background processing failures are recorded against the attempt. Retryable failures create a new durable attempt, up to five automatic attempts, and enqueue it through the appropriate queue. An administrator may create a later numbered attempt manually on the same stable job after correcting the failure.

## Useful commands

Run from the repository root:

```bash
make server-test
make web-check
make dev-app
# Or apply the full ordered migration set to an empty database:
make migrate-up
```

For an existing database, apply only unapplied migrations in order using the
individual migration targets defined in the root `Makefile`.

For Python worker syntax checks:

```bash
cd workers/python
python -m compileall -q archive_worker
```

When Docker is available, rebuild the worker after changing its dependencies, Dockerfile, or cache configuration:

```bash
docker compose -f deploy/compose.dev.yaml up -d --build python-worker
```

## User authorization

Treat questions and problem reports as conversation, not permission to act. A question about whether or how to change something (including phrasing such as “Can you change this?” or “Should we do this?”) authorizes discussion and recommendations only. Do not edit files, run state-changing commands, commit, deploy, restart services, or otherwise make changes unless the user gives a clear imperative or explicit approval to proceed. When intent is ambiguous, answer the question and ask before acting. If the user asks to compare options or think through a decision, stay in discussion mode until they choose or authorize an action.

## Change conventions

- When the user authorizes commits, commit verified, coherent increments frequently instead of accumulating a large uncommitted batch. Stage only files relevant to the increment; inspect the staged diff and preserve unrelated user edits. Do not commit without explicit authorization, and never treat authorization to commit as authorization to deploy or restart services.
- Preserve user edits and prior transcription versions. A new model or configuration creates a new version; it must not overwrite earlier machine output or user-owned span content.
- Keep public API authentication and authorization in the Go API. Worker endpoints use service credentials and are not a second public API.
- Keep object keys deterministic where the processing contract specifies them.
- Add or update a migration for schema changes; do not edit an already-applied migration as a substitute.
- Do not commit secrets, model credentials, or generated caches.
