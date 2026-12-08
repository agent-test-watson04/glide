#!/usr/bin/env bash
# Installs what is missing and prepares dependencies. Safe to run again.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"

missing=""
command -v go >/dev/null 2>&1 || missing="$missing golang-go"
command -v node >/dev/null 2>&1 || missing="$missing nodejs npm"
command -v redis-server >/dev/null 2>&1 || missing="$missing redis-server redis-tools"
pg_bin >/dev/null 2>&1 || missing="$missing postgresql"
command -v curl >/dev/null 2>&1 || missing="$missing curl"
command -v openssl >/dev/null 2>&1 || missing="$missing openssl"
if [ -n "$missing" ]; then
  if command -v apt-get >/dev/null 2>&1 && [ "$(id -u)" = 0 ]; then
    apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y $missing
  else
    echo "Please install:$missing (macOS: brew install go node postgresql@17 redis)" >&2; exit 1
  fi
fi
command -v uv >/dev/null 2>&1 || python3 -m pip install --user --break-system-packages uv
export PATH="$HOME/.local/bin:$PATH"
node -e 'process.exit(Number(process.versions.node.split(".")[0]) >= 20 ? 0 : 1)' || { echo "Node 20 or newer is required." >&2; exit 1; }

if [ ! -f .env ]; then
  (umask 077
   while IFS= read -r line; do
     case "$line" in
       DB_PASSWORD=|TOKEN_SECRET=|INTERNAL_TOKEN=) echo "$line$(openssl rand -hex 24)" ;;
       *) echo "$line" ;;
     esac
   done < .env.example > .env)
fi

go mod download
(cd ml && uv sync --frozen)
(cd web && npm ci --no-audit --no-fund)
echo "Setup complete."
