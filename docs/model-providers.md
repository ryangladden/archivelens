# Model providers

Implemented workers select deployment-wide providers independently for normalization,
classification, and embeddings. Per-user overrides and configurable provider settings from the UI
remain future work. Summarization and alternative OCR recognition providers are not implemented.

## Provider configuration

Provider routing is owned by the Python worker. Legacy deployments may continue to use the environment-variable defaults below. For new routing, set `WORKER_MODEL_CONFIG_PATH` to a read-only YAML file; when set, that file is authoritative and missing provider names, task assignments, or referenced credentials fail worker startup. Legacy provider environment variables never fill gaps in YAML. The Go API and browser receive neither provider credentials nor provider routing configuration. The Compose worker mounts `workers/python/model-providers.example.yaml` at `/etc/archivelens/model-providers.yaml` but leaves YAML mode inactive by default. To activate it, set `WORKER_MODEL_CONFIG_FILE=../workers/python/model-providers.yaml` and `WORKER_MODEL_CONFIG_PATH=/etc/archivelens/model-providers.yaml` in the Compose environment, then supply referenced credentials to the worker only (for example `HOSTED_OPENAI_API_KEY`, `LLAMA_SWAP_API_KEY`, and the existing `JEV_API_KEY`). Keep the config file and credentials out of Git.

Version 1 YAML has `providers`, optional per-task `defaults`, and per-task `tasks`. Every supported task must resolve to one provider and model: `normalization`, `classification`, `document_embedding`, `query_embedding`, `discovery_interpretation`, `discovery_decisions`, `ocr_correction`, and `ocr_person_suggestions`. Provider entries use `ollama`, `openai_compatible`, or `systemone_jev`, an absolute endpoint URL, and an optional `api_key_env` *name*, never an inline secret. OpenAI-compatible and SystemOne providers require their referenced nonempty credential at startup; Ollama may run without a key. Remote HTTPS and Ollama HTTP(S) endpoints are validated without embedding userinfo, query strings, or fragments. No provider failure triggers fallback. Discovery accepts only the `openai_compatible` + `systemone_jev` or `ollama` + `ollama` pairing. OCR correction and Person-suggestion tasks accept either Ollama or OpenAI-compatible providers, and both tasks must share the same provider connection. `systemone_jev` is not supported for OCR suggestions. Per-user overrides are future work.

Version 1 task assignments store provider references, task model names, and embedding `space_id`; provider entries carry endpoint URLs and optional credential environment-variable names, never inline secrets. Provider entries and task assignment/default entries may set `timeout_seconds`: a task value overrides the selected provider entry, which overrides the provider-type default. Defaults are 120 seconds for OpenAI-compatible, 30 seconds for SystemOne Jev, and 300 seconds for Ollama. Values must be finite, positive seconds no greater than 3600. Provider-level values apply to all tasks using that provider alias; task-level values apply only to that task. These are individual HTTP-request timeouts, not whole-job deadlines, so batching, chunk splitting, and retries can extend total job duration. In YAML mode, legacy timeout environment variables do not override YAML or fill omissions. For legacy environment-only routing, `OLLAMA_TIMEOUT_SECONDS` and `JEV_TIMEOUT_SECONDS` remain supported (defaults 300 and 120 seconds, respectively), preserving the historical Jev allowance.

The optional task-only `reasoning_level` accepts `none`, `low`, `medium`, or `high` on `normalization`, `discovery_interpretation`, `ocr_correction`, and `ocr_person_suggestions`; omission means `none`. It is rejected on all other tasks and on provider entries. Requests map it to Ollama's `think` setting, OpenAI Responses' `reasoning.effort`, or Chat Completions' `reasoning_effort`. For a provider marked `ocr_backend: llama_cpp`, requests also set `chat_template_kwargs.enable_thinking` to false for `none` and true otherwise. That llama.cpp template switch is binary; `low`/`medium`/`high` are forwarded as an effort hint where supported, but a backend may only honor the on/off switch.

An OpenAI-compatible provider may optionally declare `ocr_backend: llama_cpp` when its endpoint actually implements llama.cpp's compatible chat API. That marker enables llama.cpp-specific OCR schema and template thinking controls for OCR and normalization; unmarked OpenAI-compatible providers retain generic JSON-object mode. Observed model versions and vector dimensions come from the worker response and are recorded on the durable run. The YAML feature does not add per-user routing or device selection. Secrets are never included in ordinary job payloads or processing results.

