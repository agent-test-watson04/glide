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
