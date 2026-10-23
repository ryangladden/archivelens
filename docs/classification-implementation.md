# Segment classification implementation

Status: **backend/worker classification pipeline implemented**. Taxonomies, two-pass Jev client, configuration parsing, versioned SQL tables, durable classification queue creation after segmentation, authenticated segment input/result API, worker job handler, validation, and completion are implemented. There is no public read API or UI for viewing tags and no search integration yet. The migration was applied to the development database; the running API and worker images have not been updated for this change. Jev is not configured in the development `.env`; without `JEV_API_KEY`, classification jobs will fail with a safe configuration error and can be retried after configuration.

## Contract

Classify each `document_segments` row using the effective reviewed text saved in its segmentation run. Pass one is a single Jev System One request with five named Noul questions (`joy`, `sadness`, `anger`, `fear`, `neutral`) and all 96 independent theme Noul questions. Scores are returned by Jev; ArchiveLens applies independently configurable base and theme thresholds (defaults 0.5). Pass two is always a request with one Choice question over secondary emotions eligible for the qualifying non-neutral bases, plus `calm` and `neutral` fallbacks. Return one secondary emotion and its base mapping. Treat text as untrusted input, and classify expressed tone rather than making claims about a person's condition.

The versioned catalogs live at `workers/python/archive_worker/taxonomies/`. The implementation is `classification.py`. Jev's request uses `state`, `questions`, `model`, and Bearer authorization. The two passes must be per-segment; never send the entire document as the unit of classification. Retain all base/theme scores, the selected secondary, thresholds, taxonomy versions, provider/model version, and the exact segmentation run and segment identity. Do not treat scores as calibrated probabilities. Raw request/response must not go to ordinary logs because they contain document text.

## Remaining implementation

1. Add a permission-filtered public read endpoint and show segment tags with navigation to their source span/page. Classification is not yet part of search.
2. Add PostgreSQL integration and cross-user authorization tests for partial batches, retries, reruns after edits, and historical-version preservation. Unit tests cover taxonomy/score validation and worker orchestration. Run real Jev smoke tests with a test key and record request IDs safely.
3. Configure `JEV_API_KEY` only in the worker, never in job payloads, browser responses, or logs. An empty key is an explicit non-automatic-retry configuration error, independently of successful segmentation.

Custom taxonomies are not exposed in the UI yet. The versioned catalog format and run metadata should make later custom catalogs possible without rewriting historical result interpretation.
