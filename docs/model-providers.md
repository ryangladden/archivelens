# Model providers

The planned provider design configures model selection independently for each processing task.
An installation may use different local or remote providers for OCR, embeddings, summarization,
and classification.

## Provider configuration

Deployment-wide defaults are configured with worker environment variables. Current jobs use Ollama for normalization and Jev-compatible Nimble for classification by default; OpenAI-compatible normalization and direct Jev classification can be selected with provider defaults. Embedding provider/model defaults are parsed and documented, but embedding generation remains unimplemented. Per-user overrides are future work.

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

**Planned.** Embedding generation is not implemented yet. `DEFAULT_EMBEDDING_PROVIDER` defaults to `ollama` and accepts `ollama` or `openai`; `OLLAMA_EMBEDDING_MODEL` defaults to `nomic-embed-text`, and `OPENAI_EMBEDDING_MODEL` defaults to `text-embedding-3-small`. These variables do not queue or generate embeddings until that stage is implemented. The eventual embedding configuration must record dimensions and model/version; changing dimensions or models requires a versioned index and regenerated vectors.

## Summarization

**Planned.** Summarization is not implemented in the current processing slice.

Summarization may use:

- a local or hosted Hugging Face model;
- an Ollama endpoint;
- an OpenAI-compatible generation endpoint.

The configuration should support generation limits and provider-specific settings such as temperature. Summaries are derived from normalized segment text and retain the source revision and prompt version.

## Emotion and theme classification

Segment-level Jev-compatible classification is implemented. `DEFAULT_CLASSIFICATION_PROVIDER` defaults to `ollama` (the Jev-compatible SystemOne interface served by Nimble) or can be set to `jev`. The Ollama-compatible endpoint is `${OLLAMA_ENDPOINT}/v1/systemone`, with `OLLAMA_CLASSIFICATION_MODEL` defaulting to `nimble`; `OLLAMA_API_KEY` is optional. Direct Jev uses `JEV_ENDPOINT` (default `https://api.typesafe.ai/v1/systemone`), required `JEV_API_KEY`, and `JEV_CLASSIFICATION_MODEL` (default `jev-latest`). Base/theme thresholds remain configurable. The selected provider, model, taxonomy, and effective thresholds are recorded on classification runs.

The classification contract is:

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

Emotion is single-choice. Themes are multi-label. All provider outputs are validated against the configured enums; unknown labels are rejected. Generative providers should use schema-constrained output where supported, and the raw response or a diagnostic reference should be retained for troubleshooting.

## Provider health and failure

Provider configuration should be tested before it is enabled. Processing jobs record provider
failures on the attempt and retain document stage state separately. Transport failures,
timeouts, HTTP 408/429, and HTTP 5xx responses are retryable. Missing configuration, invalid
models reported through provider 4xx responses, and malformed structured responses are
non-automatic-retry failures. Administrators can retry them after correcting configuration.
