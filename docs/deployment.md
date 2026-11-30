# Containerized deployment

The `v0.0.3` image-only alpha deployment is documented in [`docker/README.md`](../docker/README.md); repository-root `compose.prod.yaml` builds `0.0.3` server, ML CPU and ML GPU images. The published `v0.0.2` tag retains its distinct server, init, CPU and GPU images and fresh-only bootstrap behavior. Production deployment remains separately authorized. The server image embeds a static SvelteKit SPA; the separate CPU and GPU Compose files own VectorChord and Valkey, but use external RustFS plus one-shot database-migration and bucket/CORS initializers. The new server binary bundles ordered migrations through 000041 and supports a Go migration mode; separate one-shot Compose jobs use the same server image for database and storage initialization. Known `v0.0.2` bootstrap databases can be adopted; untracked or partially initialized schemas fail closed. Bucket initialization generates an exact-origin CORS policy and replaces the bucket policy; use a dedicated bucket. The long-running API does not receive bucket-admin credentials. The GPU build uses approximately **4.53 GB of compressed image blobs and 8.01 GB of uncompressed layers**; Docker reports 12.54 GB of local image storage accounting for both. It exceeds the provisional ~3 GB transfer target and has not been validated on an NVIDIA runtime; do not claim a GPU release-ready image from a successful build. The target host must supply driver and Container Toolkit support for real GPU inference. Operators supply private provider routing and secrets by mounts/env files; model and taxonomy choice must satisfy existing validators and stored-profile compatibility. No database backup procedure has been selected, so existing production data cannot be assumed recoverable after migration.

Archive Lens development runs as a group of containers. Development builds separate API,
frontend, and Python-worker images; the alpha production release combines the static frontend
and API in the server image and has CPU/GPU worker variants. Infrastructure services use existing images.

## Containers

```text
api (Go API and job dispatcher)
web (Svelte frontend)
python-worker
tika (optional `pdf-compare` profile)
postgres (VectorChord PostgreSQL image)
valkey
rustfs
adminer
valkey-admin
```

Ollama is not a Compose service. Normalization connects to an externally managed Ollama
endpoint through `OLLAMA_ENDPOINT`.
PDF text extraction now runs locally through PDFium in the worker. Tika is opt-in for the
local PDF comparison tool (`docker compose -f deploy/compose.dev.yaml --profile pdf-compare up -d tika`),
and listens only on `127.0.0.1:9998` by default. New processing jobs do not call it.
It is not required for production PDF processing.
RustFS CORS exposes the response headers PDF.js needs for ranged reads. On an existing
development bucket, reapply the CORS configuration with
`docker compose -f deploy/compose.dev.yaml run --rm rustfs-init`.

### Repository-owned images

#### `api`

The production server image contains the Go API, job dispatcher and static frontend; the development API image also contains the frontend assets, but development normally runs a separate Vite server. The API is the control plane and the only application container with direct access to PostgreSQL/VectorChord, Valkey, and RustFS.

It:

- exposes the public and internal APIs;
- dispatches Asynq jobs to Python workers;
- issues pre-signed RustFS URLs;
- records processing state and worker results.

#### `web`

The separate web image runs the SvelteKit Vite development server and proxies `/api` requests to the API in development. Production serves its static web build from the Go server image, with same-origin `/api`; it does not run Vite or a separate Node web service.

#### `python-worker`

The Python worker image contains document-processing code and its configured local model runtimes. Workers are stateless apart from temporary working files and optional model caches.

Workers communicate with the API, use pre-signed RustFS URLs, and call the externally managed
Ollama endpoint when normalization is configured. PDFium renders PDF pages and LibreOffice converts supported typed
documents locally. Workers do not access PostgreSQL, Valkey, or RustFS with service credentials.

Multiple worker replicas may run concurrently. Job attempts must be idempotent so a retry or duplicate delivery cannot corrupt document state.

For NVIDIA GPU development, install a compatible NVIDIA driver and NVIDIA Container Toolkit on the host, then start the stack with `make dev-up-nvidia` (or pass both `deploy/compose.dev.yaml` and `deploy/compose.dev.nvidia.yaml` to Compose). The override builds `workers/python/Dockerfile.nvidia` as `archivelens-worker:nvidia`, enables GPU device access, and sets `OCR_DEVICE=gpu`. This image uses the CUDA 12.6 PaddlePaddle GPU wheel; its CUDA/cuDNN runtime must stay compatible with that wheel. The regular worker image remains CPU-only and unchanged. No separate worker application code is needed: OCR device selection is already configurable. Verify GPU access in the running worker with `python -c 'import paddle; print(paddle.device.get_device(), paddle.device.is_compiled_with_cuda())'` and confirm Paddle reports CUDA support before processing OCR jobs.

### Infrastructure images

The deployment uses existing images for:

