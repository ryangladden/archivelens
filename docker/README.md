# Archive Lens image-only Compose (0.0.5 alpha)

Use these files with the matching `0.0.5` server and ML images. This patch release rebuilds the ML worker with the packaged-taxonomy startup fix from `6ab5920`; the `v0.0.4` release has the same initialization topology. The earlier `v0.0.3` release has separate init containers; do not mix its files or images with this release. Publishing an image does not deploy or migrate an installation.

Choose one standalone file: `compose.yaml` (CPU) or `compose.gpu.yaml` (NVIDIA GPU). There are no init containers, Compose profiles, YAML anchors or host SQL/CORS mounts. The Go server initializes PostgreSQL and the dedicated external RustFS bucket/CORS **before** serving HTTP on each startup. It checks the migration ledger under a PostgreSQL advisory lock, installs a fresh schema, or adopts a verified `v0.0.2` bootstrap marker. The current latest migration is 000041; a tracked, supported later migration will apply in order. Untracked/partial/newer/mismatched schemas stop startup. Development Compose does not enable server auto-init.

## Prepare private files

1. Copy `production.env.example` to `.env` beside the selected Compose file and replace placeholders. `DATABASE_URL` must URL-encode special characters in its password. Protect `.env` (for example `chmod 600 .env`). Compose reads it for variable interpolation and passes selected values to the server.
2. Copy `worker.env.example` to `.env.worker` beside Compose (or set `WORKER_SECRETS_FILE` to an existing private env file). Put **only provider credentials** referenced by your model-provider YAML there; protect it as well. Do not use `env_file: .env` for ML: `.env` also has the database URL and RustFS bucket-admin and application keys, which workers must not receive. Worker internal tokens are explicitly configured in Compose.
3. Copy and edit `workers/python/model-providers.example.yaml` to a private host file, and set `MODEL_PROVIDER_CONFIG_FILE` to its **existing absolute path**. The short read-only bind mount requires that file to exist; Docker may create a directory instead when the host path is missing. Both images contain the same example classification taxonomy; custom taxonomy requires matching changes in the server and worker.
4. Supply an external RustFS endpoint and a dedicated bucket. `APP_ORIGIN` must be the exact HTTPS browser origin; server startup **replaces** that bucket's CORS policy. The server now retains bucket-admin credentials throughout its lifetime so it can initialize on every restart; keep app and admin S3 credentials separate, restrict host/container access, and accept that this increases the server's credential exposure. The worker never receives those credentials.
5. Configure an HTTPS reverse proxy to the loopback-bound app port. For Traefik on an external Docker network, add the proxy network and label to the server; the supplied files are proxy-neutral. `S3_PUBLIC_ENDPOINT` must be reachable by browsers for presigned URLs.

## Start

```sh
docker compose -f compose.yaml up -d
# OR on a host with a compatible NVIDIA driver and Container Toolkit:
docker compose -f compose.gpu.yaml up -d
```

There is no selected or tested backup/restore procedure. Automatic upgrades to valuable databases have no established recovery path; image rollback does not reverse schema changes. The current alpha owner has accepted that risk for packaging, but operators should arrange consistent database and bucket backups. See the [upgrade contract](../docs/upgrade-contract.md) for supported states. Real GPU PaddleOCR inference, target-environment browser uploads and PDF range reads remain unverified; a healthy container is not proof of those paths. Older `v0.0.1` untracked databases are unsupported for automatic upgrades.