The `classification` task contains only provider/model routing. Classification labels, criteria, thresholds, and gating are configured separately in the top-level deployment-wide `classification` section documented by `config/classification-taxonomy.example.yaml`; they are not provider settings. The same file must be mounted into both the API and worker. `JEV_CLASSIFICATION_YES_THRESHOLD` remains only for Discovery's separate query-intent decision gate, not segment classification.

Ollama-bound normalization, classification, segment embedding, semantic query embedding, and OCR suggestion passes request admission from the authenticated Go internal API; identity-only OCR normalization does not. OpenAI-compatible OCR passes bypass the Ollama lease. **Only the Go API talks to Valkey** and owns the shared lease (using its existing `VALKEY_ADDRESS`); Python has no Valkey connection or Redis dependency. Go renews/releases leases only for the current owner. The lease expires after 60 seconds if a worker disappears; renewal loss cancels work and fails closed. Waiting document attempts stay accepted and continue heartbeating; they become running only after admission. OpenAI-compatible and direct Jev jobs bypass admission and can run concurrently. All Go API replicas sharing one Ollama resource must use the same Valkey. A query waiting behind long Ollama work may hit the API timeout and return an unavailable error; it never falls back to lexical search.

Derived stages retain the provenance applicable to that stage. Current transcription and
normalization records include provider, model, model version, and configuration/prompt
versions; segmentation records its configuration and source normalization version. Planned
enrichment stages must additionally retain taxonomy, source revision, and confidence where
applicable.

## Normalization

`DEFAULT_NORMALIZATION_PROVIDER` selects `ollama` (default) or `openai`. Configure `OLLAMA_ENDPOINT` and `OLLAMA_NORMALIZATION_MODEL` (default `qwen3:4b`) for Ollama. Ollama's native chat API is used; optional `OLLAMA_API_KEY` is sent as a bearer token when non-empty. OpenAI-compatible normalization uses `OPENAI_ENDPOINT` (default `https://api.openai.com/v1`), required `OPENAI_API_KEY`, and `OPENAI_NORMALIZATION_MODEL` (default `gpt-6-luna`) through `/chat/completions`. Both providers share the same prompt and validation pipeline. `OPENAI_ENDPOINT` and remote Jev endpoints should use HTTPS; Ollama may use HTTP for trusted local deployments. Provider/model provenance is stored for every normalization run.
Extracted typed text (PDFium and historical Tika) uses a separate prompt version that normalizes for downstream
search but does not propose transcription corrections.

For OCR, `LLM_TRANSCRIPTION_SUGGESTIONS` is a strict boolean (default `true`).
The LLM proposes contextually supported OCR corrections and may include up to eight
reviewable replacement options per source range. It is instructed to avoid speculative
spelling changes and preserve names and historical spelling. New options are sourced
from the LLM; historical spellcheck options remain readable. The LLM's OCR
`normalized_content` is ignored: OCR text remains unchanged until an editor accepts
a suggestion or directly edits it. If the flag is off, OCR normalization passes text
through unchanged without a model. When enabled, PaddleOCR correction and Person-suggestion
passes use their shared `ocr_correction` / `ocr_person_suggestions` provider assignment,
independently of the typed-text normalization provider. PDFium/typed-text normalization still
uses the `normalization` assignment regardless of the OCR flag. The configuration version records
the flag and OCR provider/model profile.

## OCR and handwriting recognition

The current provider is local PaddleOCR with the English model on CPU. OpenAI-compatible
vision endpoints and user-selectable OCR providers are planned.

```text
provider_type: paddleocr_local | openai_compatible
device: cpu | gpu (local provider only)
```

The worker validates and normalizes the provider response into document spans with content, confidence, and visual geometry.

## Embeddings

Document and query embedding assignments must resolve to the exact same provider, model, and operator-managed `space_id`; startup rejects mismatches. The worker returns that non-secret ID with every document and query embedding. Migration 000039 persists it on each embedding run, and semantic/Discovery retrieval require an exact ID match in addition to provider, model, model version, configuration, dimensions, and metric. Choose an ID that names the vector space, not the credential or endpoint. Credential rotation does not change it; changing the vector space or model semantics requires a new ID and re-embedding. The legacy environment-only adapter derives a deterministic compatibility ID from stored provider/model names; switching to explicit YAML IDs intentionally makes old runs ineligible unless the same ID is configured.

