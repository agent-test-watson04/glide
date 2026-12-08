#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
export PATH="$HOME/.local/bin:$PATH"
unformatted="$(gofmt -l .)"
[ -z "$unformatted" ] || { echo "gofmt needed: $unformatted" >&2; exit 1; }
go vet ./...
go test ./...
(cd ml && uv run --frozen pytest -q)
(cd web && ./node_modules/.bin/tsc --noEmit && npm run build >/dev/null)
echo "All checks passed."
