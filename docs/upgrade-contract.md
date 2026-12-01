# One-command startup and database upgrade contract (v0.0.8 logging diagnostic alpha)

This contract applies to the `v0.0.8` release and retains the `v0.0.7` startup/upgrade policy. Published `v0.0.5` and `v0.0.4` images still update bucket CORS. The tagged `v0.0.3` release uses separate
one-shot init containers. Publication does not authorize deployment. The owner
has deferred backup/restore and browser checks, and accepted shared database
privileges and bucket-admin credentials in the long-running Go server for this
simpler startup shape. This trades away credential isolation; do not describe it
as equivalent to the `v0.0.3` trust boundary.

## Supported starting states

- An empty public schema on compatible VectorChord PostgreSQL 17: install
  extensions and embedded migrations through 000041.
- A completed `v0.0.2` bootstrap with its single 000041 marker and expected
  schema: atomically adopt the migration names/checksums pinned from published
  `v0.0.2` SQL in `apps/server/migrations/v0.0.2.sha256`.
- Tracked schemas at supported versions: verify contiguous names and checksums
  under a PostgreSQL advisory lock; apply missing migrations, writing each
  history row in the same transaction as the migration SQL.

An untracked nonempty schema (including `v0.0.1`), partial marker/history,
changed migration, gap, or schema newer than the image **fails closed**. There
is no automatic down migration. The current set ends at 000041; a synthetic
000042 tested transaction rollback and older-image refusal. Before adding a
real future migration, verify it is compatible with still-running previous
release processes or coordinate their shutdown.

## Startup and credentials

`docker/compose.yaml` and `docker/compose.gpu.yaml` each have PostgreSQL,
Valkey, one server, and one worker; no separate init containers, profiles,
anchors, or host SQL/CORS mounts. They set `ARCHIVELENS_AUTO_INIT=true`. On
every server start, Go validates configuration, verifies/applies database
migrations and checks or creates the external RustFS bucket **before** opening
the API. This diagnostic release does not read or modify CORS; the operator's
existing bucket policy remains in force, including any overly broad wildcard.
Initialization failure prevents serving and a container restart repeats the
checks. Development Compose does not set this flag and keeps its existing
explicit initialization. The standalone `--init-db` and `--init-storage`
commands remain available but are not used by image-only Compose.

The server retains both database migration privileges and bucket-admin
credentials during normal serving. The worker must **not** receive the
application `.env`: it contains database, S3 application and bucket-admin
secrets. Only provider credentials go into `.env.worker` (`env_file` on ML),
with explicit internal service tokens supplied by Compose. Provider routing
remains a separate private YAML mounted read-only. Restrict server and host
access; use a dedicated bucket and separately manage its browser CORS policy.

## Alpha risks and verification

- No database/object-storage backup or restore procedure has been selected or
  tested. The owner accepted this alpha packaging risk; operators with valuable
  data should arrange consistent backups. Image rollback does not undo SQL or
  object changes.
- Disposable tests covered fresh/repeat/concurrent migration, v0.0.2 adoption,
  failure rollback, and RustFS create/repeat/unchanged CORS/denied credentials. The
  **single-server** `sh docker/smoke-stack.sh` test passed with a disposable
  CPU worker, PostgreSQL, Valkey and RustFS, including an API restart that
  reran initialization, server/worker readiness and HTTP SPA deep links.
- GPU OCR inference on NVIDIA, provider calls, actual browser behavior, signed
  uploads and PDF range reads in the target environment remain unverified.
  Browser verification is deferred until a separately authorized deployment.
- `v0.0.1` has no tracked history and is not a supported automatic upgrade
  source. Do not assume a `docker compose up` has made an unrecognized database
  safe, and never use `down -v` as an upgrade remedy.
