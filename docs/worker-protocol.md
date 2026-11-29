# Worker protocol

The Go backend owns durable jobs, attempts, permissions, PostgreSQL, object storage, and Valkey. Python workers perform processing and report results through authenticated internal APIs; they do not receive database, Valkey, or storage service credentials.

## Job lifecycle

```text
queued → dispatching → accepted → running → succeeded
                         │           ├── failed
                         │           ├── cancelled
                         │           └── timed_out → retry scheduled
                         └──────────── rejected → cancelled
```

Persisted states are `queued`, `dispatching`, `accepted`, `running`, `succeeded`, `failed`, `cancelled`, and `timed_out`. A rejection is a worker response, not a persisted state. Stable job IDs survive retries; every attempt has a unique ID and monotonically increasing number. State updates, heartbeats, result batches, and completion requests identify the attempt so stale attempts cannot modify current state.

## Dispatch and worker endpoints

The backend dispatches `job_type`, `job_id`, `attempt_id`, and `document_id`; artifact/transcription requests may include short-lived pre-signed URLs. The private Python worker exposes:

```text
POST /v1/jobs/artifacts
POST /v1/jobs/transcription
POST /v1/jobs/normalization
POST /v1/jobs/segmentation
POST /v1/jobs/classification
POST /v1/jobs/embedding
POST /v1/embeddings/query  # authenticated query embedding for semantic context
POST /v1/discovery/interpret  # legacy preview interpretation
POST /v1/discovery/criteria-suggestions  # gated assisted-entry form proposals; no retrieval
POST /v1/validate/person-portrait
POST /v1/transcribe/line
```

The authenticated `POST /v1/embeddings/query` request accepts only `{ "query": "..." }` (up to 512 characters); it rejects extra fields, including client-supplied vectors. Go sends the selected context once per confirmed context search using the worker-service bearer token and a finite request deadline. The worker returns the query vector with provider, model, operator-managed embedding-space ID, model-version, configuration-version, dimensions, and metric metadata. Go validates this profile and vector before use; it does not log query text or vector data. This query-embedding call is not Discovery intent interpretation.

Both authenticated Discovery worker requests contain `{ "query": "...", "reference_date": "YYYY-MM-DD", "relationship_options": ["..."] }`; Go captures the UTC date once and supplies only the sorted public relationship vocabulary (never stored edges, private aliases, or Person candidates). The legacy `/v1/discovery/interpret` preview retains its existing v8 schema and behavior.

The gated `/v1/discovery/criteria-suggestions` route uses a separate, strict `discovery-query-extraction-v2` schema: the interpretation model directly proposes editable names by role, directed relationship form fields and supported values, document types, inclusive date bounds, residual context, and explicit unresolved/unserved notes. It may use the captured UTC date to interpret deterministic relative periods. A second bounded whole-query decision stage proposes deployed feeling/theme labels. Go checks strict shape, text/form limits, enums, deployed vocabularies, valid inclusive date ranges, duplicates/conflicts, stage completeness and inspection provenance; Go does not use query-phrase vetoes or semantic mappings to decide which concepts were requested. Names and relationship values never resolve a Person, establish an edge, or grant search permission. The suggestion route receives no archive documents or private Person candidates and returns no document results; users must edit/review and explicitly confirm before the existing query route performs current permission/evidence checks.

Job endpoints resolve current dispatch details from Go and safely resume duplicate delivery for the same current attempt. Normalization and segmentation input comes from `/internal/v1/jobs/{job_id}/input`; classification and embedding use their segment-scoped input endpoints. Artifact jobs validate sources before accepting. Workers heartbeat, submit results, and report completion against the active attempt.

Artifact generation requests attempt-scoped upload URLs after conversion/rendering establishes outputs. Continuous TXT/Markdown/RTF outputs use sanitized `continuous_html` and `extracted_text`; PDFium-readable PDFs use page-aware extracted text without page previews; image documents and PDFs without meaningful PDFium text use per-page preview/transcription-source pairs. Paginated typed documents may also produce a normalized PDF. Go verifies the required artifact set before marking the stage successful.

The public missing-line workflow first stores a durable OCR draft. A Go background processor obtains a signed transcription-source URL and sends page geometry to `/v1/transcribe/line`. The worker returns candidate text only; the user must confirm it before Go changes document text and queues segmentation.

## Stage dependencies

```text
artifacts → transcription → normalization → segmentation
```

