#!/usr/bin/env bash
# Stops only what dev.sh started.
set -uo pipefail
. "$(dirname "$0")/lib.sh"
load_env
for file in "$RUN"/pid/*; do
  [ -f "$file" ] || continue
  pid="$(cat "$file")"
  kill -TERM -- "-$pid" 2>/dev/null || kill -TERM "$pid" 2>/dev/null || true
  rm -f "$file"
done
redis-cli -p "$REDIS_PORT" shutdown nosave >/dev/null 2>&1 || true
PGBIN="$(pg_bin 2>/dev/null)" && as_pg "$PGBIN/pg_ctl" -D "$(pg_data)" -m fast stop >/dev/null 2>&1 || true
echo "Stopped."
