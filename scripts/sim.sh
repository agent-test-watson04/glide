#!/usr/bin/env bash
# Runs fake drivers against a running app: scripts/sim.sh -drivers 10 -speed 3
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
load_env
mkdir -p "$RUN/bin"
go build -o "$RUN/bin/sim" ./sim
exec "$RUN/bin/sim" "$@"
