# Current status and roadmap

Reviewed 2026-10-24 against the current source tree. Code, migrations, tests, and deployment files are the executable source of truth; detailed contracts are linked below. This page summarizes available capabilities and remaining product/verification work.

## Implemented

| Area | Current behavior |
| --- | --- |
| Accounts and permissions | Password accounts and cookie sessions; first-user administrator bootstrap; resource-scoped Document and Person permissions; protected admin account/job tools. |
| Documents and Persons | Paginated/searchable libraries, ordered image/PDF/typed-document uploads, metadata, author/mention links, portraits, Person profiles, and gender-aware reciprocal relationships. |
| Processing | Attempt-scoped artifacts, Tika PDF text extraction with OCR fallback, continuous TXT/Markdown/RTF views, PaddleOCR, review-preserving normalization, 375-token/100-overlap segmentation defaults, layered segment classification, and independently retryable segment embeddings. Historical runs are retained. |
| Review | Reviewable OCR correction options, direct authorized text edits, Person/relationship suggestions, saved missing-line OCR drafts with confirmation, and re-transcription with optional carry-forward of confirmed recovered lines. Model and spellcheck output never silently overwrites source text. |
| Search | Separate exact, optional trigram-fuzzy, and semantic modes. Permission checks are inside retrieval SQL. Semantic search uses version/profile-matched vectors and HNSW; it does not silently fall back to lexical search. |
| Viewer | Document title and metadata in a reusable Details menu; collapsible Persons, Transcription, Classification, and Processing details sections; contained lists and overlay action menus. The same menu component is used by Person details. |
| Deployment | Development Compose includes the Go API, Svelte web app, Python worker, PostgreSQL/pgvector HNSW, Valkey, RustFS, and Tika. Ollama is externally managed. A separate NVIDIA worker image/Compose override is available. |

## Remaining product work

1. **Processing reliability tests:** broaden lifecycle coverage for worker loss, timeout/reconciliation, cancellation, renewal loss, long-running jobs, and duplicate dispatch. Existing lease and retry behavior is implemented; this is additional failure-path verification.
2. **Semantic retrieval coverage:** add pagination, failed-revision cases, and production-like HNSW/index-plan tests. Existing PostgreSQL tests cover permissions, revocation, active revisions, and embedding-profile matching.
3. **Suggestions:** implement review workflows for location suggestions and user proposals for document date/location. Inline transcription correction remains OCR-specific until text anchoring for Tika/continuous text is designed.
4. **Processing history and observability:** expose attempt history, timestamps, segment/vector counts, and a safe detailed failure view where useful. The current document panel summarizes stage status and latest job metadata.
5. **Collaboration, collections, and audio:** these require explicit resource-scoped authorization, permissions-aware retrieval, and separate source/navigation contracts.
6. **Natural-language search and ranking:** query parsing, structured filters, hybrid ranking, and summaries remain planned. Exact/fuzzy/semantic modes are distinct and implemented.

## Operational verification still required

- The regular CPU worker and full Python test suite are supported; all 157 Python tests pass on the host. The Docker daemon was unavailable during the latest review, so typed-document conversion inside the built worker image was not re-smoke-tested; Compose configuration and host LibreOffice conversion tests pass.
- Responsive CSS guards now reserve space for the Person back link and place the collapsed account menu inside the viewport; the photo label wraps its Optional marker. The current test suite has no real-browser viewport harness, so these visual fixes were not screenshot-verified.
- NVIDIA execution requires a compatible NVIDIA driver and NVIDIA Container Toolkit and remains host-dependent.
- Full-document classification should be monitored against representative large documents and current Ollama timeouts; synthetic and segment-level tests do not establish that every large live job will complete.
- Use direct Jev only after rotating any previously exposed API key.

## References

- [Document processing](document-processing.md)
- [Search design](search-design.md)
- [Model providers](model-providers.md)
- [Deployment](deployment.md)
- [Processing reliability follow-ups](processing-cleanup-plan.md)
