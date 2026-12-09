#!/usr/bin/env bash
set -euo pipefail

# Load local credentials from .env (gitignored). Never hardcode secrets here.
if [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

: "${DATABASE_URL:?DATABASE_URL is not set; export it or add it to .env}"
export PORT="${PORT:-8080}"

exec ./sqlforge
