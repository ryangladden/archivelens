# Segment classification implementation

Status: **backend/worker classification and viewer read flow implemented**. Taxonomies, two-pass Jev-compatible client, deployment-wide provider defaults, versioned SQL tables, durable queueing, authenticated segment input/result API, worker handler, validation, completion, permission-filtered read endpoint, and per-segment viewer tags are implemented. Editors/owners can start reclassification without replacing historical results. Search integration is not implemented. Migration `000023` is applied in development. Ollama/Nimble is the default classification provider; direct Jev is selectable using `DEFAULT_CLASSIFICATION_PROVIDER=jev`. A private `deploy/.env.jev` may provide `JEV_API_KEY` (never commit this file); Ollama-compatible endpoints may omit `OLLAMA_API_KEY`.

## Contract

Classify each `document_segments` row using the effective reviewed text saved in its segmentation run. Pass one is a single Jev System One request with five named Noul questions (`joy`, `sadness`, `anger`, `fear`, `neutral`) and all 96 independent theme Noul questions. Scores are returned by Jev; ArchiveLens applies independently configurable base and theme thresholds (defaults 0.5). Pass two is always a request with one Choice question over secondary emotions eligible for the qualifying non-neutral bases, plus `calm` and `neutral` fallbacks. Return one secondary emotion and its base mapping. Treat text as untrusted input, and classify expressed tone rather than making claims about a person's condition.

The versioned catalogs live at `workers/python/archive_worker/taxonomies/`. The implementation is `classification.py`. Jev's request uses `state`, `questions`, `model`, and Bearer authorization. The two passes must be per-segment; never send the entire document as the unit of classification. Retain all base/theme scores, the selected secondary, thresholds, taxonomy versions, provider/model version, and the exact segmentation run and segment identity. Do not treat scores as calibrated probabilities. Raw request/response must not go to ordinary logs because they contain document text.

## Remaining implementation

1. Classification is not yet part of search. Segment cards link to their first page when page geometry exists; text-block segments without pages use their ordinal, so source span navigation still needs design.
2. Add PostgreSQL integration and cross-user authorization tests for partial batches, retries, reruns after edits, and historical-version preservation. Unit tests cover taxonomy/score validation, durable requeue, and worker orchestration. Run real Jev smoke tests with a test key and record request IDs safely.
3. Keep provider API keys only in worker environment/secrets, never in job payloads, browser responses, or logs. Missing credentials for the selected direct OpenAI/Jev provider are a safe configuration failure; Ollama-compatible local endpoints may be unauthenticated.

Custom taxonomies are not exposed in the UI yet. The versioned catalog format and run metadata should make later custom catalogs possible without rewriting historical result interpretation.
