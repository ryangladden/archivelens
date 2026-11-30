#!/bin/sh
# Disposable CPU release-stack smoke test. Requires locally built 0.0.4-local
# server and CPU ML images; never points at an existing database or RustFS.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
id="al-smoke-$$"
tmp=$(mktemp -d /tmp/archivelens-smoke-XXXXXX)
port=$(python - <<'PY'
import socket
s=socket.socket(); s.bind(('127.0.0.1', 0)); print(s.getsockname()[1]); s.close()
PY
)
compose() { docker compose --env-file "$tmp/.env" -f "$root/docker/compose.yaml" -f "$tmp/rustfs.yaml" -p "$id" "$@"; }
cleanup() { compose down -v --remove-orphans >/dev/null 2>&1 || :; rm -rf "$tmp"; }
trap cleanup EXIT
printf 'HOSTED_OPENAI_API_KEY=dummy-test-key\nJEV_API_KEY=dummy-test-key\n' > "$tmp/worker.env"
printf 'ARCHIVELENS_VERSION=0.0.4-local\nAPP_PORT=%s\nPOSTGRES_PASSWORD=release_test\nDATABASE_URL=postgres://archivelens:release_test@postgres:5432/archivelens?sslmode=disable\nINTERNAL_SERVICE_TOKEN=test-internal\nWORKER_SERVICE_TOKEN=test-worker\nS3_ENDPOINT=http://rustfs:9000\nS3_PUBLIC_ENDPOINT=http://rustfs:9000\nS3_BUCKET=al-smoke-bucket\nS3_ACCESS_KEY_ID=localtestadmin\nS3_SECRET_ACCESS_KEY=localtestsecret123\nS3_ADMIN_ACCESS_KEY_ID=localtestadmin\nS3_ADMIN_SECRET_ACCESS_KEY=localtestsecret123\nAPP_ORIGIN=https://archive.example.org\nMODEL_PROVIDER_CONFIG_FILE=%s/workers/python/model-providers.example.yaml\nWORKER_SECRETS_FILE=%s/worker.env\n' "$port" "$root" "$tmp" > "$tmp/.env"
cat > "$tmp/rustfs.yaml" <<'YAML'
services:
  rustfs:
    image: rustfs/rustfs:1.0.0
    environment:
      RUSTFS_VOLUMES: /data
      RUSTFS_ADDRESS: 0.0.0.0:9000
      RUSTFS_CONSOLE_ENABLE: "false"
      RUSTFS_ACCESS_KEY: localtestadmin
      RUSTFS_SECRET_KEY: localtestsecret123
      RUSTFS_UNSAFE_BYPASS_DISK_CHECK: "true"
    tmpfs:
      - /data:rw,mode=0777,size=536870912
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS http://127.0.0.1:9000/health/ready"]
      interval: 3s
      retries: 25
  server:
    depends_on:
      rustfs:
        condition: service_healthy
YAML
if ! compose up -d > "$tmp/start.log" 2>&1; then
    tail -25 "$tmp/start.log"
    compose logs --tail=10 db-init storage-init server ml-cpu || :
    exit 1
fi
ready=0
for i in $(seq 1 80); do
    if compose exec -T ml-cpu python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/health/ready',timeout=3)" >/dev/null 2>&1; then ready=1; break; fi
    sleep 2
done
if [ "$ready" -ne 1 ]; then
    echo 'CPU worker did not become ready' >&2
    compose ps
    compose logs --tail=15 ml-cpu || :
    exit 1
fi
curl -fsS --max-time 3 "http://127.0.0.1:$port/health/ready" >/dev/null
compose exec -T postgres psql -U archivelens -d archivelens -Atqc 'SELECT count(*) FROM public.archivelens_schema_migrations' | grep -qx 41
for route in / /discovery /document/00000000-0000-0000-0000-000000000000; do
    test "$(curl -sS -o /dev/null -w '%{http_code}' -H 'Accept: text/html' "http://127.0.0.1:$port$route")" = 200
done
test "$(curl -sS -o /dev/null -w '%{http_code}' -H 'Accept: text/html' "http://127.0.0.1:$port/api/not-a-route")" = 404
compose restart server >/dev/null
ready=0
for i in $(seq 1 30); do
    if curl -fsS --max-time 2 "http://127.0.0.1:$port/health/ready" >/dev/null 2>&1; then ready=1; break; fi
    sleep 2
done
if [ "$ready" -ne 1 ]; then echo 'server restart did not become ready' >&2; compose logs --tail=15 server || :; exit 1; fi
compose exec -T postgres psql -U archivelens -d archivelens -Atqc 'SELECT count(*) FROM public.archivelens_schema_migrations' | grep -qx 41
printf 'Disposable CPU stack: API, worker, repeat initialization, migrations and SPA paths healthy\n'
