#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
export PATH="$HOME/.local/bin:$PATH"
unformatted="$(gofmt -l .)"
[ -z "$unformatted" ] || { echo "gofmt needed: $unformatted" >&2; exit 1; }
go vet ./...

# Database tests use their own throwaway database.
load_env
mkdir -p "$RUN"
if ! db_running; then trap '"$ROOT/scripts/stop.sh" >/dev/null 2>&1 || true' EXIT; fi
start_data
export PGPASSWORD="$DB_PASSWORD"
# The end-to-end test runs real services, so it gets a database of its own.
for db in glide_test glide_e2e; do
  "$(pg_bin)/dropdb" -h 127.0.0.1 -p "$PG_PORT" -U glide --if-exists "$db"
  "$(pg_bin)/createdb" -h 127.0.0.1 -p "$PG_PORT" -U glide "$db"
done
export TEST_DATABASE_URL="postgres://glide:${DB_PASSWORD}@127.0.0.1:${PG_PORT}/glide_test?sslmode=disable"
export E2E_DATABASE_URL="postgres://glide:${DB_PASSWORD}@127.0.0.1:${PG_PORT}/glide_e2e?sslmode=disable"
export E2E_REDIS_URL="redis://127.0.0.1:${REDIS_PORT}/1"
go test -count=1 ./...
(cd ml && uv run --frozen pytest -q)
# The real check on the real simulator: training fails unless the model beats both baselines.
"$ROOT/scripts/train.sh" "$RUN/test-models"
(cd web && node --no-warnings --experimental-strip-types --test src/lib/*.test.mjs && ./node_modules/.bin/tsc --noEmit && npm run build >/dev/null)
echo "All checks passed."
