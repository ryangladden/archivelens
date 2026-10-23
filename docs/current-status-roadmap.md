# Current status and roadmap

Baseline reviewed 2026-10-17 against repository revision `86029a6`; processing and re-transcription status updated after `95f3ada`. This is the working
status page for implementation planning. The Go routes, migrations, Python worker,
and Svelte screens define current behavior; detailed contracts remain in the linked
design documents. The source review did not run tests or repeat browser-based visual
checks, so the visual items in the bug ledger remain marked for recheck.

## What works today

| Area | Current behavior |
| --- | --- |
| Accounts | First-user bootstrap, cookie sessions, password reset, administrator account management. |
| Documents | Paginated list, supported images/PDFs/typed files, ordered directory upload, metadata and author/mention associations. |
| Persons | Paginated/searchable list, optional cropped portraits, Person detail pages, controlled gender-aware reciprocal relationships. Document Person/relationship suggestions are matched against the user's accessible Persons and each author's accessible relationships, with links, name-prefilled creation, and optional author-specific relationship creation. |
| Processing | Artifacts, Tika text extraction, PDF.js viewing, OCR fallback, normalization, segmentation, and segment-level Jev theme/emotion classification (requires configured Jev key). Heartbeat expiry, durable retry, and admin retry are supported. The viewer lists segment tags in Advanced details and allows editors/owners to reclassify. |
| Corrections | OCR spellcheck candidates with optional LLM vetting and context options (both flags default on); one reviewable suggestion can offer several choices without changing OCR text automatically. Review, direct editor/owner text updates, suggestion offset rebasing, segmentation rebuilds, queued missing-line OCR with user confirmation, and re-transcription with optional recovered-line carry-forward are implemented. Earlier versions remain stored; there is not yet a UI to restore one. |
| Administration | User management and job counts grouped as Queued, Running, Succeeded, and Failed, with individual and bulk retry controls. |
| Deployment | Compose includes PostgreSQL/VectorChord, Valkey, RustFS, Tika, API, worker, and web app. Ollama remains externally configured. |

## Known gaps and implementation order

### 1. Close the deferred bug ledger

Resolve the confirmed correctness and operational findings first: upload page-order
validation, the LibreOffice process-limit failure, bulk-retry partial progress,
reconciliation diagnostics, the Person gender client type, Person search errors, and
the two missing-line result messages. Recheck the three historical responsive-layout
findings at desktop and narrow widths before either closing or retaining them. See
[the refactor bug ledger](refactor-bug-ledger.md) for evidence and acceptance criteria.

### 2. Build the search foundation

Start with exact search over effective normalized text and permitted metadata, with
document permission filtering before results are returned. Include pagination and
source locations that open the matching page or text block. Then add vectorization
and contextual search using versioned embeddings. Tika text is already normalized
and segmented; vectorization was deliberately deferred. Natural-language parsing
depends on a settled search/filter contract and remains later. See
[search design](search-design.md) and [model providers](model-providers.md).

### 3. Complete suggestion coverage

Add review workflows for location suggestions, then support
document date/location suggestions for view-only users. Extend the current OCR-only
inline correction experience to Tika and continuous-text documents after their text
selection and anchoring behavior is defined. The viewer's **Suggest Date** and
**Suggest Location** controls are currently disabled presentation only.

### 4. Add collaboration and collections

Implement collaborator grants and collection membership only with explicit,
resource-scoped authorization, permission-aware list/search behavior, and tests for
cross-user access. Collection-derived access must not leak associated Person records
or documents reachable through unrelated collections.

### 5. Add enrichment and audio

After text search and vector retrieval are stable, add versioned summaries, themes,
and emotion classification. Audio upload, transcription, timestamp navigation, and
audio-specific search remain a separate workflow with its own source and permission
contracts.

## Planning rules

- Keep this sequence directional; do not treat it as a release schedule.
- Update the status table when a capability becomes available or its scope changes.
- When a ledger item is fixed, record the resolving commit and verification in the
  ledger before removing it from the open list.
- Keep proposal documents such as [search design](search-design.md) clearly marked
  planned until the corresponding routes and behavior exist.
