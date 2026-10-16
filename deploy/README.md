# Deployment

`compose.dev.yaml` provides the infrastructure for local development:

- PostgreSQL 17 with VectorChord;
- Valkey with append-only persistence;
- Adminer, preconfigured to connect to PostgreSQL;
- Valkey Admin, preconfigured to connect to Valkey;
- RustFS with a persistent volume, health check, development CORS policy, and an
  automatically created `archivelens` bucket;
- the Python artifact worker, available only on the private Compose network.

From the repository root, start the infrastructure with:

```sh
docker compose -f deploy/compose.dev.yaml up -d
```

To build and start the Go API in the same stack:

```sh
docker compose -f deploy/compose.dev.yaml --profile app up -d --build
```

To build the complete first slice, including the web application:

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

The `app` and `web` profiles also run the artifact and transcription dispatchers
and the Python worker. The worker uses CPU English PaddleOCR for the initial
image transcription slice.
After an image upload, the worker creates the thumbnail, preview, and normalized
transcription-source objects. The backend then records and dispatches a durable
transcription job. Completed visual-line spans are available through the document
transcription API.

PostgreSQL initialization scripts run only when its named volume is first created.
To exercise a migration again from a clean development database, remove the stack's
volumes explicitly with `docker compose -f deploy/compose.dev.yaml down -v`.

For an existing development database, apply migrations that are not yet present explicitly:

```sh
docker compose -f deploy/compose.dev.yaml exec -T postgres \
  psql -U archivelens -d archivelens \
  < apps/server/migrations/000002_transcription.up.sql

docker compose -f deploy/compose.dev.yaml exec -T postgres \
  psql -U archivelens -d archivelens \
  < apps/server/migrations/000003_document_types.up.sql

docker compose -f deploy/compose.dev.yaml exec -T postgres \
  psql -U archivelens -d archivelens \
  < apps/server/migrations/000004_document_type_enum.up.sql

docker compose -f deploy/compose.dev.yaml exec -T postgres \
  psql -U archivelens -d archivelens \
  < apps/server/migrations/000005_transcription_attempts.up.sql
```
