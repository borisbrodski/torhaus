#!/usr/bin/env bash
# Runs as the test user. Stops the demo and removes ~/torhaus-demo.
set -uo pipefail
export XDG_RUNTIME_DIR="/run/user/$(id -u)"
case "$(id -un)" in torhaus-t[0-9]*) ;; *) echo "refusing: not a test user"; exit 1;; esac
systemctl --user disable -q --now torhaus-demo-bot-a torhaus-demo-bot-b torhaus-demo-proxy torhaus-demo-synapse 2>/dev/null
rm -f "$HOME"/.config/systemd/user/torhaus-demo-*.service
systemctl --user daemon-reload
podman rm -f torhaus-demo-synapse >/dev/null 2>&1
rm -rf "$HOME/torhaus-demo"
echo "removed"
