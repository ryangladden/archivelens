# Model providers

The planned provider design configures model selection independently for each processing task.
An installation may use different local or remote providers for OCR, embeddings, summarization,
and classification.

## Provider configuration

The database-backed, per-user provider configuration described in this section is planned.
Current OCR settings and Ollama normalization settings are deployment environment variables.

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

The current normalization provider is an externally managed Ollama endpoint. Archive Lens does
not start or manage Ollama and does not pull models. Configure the Python worker with
`OLLAMA_ENDPOINT`; `OLLAMA_MODEL` defaults to `qwen3:4b`, which must already exist at that
endpoint. The worker uses Ollama's schema-constrained chat response, disables thinking, and
sets temperature to zero. An unset endpoint does not make the worker unhealthy; a normalization
attempt fails once with a non-automatic-retry configuration error and can be retried by an
administrator after configuration.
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

**Planned.** Embedding generation is not implemented in the current processing slice.

Embeddings are local by default. Users may configure:

- a local Hugging Face embedding model;
- an Ollama embedding endpoint;
- an OpenAI-compatible embedding endpoint.

The embedding configuration records vector dimensions and distance metric. Changing the embedding model, dimensions, or metric creates a new embedding version and requires dependent vectors to be regenerated.

## Summarization

**Planned.** Summarization is not implemented in the current processing slice.

Summarization may use:

- a local or hosted Hugging Face model;
- an Ollama endpoint;
- an OpenAI-compatible generation endpoint.

The configuration should support generation limits and provider-specific settings such as temperature. Summaries are derived from normalized segment text and retain the source revision and prompt version.

## Emotion and theme classification

**Planned.** Emotion and theme classification are not implemented in the current processing
slice.

Jev-compatible classification is the preferred provider. Other supported provider types are:

- OpenAI-compatible structured-output endpoint;
- Ollama structured-output endpoint;
- local Hugging Face sequence classifier;
- local structured-output model server, such as vLLM, llama.cpp, or Hugging Face Text Generation Inference;
- optional deterministic rules or keyword provider for testing and low-resource installations.

Fixed-label Hugging Face sequence classifiers return probabilities directly and are useful when the taxonomy is stable. Generative providers must return data matching the classification schema and are useful when prompts or taxonomies require more flexibility.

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
