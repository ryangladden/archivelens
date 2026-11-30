#!/bin/sh
# Bootstrap ONLY a fresh database. A failed/partial run requires operator review.
set -eu
files=0
for file in /migrations/up/*.up.sql; do
    [ -f "$file" ] || { echo 'migration files missing' >&2; exit 1; }
    files=$((files + 1))
done
[ "$files" -eq 41 ] || { echo 'unexpected migration set; refusing bootstrap' >&2; exit 1; }

marker=$(psql -X -Atq -v ON_ERROR_STOP=1 -c "SELECT to_regclass('public.archivelens_release_bootstrap') IS NOT NULL")
if [ "$marker" = t ]; then
    version=$(psql -X -Atq -v ON_ERROR_STOP=1 -c 'SELECT migration_version FROM public.archivelens_release_bootstrap')
    [ "$version" = 41 ] || { echo 'bootstrap version mismatch; refusing automatic upgrade' >&2; exit 1; }
    echo 'database already bootstrapped at migration 000041'
    exit 0
fi
count=$(psql -X -Atq -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM pg_tables WHERE schemaname='public'")
[ "$count" = 0 ] || { echo 'existing or partially initialized database; manual migration review required' >&2; exit 1; }

psql -X -q -v ON_ERROR_STOP=1 -f /migrations/extensions.sql
for file in /migrations/up/*.up.sql; do
    psql -X -q -v ON_ERROR_STOP=1 -f "$file"
done
psql -X -q -v ON_ERROR_STOP=1 -c 'CREATE TABLE public.archivelens_release_bootstrap (migration_version integer NOT NULL CHECK (migration_version = 41)); INSERT INTO public.archivelens_release_bootstrap (migration_version) VALUES (41)'
echo 'fresh database bootstrapped through migration 000041'
