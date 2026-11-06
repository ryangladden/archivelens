# Frontend design

The frontend is a TypeScript, Svelte 5, and SvelteKit application using Tailwind CSS v4, project-specific components/CSS, and dark mode. HTTP failures use shared safe API messages and valid request IDs when available; direct storage failures may use a resource ID. See [error handling and logging](error-handling-and-logging.md).

## Primary areas

- **Documents** — paginated document library and upload.
- **Persons** — searchable Person list, profiles, and relationships.
- **Document viewer** — source media, transcription, suggestions, classification, and processing details.
- **Account/Admin** — password changes, account administration, and processing-job inspection/retry.

Collections, collaborator management, audio workflows, natural-language search, and user suggestions for document dates/locations are not implemented. An experimental, operator-gated `/discovery` interpretation-and-review page can display model proposals, require explicit choices for all eight review categories, and save private drafts; compact, collapsible sections distinguish “Yes,” “No,” and “Not sure.” An explicit “Use my Person as author” button can accept a Go-checked, reviewer-designated self candidate without auto-selecting a model identity. An exact, role-cued relationship may also show one permitted Person from the user's confirmed one-hop link for an explicit click; neither suggestion is document evidence. The page cannot search, return matches, or grant permission. Its navigation appears only while the API preview is enabled. The proposed **Collections → Discovery** search tab, match-evidence cards, and private saved search snapshots are specified in the [Discovery search plan](discovery-search-plan.md); this preview does not imply collection-derived permissions are available.

## Lists and creation

Document and Person lists default to 20 items per page and allow 10, 20, 30, 50, 75, or 100. Each list remembers its selected page size in local storage. The document list also remembers card/list presentation. Person lists support server-side name filtering for selection controls.

Document creation supports searchable multi-selects for authors and mentions, including quick creation of a Person. The same Person cannot have both roles on one document. Person creation accepts an optional portrait; the browser crops and converts it to a 512×512 WEBP and creates a 48×48 WEBP thumbnail.

## Document viewer and Details menu

The canonical document route is `/documents/{document_id}`; the singular legacy route redirects there. The viewer supports image/PDF pages and continuous TXT/Markdown/RTF content, original/transcription/side-by-side modes, scroll synchronization, paged/continuous layout, zoom/fit-width, and transcription font size. Preferences for scroll lock and text size are stored in browser local storage. Page navigation is reflected in URL fragments. PDFium-readable PDFs use PDF.js and do not display the separate OCR transcription panel. Pending Person suggestions are highlighted where the PDF.js text layer matches PDFium's page and line; clicking one opens a Person selector or creation dialog. Historical Tika PDFs remain viewable without positional highlights.

The reusable right-hand **Details** menu uses the document title as its page heading. Its metadata row shows type, date, location, and access level. Users with edit/share/own permission can add a date or location; view-only date/location proposals are not implemented. The menu is organized into collapsible Persons, Transcription, Classification, and Processing details sections.

The Persons section contains author/mention associations, inline-tag visibility, suggested Person and relationship dropdowns, and role-specific add controls. Matching and suggestion decisions are constrained to accessible Persons/author relationships. Accepting a Person occurrence links it without rewriting transcription text. Long association/suggestion lists are contained in scroll areas.

The Transcription section shows current processing state and Suggested Edits. Suggestions display the current/source text and proposed replacement as review candidates; no automatic OCR correction occurs. Readers may propose edits, while editors/owners can directly update text or review suggestions. Text selection and inline word correction remain anchored to OCR spans. Popups close on outside clicks while their controls remain interactive.

The Transcription section's Document actions dropdown contains **Add missing line**, **Re-transcribe**, and **Re-normalize**. Re-normalize is currently disabled. Add missing line provides four-corner selection and durable OCR drafts; recovered OCR is confirmed by the user before modifying text. Re-transcribe is available to editors/owners of an idle processed OCR document. Confirmation explains that other old edits do not carry forward and defaults to carrying confirmed recovered lines forward. A browser preference may skip later warnings.

Classification shows per-segment base/secondary emotions and themes, bounded in a scroll list; theme details and reclassification actions use dropdowns. Processing details show source filename/format, upload state, page count, stage state, available provider/model/version and segmentation configuration, plus safe latest-attempt metadata. The model does not provide distinct primary/secondary theme categories, so the UI presents a single Themes list.

## Person viewer

Person pages use the same reusable Details menu for the name, portrait, profile facts, Related Persons, and navigation. Authored Documents and Mentions remain in the main area. Relationship lists and mention excerpts are contained in scroll areas; Add relationship opens overlaid controls. Reciprocal relationship terms use the selected related Person's gender where applicable. The viewer also allows the signed-in user to edit their private direct “relationship to you” or designate one accessible Person as “me.” A one-hop relationship from that Person is displayed separately as derived, never silently written into or substituted for a conflicting direct choice. None of these labels runs Discovery search.

## Administration

The admin job panel presents Queued, Running, Succeeded, and Failed groups, mapping internal queue/attempt states to these display categories. Failed jobs may be retried individually or in bulk. Bulk retry may report partial durable progress when dispatch is unavailable.
