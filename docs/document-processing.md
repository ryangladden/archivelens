# Document processing pipeline

Processing is asynchronous, observable, and retryable at every implemented stage.

```text
artifacts → transcription → normalization → segmentation
```

Segment-level theme and emotion classification and embedding jobs are both queued after segmentation. Classification uses Nimble/Ollama by default, or direct Jev. A layered classifier screens base emotions and broad theme groups, evaluates specific themes only within matching groups, then chooses a nuanced emotion; provider request limits are respected. Classification runs store theme tags and base/secondary emotion results per segment. Embedding jobs generate and persist versioned vectors for each segment using the configured Ollama or OpenAI-compatible provider. Both jobs can fail or be retried independently; semantic search uses HNSW over the current embedding run. Summaries remain a planned downstream stage. The advanced viewer shows the latest completed classifications for the current segmentation, while editors and owners can queue a new classification run without deleting earlier versions.

## Current accepted files and validation

The implemented upload path accepts visual and typed documents:

- **JPEG:** `.jpg`, `.jpeg` with `image/jpeg`
- **PNG:** `.png` with `image/png`
- **WebP, TIFF, BMP, and HEIC/HEIF** with their matching image MIME types
- **PDF:** one `.pdf` with `application/pdf`
- **Plain text and Markdown:** `.txt`, `.md`, and `.markdown` as UTF-8
- **Rich text and Word:** `.rtf`, `.doc`, and `.docx`
- **OpenDocument text:** `.odt` and flat `.fodt`

An image document may contain up to 100 selected files and 250 MB in total. Multi-frame TIFF
files contribute one page per frame. A PDF or typed document must be uploaded by itself;
multi-file mixtures are rejected. The browser can select a directory recursively and naturally
sorts its relative filenames (`IMG_2` before `IMG_10`) before assigning page order.

The backend requires the extension, declared MIME type, stored object content type, and
detected content to agree. A generic stored content type of `application/octet-stream` is
accepted only when the other checks agree. The worker independently validates the source
before accepting an attempt. Continuous TXT, Markdown, and RTF sources have a 16 MiB worker
limit to bound browser-rendered HTML and parsing memory.

Audio, spreadsheets, presentations, macro-enabled Word files, animated GIF, AVIF, and SVG are
not accepted. Encrypted or password-protected documents are unsupported.

## Artifacts

The artifacts stage creates a WEBP thumbnail, then selects a viewing branch:

- New `.txt`, `.md`, `.markdown`, and `.rtf` uploads retain their original files and receive
  attempt-scoped, sanitized HTML plus plain extracted text. TXT preserves line breaks, Markdown
  renders as formatted HTML, and RTF is converted to HTML with LibreOffice. Embedded RTF media,
  external URLs, scripts, and inline styling are removed. The browser shows this content in an
  isolated, continuous-scroll viewer with text-size controls. These files are not converted to PDF.

- PDFs and converted paginated typed documents use PDFium's page-aware text extraction.
- If meaningful text is returned, the original PDF (or normalized PDF for typed documents)
  is retained, only a first-page thumbnail is created, and page-aware text and line geometry
  are stored in an attempt-scoped extracted-text artifact. The browser displays the PDF with
  PDF.js; no image previews are generated.
- If PDFium returns no meaningful text on any page (including mixed scanned PDFs), a WEBP
  preview and lossless PNG transcription source are generated for every PDF page and
  PaddleOCR transcribes them. Blank pages in a mixed PDF also trigger this fallback.
- Image documents generate those per-page previews and transcription sources directly.
- DOC, DOCX, ODT, and FODT originals are retained and converted to an attempt-scoped normalized PDF.

Uploads processed before the continuous-view change keep their existing PDF representation until
the artifact stage is retried; there is no automatic backfill.

The backend dispatches the artifact job with a pre-signed URL for reading the original file. The worker validates the file before accepting the processing attempt. It obtains upload URLs from the backend as needed, writes outputs to object storage, and reports completion. Partial artifacts are retained if processing fails. The backend verifies required artifacts before marking the artifact job successful.

After a successful artifact job, the backend queues a transcription job for the document.

Workers normalize image orientation and alpha onto an RGB canvas. Paginated typed documents are converted
with headless LibreOffice under a dedicated temporary profile and resource limits; the original
is retained unchanged. PDF pages are rendered with PDFium for thumbnails and OCR fallbacks.
Workers create a centered `600×370` WEBP thumbnail from page one, WEBP viewer previews bounded
to `1600×1600`, and grayscale PNG transcription sources resized to those preview bounds. PNG
encoding is lossless at the OCR-source resolution; RGB ICC profiles are stripped from
new grayscale PNGs, and the worker sanitizes older mismatched-profile sources before OCR.
Bounding each page prevents decoded JPEG color images from expanding the aggregate source
set beyond the worker's normal source budget. The
aggregate transcription download limit defaults to 1 GiB (`MAXIMUM_TRANSCRIPTION_SOURCE_BYTES`)
to also support previously generated high-resolution sources; each individual download remains
bounded by `MAXIMUM_SOURCE_BYTES`. Derived keys include the attempt ID and page number so partial
output from an earlier retry cannot satisfy a later attempt.

