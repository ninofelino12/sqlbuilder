#!/usr/bin/env bash
set -euo pipefail

# Load local credentials from .env (gitignored). Never hardcode secrets here.
# Values are read literally, so characters such as & or ? stay part of the value.
if [ -f .env ]; then
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|'#'*) continue ;;
    esac
    key="${line%%=*}"
    value="${line#*=}"
    case "$value" in
      \"*\") value="${value#\"}"; value="${value%\"}" ;;
      \'*\') value="${value#\'}"; value="${value%\'}" ;;
    esac
    export "$key=$value"
  done < .env
fi

: "${DATABASE_URL:?DATABASE_URL is not set; export it or add it to .env}"
export PORT="${PORT:-8080}"

exec ./sqlforge
