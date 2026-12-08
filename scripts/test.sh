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
"$(pg_bin)/dropdb" -h 127.0.0.1 -p "$PG_PORT" -U glide --if-exists glide_test
"$(pg_bin)/createdb" -h 127.0.0.1 -p "$PG_PORT" -U glide glide_test
export TEST_DATABASE_URL="postgres://glide:${DB_PASSWORD}@127.0.0.1:${PG_PORT}/glide_test?sslmode=disable"
go test -count=1 ./...
(cd ml && uv run --frozen pytest -q)
(cd web && ./node_modules/.bin/tsc --noEmit && npm run build >/dev/null)
echo "All checks passed."