- **VectorChord** — PostgreSQL with vector search support;
- **Valkey** — Redis-compatible queue backend for Asynq;
- **RustFS** — S3-compatible object storage;
Model servers remain externally managed.

Image names and versions are deployment configuration rather than application source code. Production deployments should pin image versions instead of using floating tags.

## Network boundaries

Application containers communicate over the Compose network. In development, the frontend,
API, RustFS API/console, PostgreSQL, Adminer, and Valkey Admin expose configurable host ports.
A production deployment should expose only the frontend/API entry point and the RustFS endpoint
needed for valid pre-signed browser requests. The optional comparison-only Tika service
binds to localhost rather than a public interface.

```text
Browser ──HTTPS──> web ──> api
                            ├── PostgreSQL / VectorChord
                            ├── Valkey
                            ├── RustFS
                            └── Python worker ──> Ollama (external, optional)
```

PostgreSQL, Valkey, administration tools, and model providers should not be exposed directly to
users in production. RustFS may expose an S3 endpoint for pre-signed browser uploads and
downloads, but access must require a valid pre-signed request.

## Persistent storage

The following data requires persistent volumes or an external durable service:

- VectorChord PostgreSQL data;
- RustFS buckets and object metadata;
- Valkey queue state, if queued jobs must survive restarts;
- optional Python worker model caches. The development Compose service mounts `paddle-model-cache` at `/var/lib/archivelens/paddle-cache` for Paddle/PaddleX model files; this named volume survives worker recreation. It is cache data and can be rebuilt if lost.

Temporary worker files may use ephemeral storage. Partial artifacts uploaded to RustFS are retained after failed or timed-out attempts according to the processing policy and should be cleaned up only by an explicit retention process.

## Configuration

Deployment configuration should provide:

- database connection settings;
- Valkey connection settings;
- RustFS endpoint, bucket, region, and credentials;
- worker service URL and service credentials;
- external Ollama endpoint and task-specific normalization/classification/embedding models;
- OpenAI-compatible endpoint, API key, and normalization/embedding models;
- Jev endpoint, API key, and classification model;
- worker-owned provider routing (`workers/python/model-providers.yaml`) and secret references;
- segmentation target/overlap and the same non-secret classification taxonomy file mounted into both API and worker;
- upload size and processing limits;
- public origin and cookie/session settings.

### Shared classification taxonomy

`config/classification-taxonomy.example.yaml` documents the non-secret deployment-wide taxonomy. Operators may set `CLASSIFICATION_TAXONOMY_CONFIG_FILE` in Compose to select a replacement; the Compose file bind-mounts the same source into the API and Python worker as `/etc/archivelens/classification-taxonomy.yaml`. Both processes must use identical contents or the API will reject worker results. Keep provider/model assignments and credentials in the separate worker-owned model-provider configuration. The YAML supports global and per-tag thresholds, include-defaults and gating options, built-in field overrides, custom tags with separate classification and query criteria, and one parent/child level. Unknown fields, duplicates, invalid references, out-of-range values, and oversized configurations fail closed at startup. Custom tags require both criteria; query criteria are not document evidence.

The active canonical SHA-256 hash and per-label definition hashes are recorded with classification runs. Run manifests separately record which labels were scored for every segment. Discovery may treat a miss as a nonmatch only when all requested keys have complete score coverage; otherwise it remains unknown. A taxonomy change does not automatically reclassify any document. A changed definition for an existing key does not erase same-key positive historical evidence. Review the inventory and separately approve any reclassification plan.

Development Compose uses the non-secret `config/classification-taxonomy.dev.yaml`: default catalogs included, emotion threshold `0.5`, theme threshold `0.5`, and direct scoring for both categories (`gated: false`). These values preserve the prior worker-local classification settings while keeping them separate from provider routing. The Compose-rendered API and worker mounts point to the same absolute source file, read-only, at `/etc/archivelens/classification-taxonomy.yaml`; Go and Python loaders have been verified against that file and report the same effective taxonomy hash.

The development Compose stack explicitly enables `DISCOVERY_QUERY_V1_ENABLED`; the assisted-criteria gate is separate and requires it. Application defaults remain false. A deployment that intentionally ships the alpha search enabled must set `DISCOVERY_QUERY_V1_ENABLED=true` and, if assisted entry is included, `DISCOVERY_ASSISTED_CRITERIA_ALPHA_ENABLED=true` in its **private deployment configuration**. Do not infer production settings from development Compose. Disabling assisted entry preserves manual search; disabling query v1 removes the confirmed query routes. The older preview, Person and taxonomy pilot gates are independent.

