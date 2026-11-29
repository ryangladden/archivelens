# Search design

**Implemented:** exact search, optional trigram-fuzzy broadening, durable segment embeddings,
and permission-constrained HNSW semantic retrieval. Natural-language query parsing, hybrid
ranking, and structured search filters remain planned.

The development database includes pgvector and VectorChord. Semantic retrieval currently uses
pgvector HNSW cosine indexes for 768-, 1024-, and 1536-dimensional embedding profiles.

Archive Lens supports three complementary search modes.

## Public endpoint

Search modes use:

```text
POST /api/v1/search
```

Implemented exact and semantic requests are:

```json
{ "mode": "exact", "query": "moving west", "fuzzy": true, "page": 1, "limit": 20 }
{ "mode": "semantic", "query": "a family traveling west", "page": 1, "limit": 20 }
```

Natural-language query parsing and structured filters remain future work.

The backend enforces resource permissions before returning results. Search must not expose an inaccessible document, segment, person, or metadata field.

## Strict search

Search operates over the latest successful normalized transcription, including reviewed text edits. Exact results use case-insensitive word/phrase matching with word boundaries and no stemming. Fuzzy matching is an optional broadening using PostgreSQL trigram word similarity (minimum query length four, similarity threshold 0.4); exact results rank first, and fuzzy results are labeled with their similarity. The service returns one result per matching span with a snippet, page, and source span. Results are filtered by the caller's document permissions and open at the matching span. Summaries and metadata are not searched.

Search is executed by the Go backend without calling the Python worker. The initial implementation scans current span text; a dedicated text index can be evaluated as archive size grows.

## Segment embedding pipeline

After segmentation completes, the server durably queues independent classification and embedding jobs. The worker embeds each segment using the configured Ollama or OpenAI-compatible provider and submits vectors in batches. The server validates content hashes, vector dimensions, job/attempt identity, and segmentation version before persisting versioned embedding runs and vectors. Provider/model/version, dimensions, cosine metric, configuration, and status are retained; embedding can be retried independently of classification and semantic retrieval.

## Semantic vector search

`mode: "semantic"` embeds the query through the authenticated worker endpoint, then retrieves nearest segments with HNSW cosine indexes. The query embedding must match the stored provider, model/version, configuration, dimensions, and metric. Indexed profiles cover the legacy 768-dimensional Nomic model, multilingual 1024-dimensional Ollama `bge-m3`, and 1536-dimensional OpenAI default; unsupported profiles fail explicitly rather than falling back to lexical search or a full scan. Search returns paginated segment passages with document and source location. Exact/fuzzy search remains separate. The confirmed Discovery query v1 context lane does **not** reuse this ANN shortlist: it scans the complete bounded permission-scoped current embedding set, computes exact cosine similarity, selects one strongest checked segment per document, and fails closed on census/segment/candidate/deadline overflow. The Go default remains off; the development Compose stack explicitly enables the feature. Its provisional `.3` cutoff and linear 0–20 point mapping are documented in [the query v1 contract](discovery-query-v1-spec.md); these points and raw cosine are not calibrated relevance. This exact context path accepts 768, 1024, 1536, and 2560 dimensions, including the OpenAI-compatible `qwen3-embedding` profile; accepting 2560 here does not add or imply a 2560-dimensional HNSW index.

The SQL candidate relation requires a `document_permissions` row for the authenticated user before applying the ANN candidate limit. It also restricts to the latest successful segmentation of the latest successful normalization, and the latest successful embedding run for the matching profile. The HNSW scan uses iterative filtering and reranks its authorized candidate set by exact cosine distance. No global top-k result is returned and filtered afterward. PostgreSQL's shared HNSW graph can still traverse graph nodes from other documents internally; those rows cannot enter the authorized candidate set or response. If physical isolation of ANN graph traversal is required, a per-user or per-access-domain index architecture would be a separate design decision.

The backend requests query vectors from the authenticated Python worker at `POST /v1/embeddings/query`; the worker does not access the database or vector store. The query text is sent to the same configured provider/profile used for segment embeddings.

## Discovery (planned)

[Discovery search: planned contract and implementation checklist](discovery-search-plan.md)
is the canonical plan for natural-language parsing, author/mention and relationship
resolution, structured plus segment-ANN retrieval, explainable document-level
ranking, page coverage, soft dates, private saved results, and the planned
**Collections → Discovery** screen. A service-token-only worker interpretation
endpoint and a Go validation/Person-resolution service behind a disabled-by-default
interpretation-only preview exist; no Discovery public search mode, structured
retrieval, or UI is implemented today. The [draft search-result contract](discovery-result-contract.md)
proposes the document-level response and evidence rules without changing the
existing search API. The example in [query-prompt.md](query-prompt.md)
is a historical draft, not a live prompt or valid current taxonomy. There are
no summary embeddings; Discovery's initial retrieval uses existing segment
embeddings and classifications only.

Taxonomy, relationship, interpretation, and scoring versions must be retained
alongside search provenance so later changes do not silently reinterpret saved
results. The draft specifies a proposed response shape and an unused, synthetic-tested
versioned Go `discovery-score-v2` draft baseline (weights, topical floor, candidate
budgets). It is **not** a deployed search: profile-specific semantic
calibration and permission-filtered candidate coverage require representative
verification before release.
