# Frontend design

The frontend is a TypeScript, Svelte 5, and SvelteKit application using Tailwind CSS v4,
project-specific components/CSS, and dark mode.

HTTP failures use the shared API client's safe message and valid request ID when
available. Direct storage-upload failures may instead show a document or Person
ID. See [error handling and logging](error-handling-and-logging.md).

## Primary areas

- **Documents** — browse paginated documents in card or list view and open documents.
- **Persons** — browse Persons and relationships visible to the user.
- **Document viewer** — show source media, transcription, metadata, and reviewable suggestions.
- **Account** — change the current user's password.
- **Admin** — manage users and inspect queued, running, succeeded, and failed jobs.

Collections, Discover/search, and collaborator management are planned areas.

## Lists and creation

Document and Person lists default to 20 items per page and allow 10, 20, 30, 50, 75, or
100. Each list remembers its selected page size in browser local storage. The document list
also remembers card/list presentation. Person lists support server-side name filtering for
selection controls.

Document creation supports searchable multi-selects for authors and mentions, including
quick-creation of a Person. The same Person cannot be assigned both roles on one document.
Person creation accepts an optional portrait. The browser crops and converts the portrait to a
512×512 WEBP and also creates a 48×48 WEBP thumbnail before direct pre-signed upload.

## Document viewer

The document viewer is available at `/documents/{document_id}`; the former `/document/{document_id}` URL redirects to the canonical path. Person detail pages use `/persons/{person_id}`; the former `/person/{person_id}` URL redirects to the canonical path. The current visual viewer defaults to continuous page layout and keeps the page heading and pane headings fixed while the preview and
transcription panes scroll. It supports original-only, transcription-only, and side-by-side
views; synchronized or independent scrolling; paged or continuous page layout; preview
magnification and fit-width; and transcription font size controls with line wrapping. Preview
zoom scales the transcription page and text with the source page so their positions stay aligned. Viewer
preferences for scroll lock and transcription size are retained in browser local storage.
The URL fragment `#page=5` links to page five (one-based); short fragments such as `#0`
are also accepted as zero-based page indexes. Page navigation updates the fragment without
adding a browser-history entry.

The original preview uses the OCR source geometry for source highlights. The transcription
preserves text placement but uses tighter rendered-text hover targets rather than reusing the
source boxes. When both panes are visible, hovering either representation highlights its
counterpart. Document metadata appears in a right-hand panel that users can close and reopen
without leaving the viewer. A document preview remains available after artifact processing even
when transcription is pending or failed.
PDFs with Tika body text use a styled PDF.js viewer with page navigation, paged or continuous
layout, zoom, fit-width, selectable text, and a dark/light canvas option; the separate
transcription panel is hidden.

The document heading shows type, date, and location. Users with edit, share, or own permission
can add a missing date or location there; users with view-only access see inactive Suggest Date and Suggest Location
controls until metadata suggestions are implemented. A reusable calendar with month and year
selectors handles document and Person dates, including historical years.

For normalized PaddleOCR documents, the right-hand panel has collapsible Persons and
Transcription sections. The Person Suggestions and Transcription Suggestions lists can each be
collapsed. Person suggestions sit beneath Mentions; their review controls remain reserved for a
later change. The **Show suggestions inline** switch above the sections displays
all non-overlapping inline markers; when
off, selecting an item in the sidebar navigates to that page and shows only that marker. The
inline menu titles transcription suggestions and offers Reject, the proposed replacement text,
and Other for custom wording. Editors and owners may review these suggestions. Drag-selecting
up to 2,000 characters within one OCR span opens the right-panel correction form. Readers can
suggest a change there; editors and owners can update immediately or suggest it for review.
The form closes when the text highlight disappears. Double-clicking
a word opens a compact inline editor with up to five optional English spelling choices loaded
locally in the browser. Readers may add a pending suggestion there; editors and owners may either
update the transcription immediately or add a pending suggestion. The viewer refreshes
normalized text and suggestion offsets after review.
Both inline popups close when the user clicks elsewhere, while controls inside remain interactive.
The Transcription section also contains **Add missing line**, including four-corner selection controls
and saved OCR drafts. Re-transcribe is available to editors and owners of processed OCR documents when processing is idle.
Its confirmation explains that old edits do not appear in the new transcription, and offers a
checked-by-default option to carry confirmed add-a-line changes forward. A per-user browser
preference can skip the warning on later runs (then add-a-line changes are kept by default).
Re-embed and Reset suggestions are visible but disabled until those workflows are implemented.

Audio navigation and interactive suggestions for non-OCR documents remain planned.

## Persons and administration

A Person page shows the portrait, name, life dates, authored documents, mentions, and a
Related Persons sidebar. Related Persons use a controlled relationship list; adding one creates
the inverse relationship automatically, using the related Person's gender when choosing a
gendered reciprocal term.

The admin job panel presents four summary cards: Queued, Running, Succeeded, and Failed.
Internal durable states are grouped for display: queued/dispatching, accepted/running,
succeeded, and failed/cancelled/timed-out. Clicking a card toggles only that state's job list.
Failed jobs may be retried individually or all at once.
