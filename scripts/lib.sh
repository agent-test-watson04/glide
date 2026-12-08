# Shared by the other scripts. Works with macOS bash 3.2 and Linux.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN="$ROOT/.run"
export LC_ALL="${LC_ALL:-C}"

load_env() {
  [ -f "$ROOT/.env" ] || { echo "No .env. Run scripts/setup.sh first." >&2; exit 1; }
  set -a; . "$ROOT/.env"; set +a
  export DATABASE_URL="postgres://glide:${DB_PASSWORD}@127.0.0.1:${PG_PORT}/glide?sslmode=disable"
  export REDIS_URL="redis://127.0.0.1:${REDIS_PORT}/0"
}

pg_bin() {
  if command -v pg_config >/dev/null 2>&1 && [ -x "$(pg_config --bindir)/initdb" ]; then pg_config --bindir; return; fi
  for dir in /usr/lib/postgresql/*/bin /opt/homebrew/opt/postgresql@*/bin /usr/local/opt/postgresql@*/bin; do
    [ -x "$dir/initdb" ] && { echo "$dir"; return; }
  done
  echo "PostgreSQL not found. Run scripts/setup.sh." >&2; return 1
}

# PostgreSQL refuses to run as root, which sandboxes often are.
as_pg() {
  if [ "$(id -u)" = 0 ]; then runuser -u postgres -- "$@"; else "$@"; fi
}

pg_data() {
  if [ "$(id -u)" = 0 ]; then echo "${GLIDE_PGDATA:-/var/tmp/glide-pg}"; else echo "$RUN/pg"; fi
}

db_running() { as_pg "$(pg_bin)/pg_ctl" -D "$(pg_data)" status >/dev/null 2>&1; }

# Starts PostgreSQL and Redis on localhost, creating the database the first time.
start_data() {
  PGBIN="$(pg_bin)"; PGDATA_DIR="$(pg_data)"
  if [ ! -f "$PGDATA_DIR/PG_VERSION" ]; then
    mkdir -p "$PGDATA_DIR"
    pwfile="$(mktemp)"; printf '%s\n' "$DB_PASSWORD" > "$pwfile"
    if [ "$(id -u)" = 0 ]; then chown postgres "$PGDATA_DIR" "$pwfile"; fi
    as_pg "$PGBIN/initdb" -D "$PGDATA_DIR" -U glide --pwfile="$pwfile" --auth=scram-sha-256 --encoding=UTF8 --locale=C >/dev/null
    rm -f "$pwfile"
  fi
  as_pg "$PGBIN/pg_ctl" -D "$PGDATA_DIR" status >/dev/null 2>&1 || \
    as_pg "$PGBIN/pg_ctl" -D "$PGDATA_DIR" -w -l "$PGDATA_DIR/server.log" \
      -o "-p $PG_PORT -c listen_addresses=127.0.0.1 -c unix_socket_directories=" start >/dev/null
  PGPASSWORD="$DB_PASSWORD" "$PGBIN/psql" -h 127.0.0.1 -p "$PG_PORT" -U glide -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='glide'" | grep -q 1 || \
    PGPASSWORD="$DB_PASSWORD" "$PGBIN/createdb" -h 127.0.0.1 -p "$PG_PORT" -U glide glide

  redis-cli -p "$REDIS_PORT" ping >/dev/null 2>&1 || \
    redis-server --port "$REDIS_PORT" --bind 127.0.0.1 --save '' --daemonize yes --dir "$RUN" >/dev/null
}
