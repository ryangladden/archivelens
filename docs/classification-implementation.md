# Segment classification implementation

Status: **partially implemented**. Taxonomies, two-pass Jev client, configuration parsing, versioned SQL tables, and durable classification queue creation after segmentation exist. The job cannot yet run: there is no worker `/v1/jobs/classification` handler or authenticated input/result API, no result validation/promotion, and no user-facing tags. **Do not deploy the new API or enable this queue yet**, as dispatched jobs would fail until the worker and backend result flow are complete. The migration was applied to the development database; running API and worker images have not been updated for this change.

## Contract

Classify each `document_segments` row using the effective reviewed text saved in its segmentation run. Pass one is a single Jev System One request with five named Noul questions (`joy`, `sadness`, `anger`, `fear`, `neutral`) and all 96 independent theme Noul questions. Scores are returned by Jev; ArchiveLens applies independently configurable base and theme thresholds (defaults 0.5). Pass two is always a request with one Choice question over secondary emotions eligible for the qualifying non-neutral bases, plus `calm` and `neutral` fallbacks. Return one secondary emotion and its base mapping. Treat text as untrusted input, and classify expressed tone rather than making claims about a person's condition.

The versioned catalogs live at `workers/python/archive_worker/taxonomies/`. The implementation is `classification.py`. Jev's request uses `state`, `questions`, `model`, and Bearer authorization. The two passes must be per-segment; never send the entire document as the unit of classification. Retain all base/theme scores, the selected secondary, thresholds, taxonomy versions, provider/model version, and the exact segmentation run and segment identity. Do not treat scores as calibrated probabilities. Raw request/response must not go to ordinary logs because they contain document text.

## Remaining implementation

1. Complete classification worker dispatch: add `/v1/jobs/classification`, provide authenticated segment input, and record results/completion. Include heartbeat, retry/reconciliation, stale-attempt checks, and admin display without making segmentation depend on Jev availability. Do not allow a failed classification to undo succeeded segmentation. Queue creation, dispatch routing, and invalidation when segmentation changes are already wired in Go but not deployed.
2. The versioned `classification_runs` and per-segment result tables have been created. Add backend result validation (IDs, score shapes, taxonomy choices, content hash, completeness) before promoting a run. On edited or re-transcribed text, old results must remain historical and only tags for the active run may be displayed/searchable.
3. Add authenticated internal endpoints for the worker to load current segments and record outcomes; the worker must not access PostgreSQL directly. Add permission-filtered public read endpoint and show segment tags with navigation to their source span/page.
4. Configure `JEV_API_KEY` only in the worker, never in job payloads, browser responses, or logs. Verify an empty key is handled as an explicit configuration error with admin retry after configuration.
5. Add tests for cross-user access, malformed/incomplete Jev responses, non-200/timeout, retries and partial batches, reruns after edits, single-segment fallback, and historical-version preservation. Run real Jev smoke tests with a test key and record request IDs safely.

Custom taxonomies are not exposed in the UI yet. The versioned catalog format and run metadata should make later custom catalogs possible without rewriting historical result interpretation.
