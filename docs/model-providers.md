# Model providers

Implemented workers select deployment-wide providers independently for normalization,
classification, and embeddings. Per-user overrides and configurable provider settings from the UI
remain future work. Summarization and alternative OCR providers are not implemented.

## Provider configuration

Deployment-wide defaults are configured with worker environment variables. Current jobs use Ollama for normalization and classification by default; OpenAI-compatible normalization and direct Jev classification can be selected with provider defaults. Embedding jobs use the configured Ollama or OpenAI-compatible provider. Per-user overrides are future work.

Each task configuration should include:

```text
task
provider_type
model
model_version
endpoint
authentication_secret
device (cpu | gpu, for local providers)
configuration
enabled
```

Provider settings should support an installation default and an optional user-specific override. The effective configuration is the user's override when present, otherwise the installation default. Secrets are stored by reference in a secret store or protected configuration layer rather than in ordinary document or job records.

Remote providers do not use the local device setting. Provider credentials are stored as secrets and are never included in ordinary job payloads or processing results.

Only Ollama-bound normalization, classification, segment embedding, and semantic query embedding request admission from the authenticated Go internal API; spellcheck-only OCR normalization does not. **Only the Go API talks to Valkey** and owns the shared lease (using its existing `VALKEY_ADDRESS`); Python has no Valkey connection or Redis dependency. Go renews/releases leases only for the current owner. The lease expires after 60 seconds if a worker disappears; renewal loss cancels work and fails closed. Waiting document attempts stay accepted and continue heartbeating; they become running only after admission. OpenAI-compatible and direct Jev jobs bypass admission and can run concurrently. All Go API replicas sharing one Ollama resource must use the same Valkey. A query waiting behind long Ollama work may hit the API timeout and return an unavailable error; it never falls back to lexical search.

Derived stages retain the provenance applicable to that stage. Current transcription and
normalization records include provider, model, model version, and configuration/prompt
versions; segmentation records its configuration and source normalization version. Planned
enrichment stages must additionally retain taxonomy, source revision, and confidence where
applicable.

## Normalization

`DEFAULT_NORMALIZATION_PROVIDER` selects `ollama` (default) or `openai`. Configure `OLLAMA_ENDPOINT` and `OLLAMA_NORMALIZATION_MODEL` (default `qwen3:4b`) for Ollama. Ollama's native chat API is used; optional `OLLAMA_API_KEY` is sent as a bearer token when non-empty. OpenAI-compatible normalization uses `OPENAI_ENDPOINT` (default `https://api.openai.com/v1`), required `OPENAI_API_KEY`, and `OPENAI_NORMALIZATION_MODEL` (default `gpt-6-luna`) through `/chat/completions`. Both providers share the same prompt and validation pipeline. `OPENAI_ENDPOINT` and remote Jev endpoints should use HTTPS; Ollama may use HTTP for trusted local deployments. Provider/model provenance is stored for every normalization run.
Tika-extracted typed text uses a separate prompt version that normalizes for downstream
search but does not propose transcription corrections.

The worker image includes Hunspell and an English dictionary. For OCR only,
`SPELLCHECK_TRANSCRIPTION_SUGGESTIONS` and `LLM_TRANSCRIPTION_SUGGESTIONS` are strict
booleans (default `true`). Spellcheck proposes candidates without changing text; when
the LLM is enabled it vets those candidates, may add its own choices, and emits one
reviewable suggestion per source range with up to eight replacement options.
Options indicate whether they came from spellcheck, the LLM, or both. The LLM's OCR
`normalized_content` is ignored: OCR text remains unchanged until an editor accepts
a suggestion or directly edits it. If the LLM flag is off, OCR normalization works
without Ollama and uses unvetted spellcheck options (or no options when both flags
are off). Tika/typed-text normalization still uses Ollama regardless of these OCR
suggestion flags. The configuration version records both flag values.

## OCR and handwriting recognition

The current provider is local PaddleOCR with the English model on CPU. OpenAI-compatible
vision endpoints and user-selectable OCR providers are planned.

```text
provider_type: paddleocr_local | openai_compatible
device: cpu | gpu (local provider only)
```

The worker validates and normalizes the provider response into document spans with content, confidence, and visual geometry.

## Embeddings

Once segmentation succeeds, an independent durable embedding job embeds every segment in batches and stores vectors in versioned embedding runs. `DEFAULT_EMBEDDING_PROVIDER` defaults to `ollama` and accepts `ollama` or `openai`; `OLLAMA_EMBEDDING_MODEL` defaults to `bge-m3`, and `OPENAI_EMBEDDING_MODEL` defaults to `text-embedding-3-small`. Ollama uses `/api/embed` and optional `OLLAMA_API_KEY`; OpenAI-compatible endpoints use `/embeddings` and require `OPENAI_API_KEY`. The run records provider, model/version, vector dimensions, cosine metric, and the source segmentation run; each vector is content-hash checked. Changing models or dimensions creates a separate run. Semantic query embedding uses the same configured provider/profile; Ollama's default `bge-m3` model provides multilingual 1024-dimensional embeddings; HNSW retrieval supports that profile and the 1536-dimensional OpenAI default. The 768-dimensional Nomic profile remains indexed for existing records. Pull `bge-m3` on the Ollama host before deploying the worker change. After the worker is using BGE-M3 and migrations are applied, run `make reembed-bge-m3-existing` to queue latest segmented documents that do not yet have BGE-M3 vectors; the server's durable-job reconciler dispatches them.

## Summarization

**Planned.** Summarization is not implemented in the current processing slice.

Summarization may use:

- a local or hosted Hugging Face model;
- an Ollama endpoint;
- an OpenAI-compatible generation endpoint.

The configuration should support generation limits and provider-specific settings such as temperature. Summaries are derived from normalized segment text and retain the source revision and prompt version.

## Emotion and theme classification

Segment-level classification uses the emotion options, descriptions, themes, theme descriptions, and layered algorithm from `emotion-options-experiment`. The first request scores six base emotions and ten overarching theme groups; a second request evaluates specific themes only within groups above the provider's yes threshold; a final Choice request selects one nuanced emotion. Specific-theme questions are chunked to the provider limit: 64 per Nimble request and 255 per Jev request; chunks are reduced adaptively if SystemOne reports a context-size error. `DEFAULT_CLASSIFICATION_PROVIDER` defaults to `ollama` (Nimble's Jev-compatible SystemOne interface) or can be set to `jev`. Ollama uses `${OLLAMA_ENDPOINT}/v1/systemone`, model `nimble`, and optional `OLLAMA_API_KEY`. Direct Jev uses `JEV_ENDPOINT` (default `https://api.typesafe.ai/v1/systemone`), required `JEV_API_KEY`, and `JEV_CLASSIFICATION_MODEL` (default `jev-latest`). `OLLAMA_CLASSIFICATION_YES_THRESHOLD` defaults to `0.6`; `JEV_CLASSIFICATION_YES_THRESHOLD` defaults to `0.5`. Each is applied to both base emotion and theme Noul scores. Ollama requests include `options.num_ctx`, configured by `OLLAMA_CLASSIFICATION_NUM_CTX` (default `32768`); set this to a value supported by the model/server, keeping in mind that larger contexts consume more memory. Nimble classification uses `OLLAMA_TIMEOUT_SECONDS` (default `300`) to allow longer CPU inference. The selected provider, model, taxonomy versions, and effective threshold are recorded on classification runs.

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