`DISCOVERY_INTERPRET_PREVIEW` is **false by default** in Compose and Go. Turning
it on adds only the authenticated, password-reset-protected interpretation
preview; it does not enable Discovery search or document retrieval. Leave it
off until the remaining [Discovery contract and authorization gates](discovery-search-plan.md)
are reviewed. The worker's default interpretation-only pair is
`DISCOVERY_QUERY_PROVIDER=openai`, `DISCOVERY_QUERY_MODEL=gpt-6-luna`,
`DISCOVERY_DECISION_PROVIDER=jev`, and `DISCOVERY_DECISION_MODEL=jev-latest`.
It requires `OPENAI_API_KEY` and `JEV_API_KEY` and HTTPS provider endpoints;
queries (not private archive documents or Person candidates) reach both
services only when a user calls the still-disabled preview. Do not infer
that query text contains no personal information. Missing credentials fail
closed, and no automatic fallback to a local model occurs. The explicit
`ollama`/`ollama` pair remains available for local pilots. Interpretation is
service-token-only on the worker; its 75-second aggregate deadline is below
Go's 90-second worker-client timeout. Provider aliases are not immutable
digests, and the initial decision thresholds are not release-calibrated.

Secrets must be injected through the deployment environment or a secret manager. They should not be baked into images or committed to the repository. In the development Compose stack, Jev credentials may be stored in the ignored `deploy/.env.jev`; OpenAI and optional Ollama API keys are injected from the Compose environment. Ollama may use a trusted local HTTP endpoint; OpenAI-compatible and Jev endpoints should use HTTPS. User-specific credentials/endpoints are not implemented yet.

## Startup and health

The API and worker expose `/health/live` and `/health/ready` endpoints. In the
development Compose stack, PostgreSQL, Valkey, RustFS, and the Python worker have
configured container health checks; the API and frontend do not currently have
Compose health checks.

- API: `/health/ready` checks PostgreSQL connectivity; queue dispatch failures
  are logged and reconciled separately, not detected by this readiness endpoint;
- Python worker: `/health/ready` reports process readiness; it does not probe the
  API, Ollama, or model availability;
- VectorChord: `pg_isready` checks PostgreSQL availability; migration status must
  be checked separately;
- Valkey: ping/readiness check;
- RustFS: S3/API readiness.

An unset or unavailable Ollama endpoint does not make the worker process unhealthy. It affects
normalization attempts and is reported through durable job failure state.

Startup ordering may be expressed through health checks, but the application must also tolerate dependencies becoming temporarily unavailable after startup. A container becoming healthy does not mean that document processing is complete.

## Scaling

The API, frontend, and Python worker should be independently scalable. Running multiple API
replicas requires dispatcher and job-attempt handling to remain idempotent so only one current
attempt owns a job. Python workers can be scaled according to CPU, GPU, memory, and provider
capacity.

Local GPU configuration belongs to the worker or Ollama deployment. Remote providers do not require a local GPU.

## Database migrations and upgrades

The development Compose file mounts all current migrations into PostgreSQL initialization for
a fresh volume. This does not migrate an existing volume. The published `v0.0.2` image-based Compose files use a one-shot fresh-only dedicated init image. The `v0.0.3` files instead use a one-shot Go migration mode of the server image and record per-migration versions and checksums. They can adopt the complete `v0.0.2` marker and apply future supported migrations; untracked databases (including `v0.0.1` without an approved baseline) still fail closed. No tested backup/restore procedure is included in this alpha. The owner accepted deferring it for release packaging; operators with valuable data should establish a consistent database and bucket backup before allowing automatic upgrades.
The ordered set currently ends at `000041_secondary_classification_scores.up.sql`. Development was verified at 000041; **production migration state has not been established here**. The `v0.0.3` init job installs an empty database, adopts a verified `v0.0.2` completion marker, or checks recorded migration history before applying any future migrations; untracked or invalid states require operator review. No backup/restore procedure has been tested, so upgrading valuable data carries accepted recovery risk. Migration 000039 adds embedding-space identity; 000040 adds assessed-label manifests and historical backfill; 000041 persists new secondary-candidate scores and repairs historical completeness claims without reconstructing missing scores. Migrations 000034–000038 add optional internal window and witness storage; schema alone does not grant a public cursor. Consult the SQL files and the [Discovery handoff](discovery-agent-handoff.md) rather than old image/rebuild anecdotes. Rebuild the worker for dependency or image-configuration changes.

Infrastructure image upgrades should be tested against the supported application version. Model upgrades create new provider or derived-data versions and must not overwrite prior transcription, embedding, or classification results. Summarization is not implemented yet.

## Backups and recovery

Backups must cover both structured data and binary objects:

- VectorChord database backups for current metadata, permissions, jobs, transcriptions, spans,
  suggestions, and segments, plus future derived tables when implemented;
- RustFS bucket backups for originals and derived artifacts;
- deployment configuration and secret references;
- external model-provider configuration; model caches may be rebuilt if not backed up.

Recovery procedures should restore the database and object storage together. Restoring only one creates inconsistent references between documents and their artifacts.

## Supported deployment shape

The initial supported deployment should provide a single-host container configuration suitable for self-hosting. The same images may later be deployed under another orchestrator, but the service contracts, persistent storage requirements, health checks, and environment configuration must remain stable.
