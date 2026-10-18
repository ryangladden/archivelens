# Search design

**Planned.** Search endpoints, indexes, embeddings, and natural-language query parsing are not
implemented in the current slice. This document records the intended design.

The development database includes VectorChord, but the application does not yet generate
embeddings or execute search queries. The proposed ranking, filters, endpoint shapes, and query
prompt below are design material, not current API behavior.

Archive Lens supports three complementary search modes.

## Public endpoint

All modes use:

```text
POST /api/v1/search
```

Request shape:

```json
{
  "mode": "exact | context | natural",
  "query": "letters from my grandmother about moving west",
  "filters": {
    "document_types": [],
    "themes": [],
    "emotions": [],
    "from": null,
    "to": null,
    "person_ids": []
  },
  "page": 1,
  "limit": 25
}
```

The backend enforces resource permissions before returning results. Search must not expose an inaccessible document, segment, person, or metadata field.

## Strict search

Exact or token-based search operates over document segments and permitted metadata. Results should identify the matching document, segment, and source location. Summaries are not part of exact text search because they may contain words that do not occur in the source transcription.

Exact searches are executed by the Go backend without calling the Python worker. Segment search uses the current searchable segment text derived from normalized transcription, with source locations pointing back to the underlying spans.

## Context-aware search

Queries and overlapping document windows are embedded into the PostgreSQL vector store. Windows are built from normalized transcription. Results combine semantic similarity with permission checks, metadata filters, and text locations.

The backend sends the query to the Python worker and receives an embedding with model, version, dimensions, and metric metadata. The backend performs vector searches against both segment embeddings and summary embeddings, then combines and deduplicates results by document and source location. It rejects embeddings that do not match the active index configuration.

Internal embedding endpoint:

```text
POST /internal/v1/query/embed
```

The worker does not access the database or vector store.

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
