#!/usr/bin/env bash
# vault-watch.sh — wait until the vault has uncommitted changes that stayed
# untouched for QUIET seconds, commit them as a "User edits" snapshot, print
# a summary and exit. Run in the background; the exit is the trigger for Claude
# to review the snapshot (git show HEAD) and respond, then restart this script.
#
# Usage: vault-watch.sh [vault-dir]      env: QUIET=900 POLL=30
set -euo pipefail

VAULT=${1:-"/home/agent/Obsidian-Vaults/Spark - Torhaus"}
QUIET=${QUIET:-900}
POLL=${POLL:-30}
cd "$VAULT"

# Only content counts as a change; .obsidian/ settings are committed along
# with the next content snapshot but never trigger one on their own.
CONTENT=(-- . ':!.obsidian')

# Fingerprint of the dirty state: which paths changed + their mtime/size.
# Any further edit (even to an already-dirty file) changes the fingerprint
# and restarts the quiet timer.
fingerprint() {
  {
    git status --porcelain=v1 -uall "${CONTENT[@]}"
    git ls-files -z -m -o --exclude-standard "${CONTENT[@]}" | xargs -0 -r stat -c '%n %Y %s' 2>/dev/null || true
  } | sha1sum
}

echo "watching $VAULT (quiet=${QUIET}s, poll=${POLL}s) since $(date -Iseconds)"
last=""
since=0
while true; do
  if [[ -z "$(git status --porcelain -uall "${CONTENT[@]}")" ]]; then
    last=""
    sleep "$POLL"
    continue
  fi
  fp=$(fingerprint)
  if [[ "$fp" != "$last" ]]; then
    [[ -z "$last" ]] && echo "changes started $(date -Iseconds)"
    last=$fp
    since=$(date +%s)
  fi
  if (( $(date +%s) - since >= QUIET )); then
    git add -A
    git commit -q -m "User edits (snapshot $(date -Iseconds))"
    echo "SETTLED — committed $(git rev-parse --short HEAD) at $(date -Iseconds)"
    git show --stat --format='%h %s' HEAD | tail -n +2
    exit 0
  fi
  sleep "$POLL"
done
