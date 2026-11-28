#!/usr/bin/env bash
# Installs the encrypted variant of the demo beside the step-1 one.
# Runs as the test user on the test machine. No root, no sudo.
set -euo pipefail
BASE="$HOME/torhaus-demo"
DIR="$HOME/torhaus-e2ee"
UNITS="$HOME/.config/systemd/user"
export XDG_RUNTIME_DIR="/run/user/$(id -u)"

test -S "$BASE/synapse/run/main.sock" || { echo "step-1 demo is not running: $BASE/synapse/run/main.sock"; exit 1; }

mkdir -p "$DIR/bin" "$DIR/state" "$DIR/run" "$DIR/crypto" "$UNITS"
chmod 700 "$DIR" "$DIR/state" "$DIR/run" "$DIR/crypto"
install -m 0700 "$HOME/torhaus-e2ee.bin" "$DIR/bin/torhaus-e2ee"
install -m 0700 "$HOME/torhaus-demo.bin" "$DIR/bin/torhaus-demo"
install -m 0600 "$HOME/setup-e2ee.py" "$DIR/setup-e2ee.py"

if [ ! -f "$DIR/state/crypto.json" ]; then
  python3 "$DIR/setup-e2ee.py" --base "$BASE" --dir "$DIR"
fi

cat > "$UNITS/torhaus-e2ee-crypto.service" <<EOF
[Unit]
Description=Torhaus demo (encrypted): crypto process, holds the Matrix devices and keys

[Service]
ExecStart=$DIR/bin/torhaus-e2ee -config $DIR/state/crypto.json
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
EOF

cat > "$UNITS/torhaus-e2ee-proxy.service" <<EOF
[Unit]
Description=Torhaus demo (encrypted): hold proxy
After=torhaus-e2ee-crypto.service

[Service]
ExecStart=$DIR/bin/torhaus-demo proxy -dir $DIR -upstream $BASE/synapse/run/main.sock -crypto $DIR/run/crypto.sock
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
EOF

for n in a b; do
cat > "$UNITS/torhaus-e2ee-bot-$n.service" <<EOF
[Unit]
Description=Torhaus demo (encrypted): agent $n
After=torhaus-e2ee-proxy.service

[Service]
ExecStart=$DIR/bin/torhaus-demo bot -dir $DIR -name $n
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
EOF
done

systemctl --user daemon-reload
systemctl --user enable --now torhaus-e2ee-crypto.service
sleep 3
systemctl --user enable --now torhaus-e2ee-proxy.service torhaus-e2ee-bot-a.service torhaus-e2ee-bot-b.service
sleep 2
systemctl --user --no-pager --plain status torhaus-e2ee-crypto torhaus-e2ee-proxy torhaus-e2ee-bot-a torhaus-e2ee-bot-b | grep -E "^\S+\.service|Active:" || true
