# Archive Lens image-based alpha deployment (0.0.3)

These Compose files and the matching `0.0.3` image tags belong to the same source release. Do not mix them with `v0.0.2` files or images. Publishing the alpha does not deploy or upgrade an installation.

Choose **one** standalone file: `compose.yaml` (CPU) or `compose.gpu.yaml` (NVIDIA GPU). Both will pull `linux/amd64` images and run one-shot Go initialization modes of the **server image** before the serving API starts. No source checkout, SQL directory or CORS XML is needed for a new database. These files do not operate an existing RustFS installation; supply its endpoint and credentials. No production backup/restore procedure has been selected.

## Prepare

Copy `production.env.example` to a **private** `.env` alongside the selected Compose file and replace every placeholder. Use different application and bucket-admin S3 credentials. Set `APP_ORIGIN` to the exact HTTPS browser origin (including a nonstandard port if used); the one-shot initializer generates the RustFS CORS policy from it. The initializer **replaces** the bucket's CORS policy every time it runs: use a dedicated bucket, not a shared bucket with unrelated CORS rules. The Go initializer's create/repeat/CORS readback and denied-credentials paths passed against disposable RustFS 1.0.0; still verify your actual endpoint, browser uploads and PDF range reads.

Supply a private `MODEL_PROVIDER_CONFIG_FILE` (worker-only read-only YAML) and `WORKER_SECRETS_FILE` (only the provider credentials it references). Do not put PostgreSQL, RustFS, bucket-admin or Go API credentials into the worker secrets file. The worker gets its internal service tokens through Compose. The API and worker both contain the **same built-in example taxonomy**; leave it alone for the default. A custom taxonomy requires an identical read-only file in both containers and compatible reclassification of documents; model-provider routing cannot replace the taxonomy.

Expose the app's loopback-bound port through a properly configured HTTPS reverse proxy. For Traefik on an external Docker network, attach the server to that network and configure Traefik's network label; the supplied Compose is proxy-neutral. Secure cookies need HTTPS. `S3_PUBLIC_ENDPOINT` must be reachable from browsers and resolve presigned URLs correctly.

## Fresh start

```sh
docker compose --env-file .env -f compose.yaml up -d
# OR, on a supported NVIDIA driver + Container Toolkit host:
docker compose --env-file .env -f compose.gpu.yaml up -d
```

The `db-init` job runs embedded SQL through `000041` using Go and records each migration and its checksum transactionally under a database advisory lock. Repeated starts verify the recorded history; new supported migrations will run in order. It accepts an empty public schema or the complete `v0.0.2` bootstrap marker at `000041`. **Untracked, partially initialized, modified, or newer schemas fail closed:** existing `v0.0.1` deployments require a separately verified baseline and are not automatically upgraded. The API waits for successful database and bucket/CORS initialization. If initialization fails, stop and investigate; do not delete volumes or assume an interrupted operation is recoverable. No production backup/restore procedure has been selected or tested; the owner accepted this alpha release risk, not a guarantee of recoverability. Operators with valuable data should arrange and verify consistent database and bucket backups before upgrading. See the [upgrade contract](../docs/upgrade-contract.md) for supported states, live-process compatibility and accepted limitations. Verify that the target actually has no valuable data before starting.

The GPU image needs real NVIDIA runtime and PaddleOCR inference validation; an image build and healthy worker do not establish GPU operation. Model or taxonomy changes do not automatically reprocess existing documents. Keep previous image digests and configuration for rollback; image rollback is not database rollback. Validate same-origin API routing, deep links, authenticated search, citations, uploads and PDF range responses before inviting other users.