Once segmentation succeeds, an independent durable embedding job embeds every segment in batches and stores vectors in versioned embedding runs. In legacy mode, `DEFAULT_EMBEDDING_PROVIDER` defaults to `ollama` and accepts `ollama` or `openai`; `OLLAMA_EMBEDDING_MODEL` defaults to `bge-m3`, and `OPENAI_EMBEDDING_MODEL` defaults to `text-embedding-3-small`. Ollama uses `/api/embed` and optional `OLLAMA_API_KEY`; OpenAI-compatible endpoints use `/embeddings` and require `OPENAI_API_KEY`. The run records provider, model/version, embedding-space ID, vector dimensions, cosine metric, and the source segmentation run; each vector is content-hash checked. Changing models or dimensions creates a separate run. Semantic query embedding uses the same exact configured profile; Ollama's default `bge-m3` model provides multilingual 1024-dimensional embeddings; HNSW retrieval supports that profile and the 1536-dimensional OpenAI default. The 768-dimensional Nomic profile remains indexed for existing records. Pull `bge-m3` on the Ollama host before deploying the worker change. The Go default for confirmed Discovery query v1 remains off; the development Compose stack explicitly enables it. It sends context through one authenticated query-embedding worker call, then exact-scans only the bounded permission-scoped set matching the returned complete profile, including embedding-space ID; its exact cosine scores are separate from `/api/v1/search`'s HNSW retrieval. The exact context path accepts 2560-dimensional OpenAI-compatible profiles such as the current llama-swap `qwen3-embedding` profile; this does not mean a 2560-dimensional HNSW index is available. After the worker is using BGE-M3 and migrations are applied, run `make reembed-bge-m3-existing` to queue latest segmented documents that do not yet have BGE-M3 vectors; the server's durable-job reconciler dispatches them.

## Summarization

**Planned.** Summarization is not implemented in the current processing slice.

Summarization may use:

- a local or hosted Hugging Face model;
- an Ollama endpoint;
- an OpenAI-compatible generation endpoint.

The configuration should support generation limits and provider-specific settings such as temperature. Summaries are derived from normalized segment text and retain the source revision and prompt version.

## Emotion and theme classification

Segment-level classification uses immutable built-in `emotions-v2` and additive `themes-v3` catalogs plus the validated deployment-wide taxonomy configuration. Defaults contain six base emotions, 32 secondary emotions, and 114 themes; emotion candidates are parent-gated by default and themes are direct by default. The taxonomy file can define global/per-tag thresholds, enable gating, field-override built-ins, and add custom tags with distinct classification and query criteria. Direct theme scoring evaluates every active theme in bounded 48-question batches; gated mode scores parent labels first and evaluates only children whose parents pass their individual thresholds. Secondary emotion candidates are independently scored when eligible; the highest score passing its tag threshold wins, ties break lexically, and `neutral` is the fallback. Scores are uncalibrated, not probabilities. SystemOne context-size errors trigger adaptive splitting.

