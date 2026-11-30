# Search design

**Implemented:** separate exact/fuzzy and indexed semantic search at `/api/v1/search`; a separately gated, confirmed structured Discovery query and proposal-only LLM assistance at `/api/v1/discovery/query`. The older general Discovery cursor/story plan remains deferred.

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

These legacy search modes are separate from the confirmed Discovery query; they do not interpret Discovery criteria.

The backend enforces resource permissions before returning results. Search must not expose an inaccessible document, segment, person, or metadata field.

## Strict search

Search operates over the latest successful normalized transcription, including reviewed text edits. Exact results use case-insensitive word/phrase matching with word boundaries and no stemming. Fuzzy matching is an optional broadening using PostgreSQL trigram word similarity (minimum query length four, similarity threshold 0.4); exact results rank first, and fuzzy results are labeled with their similarity. The service returns one result per matching span with a snippet, page, and source span. Results are filtered by the caller's document permissions and open at the matching span. Summaries and metadata are not searched.

Search is executed by the Go backend without calling the Python worker. The initial implementation scans current span text; a dedicated text index can be evaluated as archive size grows.

## Segment embedding pipeline

After segmentation completes, the server durably queues independent classification and embedding jobs. The worker embeds each segment using the configured Ollama or OpenAI-compatible provider and submits vectors in batches. The server validates content hashes, vector dimensions, job/attempt identity, and segmentation version before persisting versioned embedding runs and vectors. Provider/model/version, dimensions, cosine metric, configuration, and status are retained; embedding can be retried independently of classification and semantic retrieval.

## Semantic vector search

`mode: "semantic"` embeds the query through the authenticated worker endpoint, then retrieves nearest segments with HNSW cosine indexes. The query embedding must match the stored provider, model/version, configuration, dimensions, and metric. Indexed profiles cover the legacy 768-dimensional Nomic model, multilingual 1024-dimensional Ollama `bge-m3`, and 1536-dimensional OpenAI default; unsupported profiles fail explicitly rather than falling back to lexical search or a full scan. Search returns paginated segment passages with document and source location. Exact/fuzzy search remains separate. The confirmed Discovery query v1 context lane does **not** reuse this ANN shortlist: it scans the complete bounded permission-scoped current embedding set, computes exact cosine similarity, selects one strongest checked segment per document, and fails closed on census/segment/candidate/deadline overflow. The Go default remains off; development explicitly enables the confirmed query, and another environment must be checked independently. Its provisional `.3` cutoff and linear 0–20 point mapping are documented in [the query v1 contract](discovery-query-v1-spec.md); these points and raw cosine are not calibrated relevance. This exact context path accepts 768, 1024, 1536, and 2560 dimensions, including the OpenAI-compatible `qwen3-embedding` profile; accepting 2560 here does not add or imply a 2560-dimensional HNSW index.

The SQL candidate relation requires a `document_permissions` row for the authenticated user before applying the ANN candidate limit. It also restricts to the latest successful segmentation of the latest successful normalization, and the latest successful embedding run for the matching profile. The HNSW scan uses iterative filtering and reranks its authorized candidate set by exact cosine distance. No global top-k result is returned and filtered afterward. PostgreSQL's shared HNSW graph can still traverse graph nodes from other documents internally; those rows cannot enter the authorized candidate set or response. If physical isolation of ANN graph traversal is required, a per-user or per-access-domain index architecture would be a separate design decision.

The backend requests query vectors from the authenticated Python worker at `POST /v1/embeddings/query`; the worker does not access the database or vector store. The query text is sent to the same configured provider/profile used for segment embeddings.

## Confirmed Discovery query

[Discovery query v1](discovery-query-v1-spec.md) serves a bounded, permission-checked, document-ranked search from **explicitly confirmed** author/mention, metadata, feeling/theme and semantic-context criteria. The `/discovery` page defaults to [LLM-assisted criteria proposals](discovery-assisted-criteria-alpha-spec.md) when available, with a Manual Search path that does not call interpretation models. Proposals are editable, coverage is unverified, and only the separately submitted confirmed query retrieves documents. No result score or model signal is a calibrated probability. Missing embeddings and unassessed classification are unknown, not verified nonmatches; a selected feeling/theme limits results to the current classified cohort. A later source open rechecks permissions. There is no general `/api/v1/discovery/search` route or Person/ANN-dependent cursor.

The older [Discovery search plan](discovery-search-plan.md), [execution plan](discovery-execution-plan.md), [result contract](discovery-result-contract.md), and [historical prompt](query-prompt.md) record designs and deferred capabilities, not the implementation of the current confirmed-query path. Saved Discovery results, summaries, Collections and generic page-two cursors remain unimplemented.
