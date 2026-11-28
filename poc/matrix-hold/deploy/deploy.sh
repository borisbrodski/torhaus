#!/usr/bin/env bash
# Builds the demo and installs it under a test user over SSH.
# usage: deploy.sh [install|uninstall] [torhaus-tN]
set -euo pipefail
cd "$(dirname "$0")/.."
ACTION="${1:-install}"; USER_T="${2:-torhaus-t1}"
[[ "$USER_T" =~ ^torhaus-t[0-9]+$ ]] || { echo "only test users (torhaus-t<n>)"; exit 1; }
SSH=(ssh -o BatchMode=yes "$USER_T@localhost")
case "$ACTION" in
  install)
    PATH="$HOME/.local/share/go/bin:$PATH" CGO_ENABLED=0 go build -trimpath -o torhaus-demo .
    scp -q -o BatchMode=yes torhaus-demo "$USER_T@localhost:torhaus-demo.bin"
    "${SSH[@]}" 'bash -s' < deploy/install-remote.sh ;;
  uninstall)
    "${SSH[@]}" 'bash -s' < deploy/uninstall-remote.sh ;;
  *) echo "usage: deploy.sh [install|uninstall] [torhaus-tN]"; exit 1 ;;
esac
