# Deployment

`compose.dev.yaml` provides the infrastructure for local development:

- PostgreSQL 17 with VectorChord;
- Valkey with append-only persistence;
- Adminer, preconfigured to connect to PostgreSQL;
- Valkey Admin, preconfigured to connect to Valkey;
- RustFS with a persistent volume, health check, development CORS policy, and an
  automatically created `archivelens` bucket;
- optional Apache Tika (`pdf-compare` profile) for the local PDF extraction comparison UI;
- the Python worker, available only on the private Compose network; it handles artifacts,
  transcription, normalization, segmentation, and portrait validation.

From the repository root, start the infrastructure with:

```sh
docker compose -f deploy/compose.dev.yaml up -d
```

To build and start the Go API in the same stack:

```sh
docker compose -f deploy/compose.dev.yaml --profile app up -d --build
```

To build and start the complete application, including the web application:

```sh
docker compose -f deploy/compose.dev.yaml --profile web up -d --build
```

The web application is available at `http://localhost:5173`, the API at
`http://localhost:8080`, Adminer at
`http://localhost:8081`, Valkey Admin at `http://localhost:8082`, PostgreSQL at
port `5432`, the RustFS S3 API at port `9000`, and the RustFS console at
`http://localhost:9001`. Default credentials are intentionally development-only
and can be overridden with the environment variables shown in `.env.example`.

For Adminer, select PostgreSQL and use server `postgres`, username and database
`archivelens`, and password `archivelens-dev-password`. Valkey Admin connects to
the `valkey` service automatically and does not require credentials in this local
development configuration.

The `app` and `web` profiles start the Go API, dispatchers, and Python worker. The
processing path supports ordered images, PDFs, and typed documents through artifact
generation, transcription, Ollama normalization, segmentation, independent classification, and
segment embeddings. PDFium extracts page-aware PDF text and renders pages for OCR
fallback, which uses CPU English PaddleOCR. DOC, DOCX,
ODT, and FODT are converted with LibreOffice; TXT, Markdown, and RTF use continuous HTML.
Normalization uses the externally managed Ollama endpoint configured through `OLLAMA_ENDPOINT`.
To run the comparison-only Tika service, use `docker compose -f deploy/compose.dev.yaml --profile pdf-compare up -d tika`.

PostgreSQL initialization scripts run only when its named volume is first created.
To exercise a migration again from a clean development database, remove the stack's
volumes explicitly with `docker compose -f deploy/compose.dev.yaml down -v`.

For a new empty database, apply the complete ordered migration set with `make migrate-up`.
For an existing database, apply only migrations that have not already been applied, in
order, using the individual `make migrate-*` targets listed in the repository-root
[`AGENTS.md`](../AGENTS.md). Compose initialization mounts do not migrate an existing volume.
The latest ordered migration currently is `000041_secondary_classification_scores.up.sql`; the existing development database is last confirmed at 000038 and still needs 000039–000041 applied in order after a separate approved preflight.
The existing local development database received 000034–000038 in order after
000033; 000038's columns and constraint were verified there. Before the pilot,
zero nonterminal jobs and result-window/item/cursor rows were checked. Do not
rerun 000038 on that database; an API rebuild does not apply migrations. Other existing databases need their unapplied migrations
in order before using an updated internal store. Migration 000035 adds non-text
classified run/span references; 000036 adds a keyed whole-content and bounded
citation witness; 000037 adds an **optional** 32-byte rank-witness column and retires
older classified windows. Migration 000038 adds only optional 15-minute window-scoped encrypted public-taxonomy mapping storage; older and generic windows remain NULL. Schema alone does not capture rank or authorize generic classified cursor delivery or general Discovery search. The separately authorized limited taxonomy pilot was enabled in development with cleanup and distinct keys; the reported latest API-only rebuild included `eaab0dd`, after an earlier web build for the UI. Signed-in taxonomy and existing exact search returned 200, general Discovery search remained 404, and the owner reports opening a cited lead source in a browser. These development observations do not establish any other environment or production release. After applying 000034, operators can independently opt in to bounded expired-window
cleanup with `DISCOVERY_WINDOW_CLEANUP_ENABLED=true` (default off, interval
`DISCOVERY_WINDOW_CLEANUP_INTERVAL=1m`). Limited taxonomy search remains separately
default-off and **cannot be enabled without cleanup**; startup refuses that flag
combination. Enabled startup checks all three cleanup tables before registering
the taxonomy route, and taxonomy search separately checks the 000038 mapping and
000037 rank columns. Tickets become logically invalid after 15 minutes regardless
of cleanup, but their sealed mappings, references and hashes persist until a
successful physical purge. Cleanup runs immediately and then every configured
1–60 minutes, at most ten 100-window batches (1,000 windows) per cycle with a
10-second timeout per batch; it does not guarantee deletion exactly at expiry.
A failure logs safe diagnostics and waits for the next cycle; excess backlog
requires more cycles. Monitor cleanup failures and counts of expired window rows
without logging payloads. Any future change to keys/flags, migrations or services requires separate owner approval; the existing development pilot is not implicit approval for another environment.
No existing database is migrated by adding the Compose mount. Do not rerun migrations
that are already applied. Existing volumes need each unapplied migration run explicitly; initialization
mounts only set up a fresh database.
