# One-command startup and database upgrade contract (v0.0.3 alpha)

This contract describes the `v0.0.3` alpha images and Compose files, not the
published `v0.0.2` behavior. Publishing an image is not permission to deploy or
upgrade an existing installation. The owner has deferred backup/restore and
browser checks to a later operational step; neither is verified by this release.

## Supported starting states

- An empty public schema on a compatible VectorChord PostgreSQL 17 database:
  install the required extensions and run all embedded migrations through 000041.
- A completed `v0.0.2` bootstrap with its single 000041 marker and expected
  schema: atomically adopt the exact migration names/checksums pinned from the
  published `v0.0.2` source in `apps/server/migrations/v0.0.2.sha256`,
  then apply only newer migrations shipped with the image. Startup refuses a
  build that silently edits any of those 41 historical SQL files.
- A tracked schema at a supported version: verify contiguous versions, names and
  checksums; apply missing versions one at a time, recording each in the same
  PostgreSQL transaction as its SQL. A session advisory lock serializes runners.

An untracked nonempty schema (including `v0.0.1`), partial/bootstrap-marker
mismatch, altered migration, gap or future version is **not** automatically
adopted. Startup fails without starting the API. No down-migration is automatic.
The first release of the runner does not introduce migration 000042; simulated
000042 tests verify success, transaction rollback and refusal by an older image.
Future releases must add immutable, reviewed migrations, never edit applied SQL.

## Startup roles and concurrency

The same Go server image provides `--init-db`, `--init-storage` and the serving
API. Compose starts the first two as separate one-shot containers, then the
server and worker. Only storage init receives bucket-admin credentials; it
creates a missing bucket and replaces CORS for a dedicated bucket with the
exact HTTPS `APP_ORIGIN`. The server and worker do not receive those credentials.
Database migration and serving currently use the **same PostgreSQL role**;
least-privilege role separation is not yet implemented. The lock serializes
migration runners; it does not stop an older API or worker from writing during
an upgrade. Before enabling any new schema migration for unattended upgrades,
prove compatibility with live previous-release processes (expand/contract and
integration tests) or provide a tested coordinated stop/migrate/start procedure.

## Alpha release acceptance and recovery risks

- **No PostgreSQL/object-storage backup or restore procedure has been selected or
  tested.** The owner accepted this limitation for the alpha packaging release;
  an operator with valuable data should arrange and verify consistent database
  and bucket backups before upgrading. Image rollback does not reverse schema
  or object changes. This release introduces no migration after 000041.
- Run disposable fresh, repeat, v0.0.2 adoption, concurrent, failure/rollback,
  and newer-than-image tests against the target VectorChord version. Run storage
  creation, repeat, CORS readback and denied-credential tests against RustFS.
- Validate startup ordering, old/new process compatibility, source-linked
  browser routes, signed uploads and PDF range reads on a target-like stack.
  Disposable Compose tests started PostgreSQL, Valkey, RustFS, both init
  modes and the Go server; repeated startup and HTTP SPA deep links passed.
  A separate disposable `v0.0.2` → local next-image Compose transition
  adopted its bootstrap marker and retained a test table row. The reproducible
  `sh docker/smoke-stack.sh` check starts the CPU ML worker with placeholder
  credentials and verifies readiness; it also caught a worker taxonomy path
  fallback bug in the container image, now fixed and covered by focused tests
  on Python 3.11. No provider call or OCR inference runs.
  These runs had no active jobs and did not exercise a real new schema migration.
  Actual browser behavior, signed uploads and PDF range reads have **not** yet
  been exercised in that stack.
- An unrecognized or failed upgrade preflight must stop without starting the
  API; do not overwrite old release tags or run a destructive reset. Browser
  verification is deferred until the owner authorizes a separate deployment.
  GPU OCR inference is not verified on an NVIDIA host.

The `v0.0.1` release has no tracked migration history and is not a supported
automatic upgrade source. Production deployment and migration remain separately
authorized actions, not consequences of building or publishing images.
