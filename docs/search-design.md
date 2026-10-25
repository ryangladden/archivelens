# Search design

**In progress.** Exact and optional fuzzy transcription search, durable segment embeddings, and
HNSW-based semantic retrieval are implemented. Natural-language query parsing, hybrid ranking,
and structured search filters remain planned.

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

After segmentation completes, the server durably queues both classification and embedding jobs. The worker embeds each segment using the configured Ollama or OpenAI-compatible embedding provider and submits vectors in batches. The server validates content hashes, vector dimensions, job/attempt identity, and segmentation version before persisting versioned embedding runs and segment vectors. Provider/model/version, dimensions, cosine metric, and status are retained; a failed embedding job can be retried independently of classification. This pipeline generates and stores vectors but does not yet expose vector search.

## Semantic vector search

`mode: "semantic"` embeds the query through the configured worker provider, then retrieves the nearest segments with HNSW cosine indexes. The query embedding must match the stored provider, model/version, configuration, dimensions, and metric. Indexed profiles cover the legacy 768-dimensional Nomic model, multilingual 1024-dimensional Ollama `bge-m3`, and 1536-dimensional OpenAI default; unsupported dimensions fail safely rather than falling back to a full scan. Search returns at most 20 segment passages with their document and source location. Exact/fuzzy search remains separate.

The SQL candidate relation requires a `document_permissions` row for the authenticated user before applying the ANN candidate limit. It also restricts to the latest successful segmentation of the latest successful normalization, and the latest successful embedding run for the matching profile. The HNSW scan uses iterative filtering and reranks its authorized candidate set by exact cosine distance. No global top-k result is returned and filtered afterward. PostgreSQL's shared HNSW graph can still traverse graph nodes from other documents internally; those rows cannot enter the authorized candidate set or response. If physical isolation of ANN graph traversal is required, a per-user or per-access-domain index architecture would be a separate design decision.

The backend requests query vectors from the authenticated Python worker at `POST /v1/embeddings/query`; the worker does not access the database or vector store. The query text is sent to the same configured provider/profile used for segment embeddings.

## Natural-language search

The query worker parses a user's question into structured filters: author, mentioned Persons, relationships, emotions, themes, date range, and document type. The canonical extraction prompt is maintained in [query-prompt.md](query-prompt.md). Parsed filters should be validated against known enums and then combined with strict or vector search.

Natural-language search uses:

```text
POST /internal/v1/query/parse
```

The worker returns structured data, but names are not treated as database identities. The backend resolves names and relationships against Persons the current user can access. Unresolved names remain explicit parser output and do not grant access to any Person or document.

The backend uses the parsed filters to search and rank documents. Natural-language retrieval searches both segment and summary embeddings, then combines semantic relevance with the structured author, emotion, theme, and date criteria returned by the worker. The response should include the interpreted query so the UI can show what the system understood.

The search response should explain why a result matched and preserve enough source location information to open the relevant page, span range, or audio timestamp.

## Natural-language ranking

Each ranking component is normalized to a value from `0` to `1`:

- **Author match** — exact person, alias, or resolved relationship match.
- **Emotion match** — match between requested emotions and document or segment classifications.
- **Theme match** — overlap between requested themes and document or segment themes.
- **Vector relevance** — normalized similarity from segment and summary embeddings.
- **Date match** — overlap between the requested date range and the document date or date range.

The initial default weights are configurable and may be revised after evaluation:

```text
author:  0.25
emotion: 0.10
theme:   0.20
vector:  0.30
date:    0.15
```

Only criteria present in the parsed query contribute to the score. The active weights are renormalized so a query that does not specify an emotion is not penalized for lacking an emotion match.

```text
score = Σ(active_weight × component_score) / Σ(active_weight)
```

Results are ordered from highest score to lowest score. Each result should expose the total score and component contributions so users and developers can understand the ranking. A vector match may provide the source segment or summary that contributed the strongest semantic relevance.

Theme matching may use the proportion of requested themes matched. Date matching should distinguish an exact date match, range overlap, and no overlap rather than treating dates as a simple equality test.

Result shape:

```json
{
  "document_id": "uuid",
  "segment_id": "uuid",
  "score": 0.91,
  "match_type": "exact | semantic | filtered",
  "vector_source": "segment | summary | null",
  "score_components": {
    "author": 1.0,
    "emotion": null,
    "theme": 0.75,
    "vector": 0.88,
    "date": null
  },
  "snippet": "...",
  "location": {
    "page_id": "uuid",
    "first_span_id": "uuid",
    "last_span_id": "uuid",
    "audio_start": null,
    "audio_end": null
  }
}
```

The response also includes pagination metadata and, for natural-language searches, the validated interpreted query.

## Taxonomies and versions

Emotion and theme taxonomies are configuration, not hard-coded API behavior. A classification result should record the taxonomy and model versions so existing results remain interpretable when the vocabulary changes.
