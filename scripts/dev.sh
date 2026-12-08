#!/usr/bin/env bash
# Starts PostgreSQL, Redis and every service on localhost, then waits for health.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
export PATH="$HOME/.local/bin:$PATH"
load_env
mkdir -p "$RUN/bin" "$RUN/log" "$RUN/pid"
trap 'echo "Start failed; see .run/log" >&2; "$ROOT/scripts/stop.sh" >/dev/null 2>&1 || true' ERR

for port in "$CORE_PORT" "$DISPATCH_PORT" "$ML_PORT" "$WEB_PORT"; do
  if curl -s -o /dev/null --max-time 1 "http://127.0.0.1:$port" && [ ! -d "$RUN/pid" -o -z "$(ls -A "$RUN/pid" 2>/dev/null)" ]; then
    echo "Port $port is already in use. Change it in .env." >&2; exit 1
  fi
done

start_data

go build -o "$RUN/bin/" ./core ./dispatch
# Running this again restarts whatever has stopped. Never rebuild under a running web server.
if ! { [ -f "$RUN/pid/web" ] && kill -0 "$(cat "$RUN/pid/web")" 2>/dev/null; }; then
  (cd web && npm run build >"$RUN/log/web-build.log" 2>&1)
fi
[ -f ml/models/eta.joblib ] && [ -f ml/models/suggest.joblib ] && [ -f ml/models/demand.joblib ] || "$ROOT/scripts/train.sh"

# Job control gives each service its own process group, so stop.sh can end children too.
set -m
launch() {
  name="$1"; dir="$2"; shift 2
  if [ -f "$RUN/pid/$name" ] && kill -0 "$(cat "$RUN/pid/$name")" 2>/dev/null; then return 0; fi
  (cd "$dir" && exec "$@") >"$RUN/log/$name.log" 2>&1 </dev/null &
  echo $! > "$RUN/pid/$name"
}
launch core . "$RUN/bin/core"
launch dispatch . "$RUN/bin/dispatch"
launch ml ml uv run --frozen uvicorn app.main:app --host 127.0.0.1 --port "$ML_PORT"
launch web web ./node_modules/.bin/next start --hostname 127.0.0.1 --port "$WEB_PORT"

wait_for() {
  i=0
  until curl -fsS -o /dev/null "$2" 2>/dev/null; do
    i=$((i + 1)); [ "$i" -lt 60 ] || { echo "$1 did not become healthy; see .run/log/$1.log" >&2; return 1; }
    sleep 1
  done
}
wait_for core "http://127.0.0.1:$CORE_PORT/health"
wait_for dispatch "http://127.0.0.1:$DISPATCH_PORT/health"
wait_for ml "http://127.0.0.1:$ML_PORT/health"
wait_for web "http://127.0.0.1:$WEB_PORT"
trap - ERR
echo "Glide is running at http://localhost:$WEB_PORT"
