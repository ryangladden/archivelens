# Archive Lens Python worker

The worker exposes `POST /v1/jobs/artifacts`, `POST /v1/jobs/transcription`,
`POST /v1/jobs/normalization`, and `POST /v1/jobs/segmentation` for the backend
dispatcher. The artifact path validates ordered images, PDFs, and supported typed documents.
Typed originals are converted to an attempt-scoped normalized PDF with LibreOffice. The worker
renders up to 100 pages with PDFium,
produces a cropped WEBP thumbnail plus per-page WEBP previews and lossless PNG transcription
sources, then uploads those files through attempt-scoped pre-signed URLs. PDF transcription
uses PDFium embedded text and geometry when meaningful text is available and falls back to PaddleOCR. Image
transcription uses PaddleOCR with the English model on CPU and submits visual-line spans with
page membership, confidence, and image geometry.

The worker never connects to PostgreSQL, Valkey, or RustFS with service
credentials. After artifact completion the backend creates a durable transcription
job, which this worker consumes through the transcription endpoint.
Normalization calls the configured external Ollama endpoint and segmentation
creates overlapping whole-span windows. Both report results through the internal
Go API.

The worker also exposes the authenticated `POST /v1/validate/person-portrait`
endpoint. The Go API calls it after direct upload to verify the cropped portrait
and thumbnail contents.

Worker failures are recorded on durable attempts with explicit retryability;
safe logs include job/attempt identifiers and worker code locations. See
[error handling and logging](../../docs/error-handling-and-logging.md).
