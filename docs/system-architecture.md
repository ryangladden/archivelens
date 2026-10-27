# System architecture

Archive Lens consists of a browser application, a Go control plane, Python processing workers, PostgreSQL with pgvector, S3-compatible object storage, and Valkey/Asynq. Apache Tika is used for PDF body-text extraction. Ollama is externally managed.

```text
Browser → Svelte frontend → Go API ───── PostgreSQL + pgvector/HNSW
                                  ├───── S3-compatible object storage
                                  └───── Valkey / Asynq → Python workers
                                                               ├→ Tika
                                                               └→ external model providers
```

## Go control plane

The Go API is the only application component that directly accesses PostgreSQL, object storage, and Valkey. It authenticates users, enforces resource permissions, creates durable jobs and attempts, issues pre-signed object-storage URLs, records worker results, serves search, and reconciles durable jobs. The shared Ollama-admission lease is also owned by Go; workers request admission through authenticated internal endpoints and never connect to Valkey.

The implemented backend uses Gin, pgx, the AWS SDK for S3-compatible storage, Asynq, PostgreSQL, and cookie-backed password sessions.

## Web application

The Svelte 5/SvelteKit application calls the Go API and performs browser-side direct uploads only through pre-signed URLs. It has no database, queue, object-storage, or worker service credentials. Reusable viewer and Details menu components present document and Person metadata, processing state, suggestions, classifications, and relationships.

## Python workers

Workers validate sources, create artifacts, extract text, perform OCR, normalize text, segment content, classify segments, and generate embeddings. They report all durable state through authenticated Go internal APIs. They receive only scoped, pre-signed storage URLs, not database, Valkey, or storage credentials. Image/PDF rendering uses PDFium/PaddleOCR; supported typed formats use LibreOffice or continuous HTML; Tika extracts text from readable PDFs.

Classification and embedding are independent, versioned stages after segmentation. Semantic search requests query embeddings from the worker, while Go owns permission-constrained SQL retrieval and HNSW access. Summarization, audio transcription, and natural-language query parsing remain planned.

## Storage boundaries

- **PostgreSQL/pgvector** stores users, resource permissions, metadata, jobs/attempts, artifacts, transcriptions/spans, reviewed modifications, suggestions, segmentation runs, classifications, embeddings, and search-relevant state.
- **S3-compatible storage** stores originals and attempt-scoped derived artifacts such as normalized PDFs, extracted text, continuous HTML, thumbnails, previews, and transcription sources.
- **Valkey** stores Asynq queue state and the short-lived Go-owned Ollama admission lease.
- **Model providers** are configured outside the core storage boundary. Secrets are not placed in job payloads, browser responses, or logs.

Collections/collaboration, summaries, and audio are not current schema/application capabilities. See [domain model](domain-model.md), [data model](data-model.md), and [current status](current-status-roadmap.md).
