# System architecture

Archive Lens is composed of a web application, processing workers, a relational database, object storage, and a queue.

The development deployment maps these components to separate repository-owned `api`, `web`,
and `python-worker` images, plus PostgreSQL/VectorChord, Valkey, and RustFS. Adminer and Valkey
Admin are development administration tools. Ollama is externally managed.

```text
Browser → Svelte frontend → Go API ───── PostgreSQL + vector extension
                                  ├───── S3-compatible object storage
                                  └───── Valkey / Asynq → Python workers
                                                               └→ external Ollama
```

## Web server

The Go backend is the only application component that directly accesses PostgreSQL, object storage, and Valkey. It exposes the public API, enforces authentication and authorization, creates jobs, issues pre-signed object-storage URLs, and records worker results.

The implemented stack uses Gin, pgx, the AWS SDK for S3-compatible storage, Asynq, and
password-based cookie sessions.

The Svelte frontend communicates with the Go API. It uses TypeScript, Svelte 5, SvelteKit,
Tailwind CSS v4, and project-specific components and CSS. Dark mode is supported.

## Workers

Python workers currently perform image/PDF artifact generation, typed-document conversion,
Apache Tika text extraction, PDFium/PaddleOCR transcription, Ollama normalization, and
whole-span segmentation. They also validate Person portraits and process queued missing-line OCR
requests. Tika-readable PDFs are shown with the web app's PDF.js viewer. Audio transcription,
tagging, summarization, embeddings, and natural-language query parsing are planned.

The current OCR provider is local PaddleOCR and normalization uses the configured external
Ollama endpoint. Embedding and classification provider choices are planned as described in
[model-providers.md](model-providers.md).

Workers should not access the database directly. They receive a job, read source material through a pre-signed URL, upload generated binary artifacts directly to object storage, and submit structured results through the internal API.

## Storage boundaries

- PostgreSQL currently stores resource metadata, permissions, job state, transcription
  structures, normalization versions, suggestions, user text modifications, recovered lines,
  and segments. VectorChord is installed, but embeddings and search indexes are not yet used by
  the application. Tags are planned.
- S3-compatible storage stores originals and attempt-scoped derived artifacts such as normalized
  PDFs, Tika extracted text, thumbnails, previews, and transcription sources.
- Valkey stores queue state and short-lived job coordination data.
