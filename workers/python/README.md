# Archive Lens Python worker

The worker exposes `POST /v1/jobs/artifacts`, `POST /v1/jobs/transcription`,
`POST /v1/jobs/normalization`, and `POST /v1/jobs/segmentation` for the backend
dispatcher. The artifact path validates ordered images, PDFs, and supported typed documents.
DOC, DOCX, ODT, and FODT originals are converted to an attempt-scoped normalized PDF with
LibreOffice. TXT, Markdown, and RTF originals receive sanitized continuous HTML and extracted
text instead. PDFs and normalized paginated documents are sent to `TIKA_ENDPOINT`
(`/tika/text` by default in Compose). PDFs with meaningful body text
produce a first-page WEBP thumbnail and an attempt-scoped text artifact; the web app shows the
PDF in PDF.js and the text is stored as `text_block` transcription spans. PDFs without body text
are rendered with PDFium and processed by PaddleOCR. Images produce per-page WEBP previews and
lossless PNG transcription sources, then use PaddleOCR with the English model on CPU to submit
visual-line spans with page membership, confidence, and geometry.

The worker never connects to PostgreSQL, Valkey, or RustFS with service
credentials. After artifact completion the backend creates a durable transcription
job, which this worker consumes through the transcription endpoint.
`archive_worker/job_sources.py` prepares and validates downloaded artifact and
transcription sources; the endpoints retain attempt acceptance and state transitions. The worker
also accepts queued missing-line OCR requests from the Go control plane and returns recognition
text for user review; it does not write document records itself.
Normalization calls the configured external Ollama endpoint and segmentation
creates overlapping whole-span windows. Both report results through the internal
Go API.

The worker also exposes the authenticated `POST /v1/validate/person-portrait`
endpoint. The Go API calls it after direct upload to verify the cropped portrait
and thumbnail contents.

Worker failures are recorded on durable attempts with explicit retryability;
safe logs include job/attempt identifiers and worker code locations. See
[error handling and logging](../../docs/error-handling-and-logging.md).
`archive_worker/job_reporting.py` owns the shared safe summary and durable
failure-reporting path; each processor still chooses its own retryability and
error code.
