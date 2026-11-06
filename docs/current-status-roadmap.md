# Current status and roadmap

Reviewed 2026-11-05 against the current source tree. Code, migrations, tests, and deployment files are the executable source of truth; detailed contracts are linked below. This page summarizes available capabilities and remaining product/verification work.

## Implemented

| Area | Current behavior |
| --- | --- |
| Accounts and permissions | Password accounts and cookie sessions; first-user administrator bootstrap; resource-scoped Document and Person permissions; protected admin account/job tools. |
| Documents and Persons | Paginated/searchable libraries, ordered image/PDF/typed-document uploads, editor-authorized document type/date/location changes, author/mention links, portraits, Person profiles, gender-aware reciprocal relationships, and optional private relationship-to-you values set on Person creation. Confirmed document-name aliases are user-scoped and searchable in the Persons library. |
| Processing | Attempt-scoped artifacts, PDFium page-aware PDF text extraction with OCR fallback, continuous TXT/Markdown/RTF views, PaddleOCR, review-preserving normalization, 375-token/100-overlap segmentation defaults, layered segment classification, and independently retryable segment embeddings. Historical runs are retained. |
| Review | Two-pass Ollama OCR correction and mention proposals (with relationship/location mentions retained), reviewable OCR correction options, direct authorized text edits, and editor-confirmed inline Person tags on PDF text or OCR transcription. An editor may change an accepted tag's Person; confirmed name variants become the reviewer's private alias candidates. Saved missing-line OCR drafts and re-transcription with optional carry-forward of confirmed recovered lines are available. Model output never silently overwrites source text or assigns a Person. |
| Search | Separate exact, optional trigram-fuzzy, and semantic modes. Permission checks are inside retrieval SQL. Semantic search uses version/profile-matched vectors and HNSW; it does not silently fall back to lexical search. A preliminary service-only Discovery interpreter, Go validation/permission-scoped Person resolution, and a feature-gated interpretation-only API preview exist; the preview is off by default. Exact relationships and a versioned broad family/relative class can be normalized without resolving identity. Standalone, unused Go Phase 0 helpers have synthetic tests for best-passage scoring, tiering, initial authorized-input candidate quotas and fail-closed, unconfigured profile calibration, date precision/ranges, unconnected UTC-relative calendar resolution, bounded page unions, structural result-card checks, and strict parsing for a future search request; they do not query documents or establish model-quality calibration. The Phase 0 design has been reviewed, not released: no structured retrieval or public Discovery search mode exists yet. |
| Viewer | Document title and metadata in a reusable Details menu; collapsible Persons, Transcription, Classification, and Processing details sections; contained lists and overlay action menus. The same menu component is used by Person details. |
| Deployment | Development Compose includes the Go API, Svelte web app, Python worker, PostgreSQL/pgvector HNSW, Valkey and RustFS; Tika is opt-in for PDF comparison. Ollama is externally managed. A separate NVIDIA worker image/Compose override is available. |

## Remaining product work

1. **Processing reliability tests:** broaden lifecycle coverage for worker loss, timeout/reconciliation, cancellation, renewal loss, long-running jobs, and duplicate dispatch. Existing lease and retry behavior is implemented; this is additional failure-path verification.
2. **Semantic retrieval coverage:** add pagination, failed-revision cases, and production-like HNSW/index-plan tests. Existing PostgreSQL tests cover permissions, revocation, active revisions, and embedding-profile matching.
3. **Suggestions:** implement review workflows for location suggestions and user proposals for document date/location. Inline transcription correction remains OCR-specific until text anchoring for Tika/continuous text is designed.
4. **Processing history and observability:** expose attempt history, timestamps, segment/vector counts, and a safe detailed failure view where useful. The current document panel summarizes stage status and latest job metadata.
5. **Collaboration, collections, and audio:** these require explicit resource-scoped authorization, permissions-aware retrieval, and separate source/navigation contracts.
6. **Discovery search:** Queries such as “letters from my brother” can be interpreted internally, but are not yet turned into relationship filters or search results. The [Discovery plan](discovery-search-plan.md) and [draft search-result contract](discovery-result-contract.md) cover a planned Collections → Discovery screen, two-lane structured/segment-ANN retrieval, explainable per-document rankings and page coverage, relative dates, and private saved-result snapshots. Collections, public Discovery search, structured filters, fusion, saved searches, and summaries are not implemented. Existing exact/fuzzy/semantic modes remain distinct.
7. **Inline Person tagging verification:** PDF text, OCR transcription overlays, and continuous typed-document text now expose context-menu tagging actions anchored to a current normalized span and offset. Accepted tags link to Person profiles; details show tagged-reference counts and page links; pending Person suggestions can be rejected inline or in the Persons details. Direct right-click on PDF and OCR Person highlights opens their review or tag actions, and reference links navigate to the specific accepted occurrence where it can be anchored exactly (OCR markers, PDF.js highlights, or unique typed-document text). Ambiguous/unmatched text is not guessed. Verify context-menu behavior, exact reference navigation, and highlight placement in a browser against digital PDFs, scanned/handwritten PDFs, handwritten images, and typed documents. Ambiguous PDF text is deliberately skipped; no character boxes are available for names drawn directly on an OCR image.

## Operational verification still required

- The regular CPU worker is supported. The host lacks Python test dependencies; targeted OCR and normalization unit tests pass using the worker image. Full Python tests and a new-image typed-document conversion smoke test remain to be rerun. The development Docker daemon is available, but a successful image build alone does not establish OCR accuracy or GPU residency.
- Responsive CSS guards now reserve space for the Person back link and place the collapsed account menu inside the viewport; the photo label wraps its Optional marker. The current test suite has no real-browser viewport harness, so these visual fixes were not screenshot-verified.
- NVIDIA execution requires a compatible NVIDIA driver and NVIDIA Container Toolkit and remains host-dependent.
- Full-document classification should be monitored against representative large documents and current Ollama timeouts; synthetic and segment-level tests do not establish that every large live job will complete. The OCR two-pass model no longer supplies offsets: the worker anchors exact Person and correction quotes only when unique within the original target span and its chunk. Previously completed normalization attempts are not automatically regenerated. Check `ollama ps` during real 8192-context inference on an 8 GB GPU; a model-list check while idle cannot establish whether it offloads.
- Use direct Jev only after rotating any previously exposed API key.

## References

- [Document processing](document-processing.md)
- [Search design](search-design.md)
- [Discovery search plan](discovery-search-plan.md)
- [Model providers](model-providers.md)
- [Deployment](deployment.md)
- [Processing reliability follow-ups](processing-cleanup-plan.md)