Provider/model routing remains in `tasks.classification`: `DEFAULT_CLASSIFICATION_PROVIDER` defaults to Ollama (Nimble's Jev-compatible SystemOne interface) or can be set to `jev`. Ollama uses `${OLLAMA_ENDPOINT}/v1/systemone`, model `nimble`, and optional `OLLAMA_API_KEY`. Direct Jev uses `JEV_ENDPOINT` (default `https://api.typesafe.ai/v1/systemone`), required `JEV_API_KEY`, and `JEV_CLASSIFICATION_MODEL` (default `jev-latest`). Ollama requests include `options.num_ctx`, configured by `OLLAMA_CLASSIFICATION_NUM_CTX` (default `32768`). The worker sends the effective taxonomy hash and secondary-candidate scores to Go for validation; each new segment's bounded eligible-score map is persisted atomically with its selected label. Run manifests record catalog keys/definition hashes and the subset fully assessed across all persisted segment rows. Migration 000041 leaves legacy candidate-score maps NULL and removes historical secondary-label completeness claims unsupported by stored scores; it does not reconstruct those scores or change selected labels. An absent/unassessed label is unknown, never a verified nonmatch, and taxonomy edits do not trigger automatic reclassification.

## Discovery interpretation (in progress)

`DISCOVERY_QUERY_PROVIDER=openai` and `DISCOVERY_QUERY_MODEL=gpt-6-luna`
select the focused schema-constrained Responses API interpreter. Its
`discovery_interpretation` task's `reasoning_level` defaults to `none` and maps
to the Responses API's reasoning effort (or Ollama's `think` option for local
runs). `DISCOVERY_DECISION_PROVIDER=jev` and `DISCOVERY_DECISION_MODEL=jev-latest`
select the hosted SystemOne content-intent gate and taxonomy decisions. Only
the authenticated Python worker calls these HTTPS services; query text is
sent to both, but document content and private Person candidates are not.
Credentials are required for an interpretation attempt; a missing credential
fails closed. Explicit `ollama`/`ollama` remains available for local pilots.
The decision stage checks the deployed emotion/theme labels in batches of at
most 24. The gate converts Jev Noul signals to binary Yes/No using the existing
`JEV_CLASSIFICATION_YES_THRESHOLD` (default **0.5**); this is not a probability.
For the legacy interpretation-only preview, source-phrase and Go interpretation
checks remain a separate behavior. The newer assisted-entry route
`POST /api/v1/discovery/query/suggestions` uses decision prompt v2: a positive
Jev emotion/theme intent evaluates the corresponding deployed labels against
the whole query, including feelings attributed to another person. It does not
require regex-recognized or quoted phrases, and it does not expand or prune
proposals through a fixed related-label map. Jev's label signals select the
proposed exact (at least 0.85) or adjacent (at least 0.6 and below 0.85) tier;
these thresholds are synthetic and uncalibrated, not probabilities. Go checks
mechanical constraints such as deployed labels, valid tiers, duplicates,
conflicts, limits and decision completeness, but does not re-interpret label
fit through phrase anchoring or approved mappings. Suggestions remain editable
and require explicit user confirmation before the unchanged confirmed-query
path runs; labels are not document evidence. OpenAI does not provide an
immutable digest here (recorded as `unavailable`); Jev's actual serving version
is checked across batches and recorded. Never present either provider's aliases
as digests. The worker returns *unresolved* person names and raw relationship
phrases, never database identities or permissions. This does not implement a
public Discovery search. A feature-gated Go service validates taxonomy and
resolves exact names/private aliases within the user's Person permissions
without choosing among ambiguous names. A versioned Go-side family class
treats “relative” and “family member” identically; the model cannot expand it
on its own. The Go interpretation-only preview is wired but feature-gated off
by default.
The focused interpreter also returns bounded, exact quoted hints for requested
unsupported media, unresolved relative/decade time phrases, and self-authorship.
Go checks the quotes against the user's query and turns valid hints into
clarification codes; it no longer scans query keywords on its own. An
unsupported-media or self hint prevents author-ID resolution and a time hint
suppresses date filters. The Go API captures and sends a UTC reference date
for the worker prompt, then independently suggests calendar intervals for
quoted `last year` and `last month` (review-only, not applied filters).
Missing hints remain possible model omissions, **not** proof that media or time
intent is supported. Go still rejects any proposed absolute bound lacking a
matching explicit before/after direction and value; seasons, a user-local
timezone, and application of relative dates need a reviewed calendar contract. A model-only hard date exclusion is
downgraded to soft and flagged for confirmation.
Search retrieval and end-to-end *document evidence* authorization tests are
still required before user release. The local Ollama alternative requires
matching model digests; hosted providers use their explicitly different
provenance rules and fail closed on unsupported provider pairs. Each interpretation and decision request uses its own task-resolved timeout. The worker's existing 75-second Discovery operation deadline can still bound the combined interpretation workflow before either configured request timeout expires.

## OCR suggestion passes

OCR normalization uses separate structured-output calls for corrections and Person mentions.
In YAML mode, `ocr_correction` and `ocr_person_suggestions` may use either Ollama or an
OpenAI-compatible endpoint, but must share one provider connection; each task may select its
own model. In legacy environment mode they continue to use Ollama with
`OCR_CORRECTION_MODEL` and `OCR_PERSON_MODEL` (default `qwen3.5:9b`), independently of the
typed-text `OLLAMA_NORMALIZATION_MODEL` setting.

