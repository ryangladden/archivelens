# Processing reliability follow-ups

Reviewed 2026-10-24. The work below is targeted verification of implemented behavior, not an architectural refactor plan. Do not change stage or permission semantics without updating the API/worker contracts.

## Admission and lifecycle tests

Ollama-bound normalization, classification, segment embeddings, and semantic query embeddings request admission from the authenticated Go internal API. Go owns the owner-checked Valkey lease; Python has no Valkey connection. Lease expiry is 60 seconds and renewal runs every 10 seconds. Waiting attempts stay accepted and heartbeat; loss fails closed. OpenAI-compatible and direct Jev requests bypass this shared lease.

Asynq dispatch concurrency alone cannot serialize model work because the dispatch handler completes when the Python worker accepts the job. Keep the Go lease as the cross-replica control. Expand lifecycle tests for worker loss, timeout/reconciliation, cancellation, renewal failure, long jobs, and duplicate dispatch.

## Retry and reconciliation tests

`RetryFailed` and `RestartFailed` share `requeueFailed` and `markRetryQueued`, preserving the five-attempt automatic limit and durable job/attempt history. PostgreSQL tests cover retries, restarts, stale attempts, exhaustion, and processing-state updates. Bulk retry responses now report durable partial progress; reconciliation failures log each failed job/attempt with safe identifiers.

Extend integration coverage for timeout reconciliation, cancellation, worker disappearance, and duplicate dispatch across replicas. Do not collapse distinct stage-specific persistence paths without a concrete correctness or maintainability benefit.

## Search test follow-up

Search SQL enforces Document permissions inside exact/fuzzy and semantic retrieval. PostgreSQL tests cover exact/fuzzy access grants/revocations, reviewed/latest normalized text, semantic permissions/revocation, active normalization/segmentation, and embedding-profile matching. Add semantic pagination, failed-revision cases, and production-like HNSW index-plan testing; never replace permission-constrained retrieval with global top-k followed by application filtering.

## Module boundaries

The Python worker has extracted stage, backend, provider, OCR, typed-document, segmentation, classification, embedding, and reporting modules; `main.py` remains the HTTP/job orchestration boundary. Go stage persistence remains in the `jobs` package, with focused files for independent stage operations. The document viewer route delegates pure model/presentation behavior to `document-viewer-model.ts`, presenter modules, and reusable Svelte components. Continue only with cohesive, tested boundaries; avoid broad moves or generic abstractions.

## Verification

Run the relevant focused Go, Python, and web tests for each change, then the full applicable suite and `git diff --check`. The latest local review passed all 157 Python tests, 155 web tests, Svelte diagnostics, and the production web build; the Docker daemon was unavailable for worker-image smoke tests.
