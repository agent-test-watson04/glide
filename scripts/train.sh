#!/usr/bin/env bash
# Generates past rides in the simulated city and trains the ETA, suggestion and demand models.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
export PATH="$HOME/.local/bin:$PATH"
out="${1:-$ROOT/ml/models}"
mkdir -p "$RUN"
go run ./sim/history > "$RUN/history.csv"
(cd ml && uv run --frozen python -m app.train "$RUN/history.csv" --out "$out")