Successful segmentation independently queues durable classification and embedding jobs for that segmentation run. The jobs can fail and be retried independently. Results retain provider/model/configuration provenance and are validated against the active attempt, content hashes, and source segmentation. The Go API and Python worker must load the same deployment-wide `classification-taxonomy.yaml`; providers/models remain worker-owned. Classification result payloads carry the effective taxonomy hash and secondary-candidate scores so Go can validate taxonomy identity, eligibility, thresholds, and the selected secondary. The same transaction that upserts each segment's other classification fields persists its bounded `secondary_scores` map. Classification runs retain threshold metadata and an effective-taxonomy manifest of catalog keys/definition hashes plus keys fully assessed on every segment using persisted score rows. Coverage is recomputed from the stored run state, not the current incoming batch; repeated batches are idempotent and cannot promote partial coverage. `neutral` is a reserved fallback, never a scored candidate; it is complete only when every segment has persisted, valid scores for its entire eligible candidate set. Migration 000041 leaves legacy score maps NULL and removes historical secondary-label completion claims that cannot be reconstructed. A stored positive winner remains usable by key, while its unassessed absent alternatives remain unknown. Discovery may treat a missing classification label as a nonmatch only when its key is in the repaired complete-score set; otherwise it remains unknown. Embeddings retain vector profile and dimensions.

Ollama-bound normalization, classification, segment embedding, semantic query embedding, and OCR suggestion passes request admission through authenticated Go internal APIs. OpenAI-compatible tasks, including OCR suggestion passes, and direct Jev work bypass the shared Ollama lease. Go owns and renews the Valkey lease. Waiting Ollama jobs remain accepted and heartbeat; they start processing only after admission.

## Internal API surface

Worker-only Go endpoints are rooted at `/internal/v1` and require the internal-service bearer token. Relevant routes include:

```text
GET   /jobs/{job_id}
GET   /jobs/{job_id}/input
GET   /jobs/{job_id}/classification-input
GET   /jobs/{job_id}/embedding-input
PATCH /jobs/{job_id}
POST  /jobs/{job_id}/heartbeat
POST  /jobs/{job_id}/artifact-outputs
POST  /ollama-admission/{action}
POST  /documents/{document_id}/artifacts
POST  /documents/{document_id}/transcription
POST  /documents/{document_id}/normalization
POST  /documents/{document_id}/segmentation
POST  /documents/{document_id}/classification
POST  /documents/{document_id}/embeddings
POST  /documents/{document_id}/processing-complete
```

## Reliability and retries

Heartbeats extend the active attempt's expiry. Reconciliation locks and rechecks the current attempt before timeout, marks attempt-scoped versions failed, and creates a durable retry while below the automatic five-attempt limit. Late heartbeat/completion requests from an old attempt are rejected. Administrators can retry failed jobs individually or in bulk; a manual retry after automatic exhaustion creates another numbered attempt without overwriting history.

If queue dispatch fails after a durable retry or processing result has been recorded, the API reports `queue_unavailable`; reconciliation can dispatch the pending work later. Bulk retry errors include the durable partial count and the failed job/attempt identity. Reconciliation logs each failed dispatch with safe job/attempt IDs and never expose raw queue error text.

Transcription and normalization batches include expected span counts and are stored in attempt-scoped versions. Completion validates contiguous ordinals and one normalized result per source span. Segmentation validates expected count, source boundaries, reconstructed content, and contiguous ordinals. Classification and embedding validate segment identity and expected counts. Classification also validates taxonomy hash, finite [0,1] score maps, the exact eligible secondary candidate set under parent gating, selected labels, and deterministic threshold/winner selection. The selected secondary emotion and its bases remain stored alongside all bounded eligible `secondary_scores` for audit and coverage; `neutral` is never sent as a scored candidate. Result batches upsert scores and the existing fields in one transaction, and run completion derives manifest coverage from persisted rows across the expected segment count. Repeated batches recompute from stored rows rather than intersecting or promoting batch-local coverage. Embedding vectors also validate dimensions and content hashes. Each document-embedding batch and query-embedding response includes the non-secret `embedding_space_id`; Go persists it with the immutable run profile and rejects missing or malformed IDs. Old attempts cannot satisfy new attempts.

Retryable provider/network failures include transport errors, timeouts, HTTP 408/429, and provider 5xx responses. Missing configuration and non-transient provider 4xx failures are terminal until corrected. Worker requests require the worker-service token; backend internal requests require the internal-service token. Request IDs are validated and preserved for safe support correlation. Explicit cancellation delivery, dispatch request IDs, and a separate idempotency-key header remain future work; current idempotency relies on stable job IDs, attempt IDs, deterministic object keys, unique attempt-scoped versions, and upserted result identities.

See [error handling and logging](error-handling-and-logging.md) for safe summaries and diagnostic conventions.
