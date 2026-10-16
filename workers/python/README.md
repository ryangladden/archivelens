# Archive Lens Python worker

The worker exposes `POST /v1/jobs/artifacts` and `POST /v1/jobs/transcription`
for the backend dispatcher. For the
implemented visual slice it validates ordered images, PDFs, and supported typed documents.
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