Ollama uses its native `/api/chat` request with the Pydantic JSON schema in `format`; each pass's task-level `reasoning_level` controls its `think` field and defaults to `false` (`none`). An OpenAI-compatible provider marked `ocr_backend: llama_cpp` uses `/chat/completions`, Pydantic-derived strict `json_schema`, the task's `reasoning_effort`, and `chat_template_kwargs.enable_thinking`; an unmarked provider uses the portable `json_object` response format and receives no llama.cpp-only parameter. Each pass can use a different reasoning level. Every response is still parsed and validated locally with the strict Pydantic models. Both passes use temperature zero. The configured LlamaSwap route accepted the llama.cpp request shape in a synthetic probe; its proxy did not expose a llama.cpp build version. The development Compose stack does not manage an Ollama service.

`OCR_OLLAMA_NUM_PREDICT` sets the output-token cap for either protocol; `OCR_OLLAMA_NUM_CTX` applies to Ollama only. `OCR_WINDOW_TARGETS=20`, `OCR_WINDOW_CONTEXT=5`, `OCR_INPUT_TOKEN_BUDGET=3200`, and `OCR_OUTPUT_RETRIES=1` are configurable. Targets count `TextSpan` objects, not physical lines: PaddleOCR and PDFium generally provide visual-line spans, while continuous-text extraction provides paragraph-like blocks of up to about 2,000 characters. The window budget applies to target and context span text, estimated at three characters per token; long-span splitting uses the same limit. Settings reserve 1,280 tokens for the measured prompt/schema and span-JSON overhead, then separately reserve the configured completion cap within Ollama's context size.

Very long spans are split into temporary, non-overlapping source-mapped chunks; only original span IDs and worker-computed Unicode code-point offsets are persisted. Neither OCR pass asks the model for offsets. An exact quote must occur once inside the identified target chunk and map back code-point-for-code-point to the original span. A repeat inside that chunk, invalid span ID, or context-only quote is rejected; the temporary chunk ID disambiguates the same quote when it occurs in a different target chunk. No fuzzy anchoring is used. All corrections require human review; no Person ID is automatically assigned. Chunk boundaries can still lose phrase context when no safe whitespace boundary is available. Ollama tasks use the shared Ollama admission lease; OpenAI-compatible tasks bypass it. With distinct correction and mention models, correction windows complete before mention windows to avoid per-window model swapping for local inference. The default 20/5 window remains a configurable baseline, not an asserted optimum; compare smaller windows before changing it. Every OCR HTTP request uses its task-resolved timeout; correction and Person-suggestion tasks may therefore use separate timeout overrides while sharing a provider connection. Reverting provider configuration creates no destructive edit: earlier normalization attempts remain versioned. Alternative OCR recognition providers remain future work.

In legacy environment-only routing, classification requests use `OLLAMA_TIMEOUT_SECONDS` (default `300`) for Ollama or `JEV_TIMEOUT_SECONDS` (default `120`) for SystemOne/Jev. With YAML routing, use the provider's `timeout_seconds` or a task-level `tasks.classification.timeout_seconds`; the SystemOne default is 30 seconds, and operators requiring the previously documented 120-second Jev allowance should explicitly configure 120 seconds at the provider or task level. Each provider request has its own timeout; adaptive splitting and retries may extend the total classification job duration. The selected provider, model, taxonomy versions, and effective threshold are recorded on classification runs.

The provider input/output contract is:

```json
{
  "emotion": "reflective",
  "themes": ["family_story", "memory_and_reflection"],
  "confidence": {
    "emotion": 0.82,
    "themes": {
      "family_story": 0.74,
      "memory_and_reflection": 0.91
    }
  }
}
```

Emotion is single-choice. Themes are multi-label. All provider outputs are validated against the configured enums; unknown labels are rejected. Providers should use schema-constrained output where supported. Do not log or retain raw provider requests/responses in ordinary diagnostics because they contain document text; store only validated results and safe failure metadata.

## Provider health and failure

Provider configuration should be tested before it is enabled. Processing jobs record provider
failures on the attempt and retain document stage state separately. Transport failures,
timeouts, HTTP 408/429, and HTTP 5xx responses are retryable. Missing configuration, invalid
models reported through provider 4xx responses, and malformed structured responses are
non-automatic-retry failures. Administrators can retry them after correcting configuration.