## Transcription versions

Every transcription run creates a versioned transcription record. The record retains the source artifact, method, model and configuration versions, status, and creation time. A new model or processing configuration creates a new version; it does not overwrite an earlier transcription.

Spans belong to a transcription version. Span edits remain user-owned data, and existing spans are not overwritten when a new machine-generated transcription version is produced.

Reconciliation of user edits and reviewed suggestions onto a later transcription version is
planned. Until that workflow is implemented, a retry preserves earlier versions and creates
attempt-scoped machine output without claiming that edits were automatically carried forward.

## Current transcription

PDF and converted paginated typed-document transcription uses PDFium text extraction. The
worker accepts text containing at least 20 alphanumeric characters; empty extraction falls
back to PaddleOCR on rendered pages. Image documents and PDF fallback use PaddleOCR with the
English model on CPU and produce visual-line spans with confidence, page membership, and
source geometry. PDFium output produces page-aware `text_block` line spans with relative
line geometry and continues through normalization and segmentation. Historical Tika
transcriptions remain readable.
Continuous text documents use their sanitized visible text as the extracted-text artifact and
follow the same text-block normalization and segmentation path. Once segmentation succeeds, the
server independently queues classification and embedding jobs; embeddings feed the separate
semantic-search mode.

The worker submits visual-line or extracted text-block spans in idempotent batches through the
internal API. The schema also reserves `audio_section` spans and start/end timestamps for the
planned audio workflow, but the current worker does not produce them.

Pages are representation and navigation records for the image/OCR viewer. It retrieves
attempt-current page previews and shows OCR spans on their corresponding page, in paged or
continuous layout. PDFium text spans retain their PDF page number; PDF.js manages the
source PDF's page navigation. Historical Tika PDF text is still associated with logical page one.

## Normalization and suggestions

Typed `text_block` spans (PDFium and historical Tika) are normalized through the configured model provider.
OCR spans use two independent, schema-constrained passes through the configured Ollama or
OpenAI-compatible provider for conservative correction and exact-source Person-mention proposals
when LLM suggestions are enabled. Target spans are processed once in ordered windows (up to 20
`TextSpan` targets, up to five read-only neighbors on each side, with a conservative token estimate);
`TextSpan` can be a visual line or a paragraph-like block, not necessarily one physical line.
Context is limited to the same known page. The model supplies exact quoted source substrings and target
span IDs, never offsets. The worker calculates Unicode code-point offsets only when the quote occurs
exactly once in the identified target chunk and maps exactly back to the original span. Invalid targets,
absent or repeated-in-chunk substrings, and overlapping corrections are omitted, never guessed or applied.
A quote repeated in a different non-overlapping chunk can be anchored by its temporary chunk ID. This
rule also applies to relationship and location mentions. Explicit personal names are inventoried across every target span, including
lists and signatures; recognizing a name does not resolve the person's identity.
Identity matching stays in the existing user-scoped Person picker and requires an editor's
explicit decision; no candidate is automatically resolved. The mention pass also retains
reviewable explicit relationship and location suggestions through the existing API.
OCR spans use LLM-generated, context-aware correction suggestions when enabled.
The model is instructed to avoid speculative dictionary substitutions, preserve names and historical spelling,
and propose only plausible OCR recognition corrections. When LLM correction suggestions are disabled,
OCR spans pass through unchanged without requiring a model.
Neither stage changes OCR text: returned OCR `normalized_content` is the original
source span until a user reviews a suggestion or directly edits the span. Results are stored in an attempt-scoped normalization version before
being promoted to the current span view and segmented for future vector and natural-language
search. OCR normalization may produce transcription-correction, Person, relationship, and
location suggestions. PDFium and Tika text are treated as typed source text: they may produce Person,
relationship, and location suggestions, but never transcription-correction suggestions.
Suggestions use Unicode text offsets and lengths and remain reviewable records.
For new PDFium transcriptions the PDF.js viewer highlights person suggestions when its text
layer has an exact occurrence near the PDFium line geometry. Ambiguous or unmatched occurrences
remain reviewable in the Persons panel instead of being guessed. Editors can click a pending
highlight to select an accessible Person or create one, without changing the PDF text.
The document Persons panel handles Person and relationship suggestions: explicit names are
matched against only the current user's accessible Persons, with likely matches ranked first
and the full accessible list available after them. Relationship references are checked against
each document author's accessible relationships. If no author relationship matches, editors
can add the mentioned Person and choose whether, and for which author, to create the relationship.
A new Person can be created from a name suggestion with its name prefilled. Location suggestions
remain informational.
The OCR prompt asks for one correction per independent error. When a model still proposes
two changes in one phrase, the worker separates them only at unchanged whole-word context;
each receives its own review range. Punctuation-only changes use adjacent unchanged words
for nonempty, local review ranges (for example “social media” → “social-media”), never
an entire line just because a changed space has no letters. Unsupported anchors are omitted.
Obvious grammatical pronoun-case substitutions (for example “I” → “me”) are omitted;
other phrasing still requires human review and the prompt forbids grammatical copyediting. Clearly
joined full names such as “Alice Doe and Bob Roe” are split into separately reviewable
exact-source Person mentions; ambiguous coordinated quotes are omitted.
OCR corrections remain unchanged in normalized text until an editor accepts one of the
proposed options or changes the proposal. The OCR prompt is versioned separately from the typed-text prompt.

