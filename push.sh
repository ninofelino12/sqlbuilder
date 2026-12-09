#!/usr/bin/env bash
set -euo pipefail

# Commit all changes and push the current branch to GitHub.
#
# Usage:
#   ./push.sh                          # auto commit message
#   ./push.sh "fix: handle empty rows" # custom commit message
#   ./push.sh --dry-run                # show what would happen, change nothing
#
# Requires: git, a configured 'origin' remote, and GitHub credentials
# (gh auth login or an SSH key / credential helper).

dry_run=false
message=""

for arg in "$@"; do
  case "$arg" in
    --dry-run) dry_run=true ;;
    -h|--help) sed -n '4,12p' "$0"; exit 0 ;;
    *)
      if [ -n "$message" ]; then
        echo "error: only one commit message argument is supported" >&2
        exit 1
      fi
      message="$arg"
      ;;
  esac
done

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "error: not inside a git repository" >&2
  exit 1
fi

branch=$(git rev-parse --abbrev-ref HEAD)
if [ "$branch" = "HEAD" ]; then
  echo "error: detached HEAD; check out a branch before pushing" >&2
  exit 1
fi

if ! git remote get-url origin >/dev/null 2>&1; then
  echo "error: remote 'origin' is not configured" >&2
  echo "hint: gh repo create <name> --source=. --remote=origin --push" >&2
  exit 1
fi

if [ -z "$message" ]; then
  message="Update $(date -u +%Y-%m-%dT%H:%M:%SZ)"
fi

if $dry_run; then
  if [ -z "$(git status --porcelain)" ]; then
    echo "[dry-run] no local changes to commit"
  else
    echo "[dry-run] would commit on '$branch' with message: $message"
    git status --short
  fi
  echo "[dry-run] would push '$branch' to $(git remote get-url origin)"
  exit 0
fi

git add -A

if git diff --cached --quiet; then
  echo "No changes to commit."
else
  git commit -m "$message"
fi

if git rev-parse --abbrev-ref --symbolic-full-name '@{u}' >/dev/null 2>&1; then
  git push
else
  git push -u origin "$branch"
fi

echo "Pushed '$branch' to $(git remote get-url origin)"
