# Archive Lens image-based alpha deployment (0.0.1)

This Compose file **pulls images** from `git.gladden.dev/ryan.gladden/`; it has no build instructions and does not operate RustFS. Build definitions are in repository-root `compose.prod.yaml`. Images must be published separately before this file can deploy them. No production registry publication or deployment is implied by these files.

## Operator inputs

Copy `production.env.example` to a **private** `.env` beside `compose.yaml`, replace every placeholder, and protect it from other users. Use absolute host paths for mounted model-provider YAML, shared taxonomy YAML, worker-only provider secrets env file and RustFS CORS XML. The worker secrets file must contain the environment variables referenced by its provider routing; do not copy it into an image or Git. Keep API and worker taxonomy contents identical. The `docker/compose.yaml` file supplies only non-secret defaults. With a remote/container-network S3 endpoint and a distinct publicly reachable `S3_PUBLIC_ENDPOINT`, presigned browser URLs must actually resolve from the operator's app domain. Expose app port 8080 through an HTTPS reverse proxy; the container port is bound only to loopback by default. Secure cookies require HTTPS.

`rustfs-init` creates the bucket if missing and sets CORS on the **external** RustFS service. Give it separate bucket-admin credentials; ordinary S3 application credentials go only to the server. Start with `cors.example.xml`, replace its allowed origin with the exact HTTPS `APP_ORIGIN`, and point `S3_CORS_POLICY_FILE` at the resulting file. Verify RustFS's CORS API, real browser uploads and PDF range reads; `APP_ORIGIN` alone does not set CORS. Do not log secrets or publish `docker compose config` output from a real operator environment.

## Fresh database only

The Compose stack contains VectorChord PostgreSQL and Valkey volumes, but **does not automatically migrate an existing database**. On a fresh empty database only, set `MIGRATIONS_DIR` to an absolute path containing the release's `apps/server/migrations/*.up.sql` and `EXTENSIONS_SQL_FILE` to the release's `deploy/postgres-init/000-extensions.sql`. Check that they are the ordered SQL matching the pinned image release. The opt-in one-shot `migrate-fresh` refuses an existing nonempty `public` schema. Do not retry a partially applied migration set as if it were fresh. Example after approving this step:

```sh
docker compose --env-file .env -f compose.yaml --profile migrate run --rm migrate-fresh
```

For an **existing** database, inventory and apply only missing migrations in order with a separately reviewed procedure; do not use `migrate-fresh` or `down -v`. No backup procedure has been selected, so there is no database restore guarantee. Revisit that risk before migrating a database with valuable data. Schema alone does not enable a feature.

## Select one worker

After migrations and external RustFS configuration are ready, select exactly one profile:

```sh
docker compose --env-file .env -f compose.yaml --profile cpu up -d
# OR, on a supported NVIDIA driver + Container Toolkit host:
docker compose --env-file .env -f compose.yaml --profile gpu up -d
```

Do not activate both profiles at once. The `ml` DNS alias resolves to the selected worker. The GPU image needs runtime GPU support and verified PaddleOCR inference; an image build and worker health check alone do not establish GPU execution. The ML image does not contain provider keys or a private model-provider YAML. The worker's model routing supports operator choices only within the current task/schema/profile validators; changing a model or taxonomy does not automatically reprocess historical documents. The query and assisted-entry flags are deliberately enabled for this alpha deployment; disabling either requires an explicit configuration change and server restart. The older preview, taxonomy and Person pilots are not implicitly enabled.

Production images have a `/health/ready` endpoint; the server uses its own healthcheck mode. Keep previous image digests and configuration for rollback. Image/flag rollback is not database rollback. Validate same-origin API routing, document deep links, authenticated search, citations, S3 uploads and PDF range responses before inviting other users.