The public API exposes machine and user suggestions. Any user with document access can propose a
replacement for selected text in the current normalized span through
`POST /api/v1/documents/{document_id}/suggestions`. The proposal is anchored to the active
normalization version and remains pending; submitting it does not change text or queue work.
The API supports review through
`PATCH /api/v1/documents/{document_id}/suggestions/{suggestion_id}`. The request action is `reject`,
`accept`, or `change` (with `replacement_text` for a custom change). Reject leaves effective text
unchanged. Accept applies the model's suggested text. A custom change rejects the model proposal
and records the replacement as a separate user modification. Decisions are shared across document
editors; only users with edit or own permission may review. Machine source offsets remain tied to the
immutable transcription; user proposals have no source offset. Normalized-content offsets are rebased after every applied change.
An overlapping edit makes a proposal stale for acceptance until it is resubmitted; rejection remains available.
Text changes stale existing segmentation and enqueue a rebuild; the original transcription and
machine normalization output remain available as provenance.
Editors and owners may also directly replace selected OCR text without first creating a
suggestion. These edits use the same version and text-anchor checks, modification audit trail,
suggestion-offset rebasing, and segmentation rebuild as reviewed corrections.

## Recovering omitted OCR lines

Editors and owners can use **Add missing line** on an OCR document after normalization has
completed. Four clicks in any order select a quadrilateral on the current preview page. The
browser shows a live line from the last corner to the pointer. The user may queue that area for
perspective-corrected PaddleOCR or enter text manually. Queued OCR drafts persist independently
of the viewer, so the user can leave and later refresh, review, or dismiss them. OCR text must
be reviewed and confirmed before any document text changes. The user can adjust where the line
sits in the page's reading order before confirming.

The API checks edit permission, the active OCR transcription version, page, polygon, and text.
Confirmed text is stored separately from machine output and materialized as a user-owned span in
the active version. It is treated as already reviewed normalized text, so no extra Ollama
suggestion is generated. Existing segmentation runs are marked stale and a new segmentation job
is queued atomically with the line. A later machine transcription copies confirmed lines into its
new version; prior versions and machine spans are not rewritten. If the new OCR independently
recognizes the same line, both results remain until an editor reconciles them.

The worker's portrait-validation endpoint also checks uploaded Person portraits and
thumbnails. Each stored object is limited to 2 MiB by the Go API before its image content is
validated by the Python worker. The Person creation UI permits a source photo up to 25 MB,
then crops and converts it to the 512×512 portrait and 48×48 thumbnail before upload; these
are separate source and stored-object limits. See [API design](api-design.md).

## Segmentation and enrichment

Segmentation builds overlapping windows from complete normalized spans. New segmentation runs
target 375 tokens with 100 tokens of overlap and record the configuration, source normalization
version, span boundaries, ordinal, content, and estimated token count. Existing documents retain
their historical segmentation until explicitly reprocessed.

Classification and embedding jobs consume these segments. Emotion classification produces one
selected emotion per target; theme classification produces zero or more themes. Summaries remain
planned.

Provider choices are described in [model-providers.md](model-providers.md). The current
normalization worker treats transport errors, HTTP 408/429 responses, and server errors as
retryable. Other HTTP 4xx responses and missing configuration are non-automatic-retry
failures so configuration mistakes do not consume all automatic attempts.

## Reprocessing requirements

Transcription, normalization, and segmentation retain attempt and configuration provenance.
Reprocessing creates new attempt-scoped versions and preserves the original source and earlier
machine output. Reviewing the active normalized text makes dependent segmentation stale and queues
a rebuild. Reprocessing carries confirmed recovered lines forward, but does not automatically
carry other edits or pending user proposals onto a newer normalization version; those earlier
records remain tied to their original version.
