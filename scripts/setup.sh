#!/usr/bin/env bash
# Installs what is missing and prepares dependencies. Safe to run again.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
cd "$ROOT"

missing=""
command -v go >/dev/null 2>&1 || missing="$missing golang-go"
command -v redis-server >/dev/null 2>&1 || missing="$missing redis-server redis-tools"
pg_bin >/dev/null 2>&1 || missing="$missing postgresql"
command -v curl >/dev/null 2>&1 || missing="$missing curl"
command -v openssl >/dev/null 2>&1 || missing="$missing openssl"
command -v uv >/dev/null 2>&1 || python3 -m pip --version >/dev/null 2>&1 || missing="$missing python3-pip"
if [ -n "$missing" ]; then
  if command -v apt-get >/dev/null 2>&1 && [ "$(id -u)" = 0 ]; then
    apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y $missing
  else
    echo "Please install:$missing (macOS: brew install go node postgresql@17 redis)" >&2; exit 1
  fi
fi
export PATH="$HOME/.local/bin:$PATH"
command -v uv >/dev/null 2>&1 || python3 -m pip install --user --break-system-packages uv

# Linux distributions often ship an older Node than we need, so take it from PyPI if so.
node_ok() { command -v node >/dev/null 2>&1 && node -e 'const [a,b]=process.versions.node.split(".").map(Number); process.exit(a>22||(a===22&&b>=6)?0:1)'; }
if ! node_ok && [ "$(uname)" = Linux ]; then uv tool install --force "nodejs-wheel==22.*"; fi
node_ok || { echo "Node 22.6 or newer is required." >&2; exit 1; }
# Go 1.21 and newer fetch the exact version go.mod asks for.
go env GOTOOLCHAIN 2>/dev/null | grep -q . || { echo "Go 1.21 or newer is required." >&2; exit 1; }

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
