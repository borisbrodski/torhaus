#!/usr/bin/env bash
# Runs as the test user. Installs the demo into ~/torhaus-demo. No root needed.
set -euo pipefail

D="$HOME/torhaus-demo"
SERVER_NAME="${SERVER_NAME:-$(id -un).torhaus.test}"
# Synapse release older than the 14-day cooldown at the time of writing (2026-11-10).
IMAGE="docker.io/matrixdotorg/synapse:v1.165.0"
HUMAN="${HUMAN:-boris}"
export XDG_RUNTIME_DIR="/run/user/$(id -u)"

if [ -e "$D/state/setup.json" ]; then
  echo "already installed in $D (remove it with uninstall-remote.sh first)"; exit 1
fi

umask 077
mkdir -p "$D"/{bin,synapse/run,run,state,secrets}
install -m 0700 "$HOME/torhaus-demo.bin" "$D/bin/torhaus-demo" && rm -f "$HOME/torhaus-demo.bin"

echo "== pulling $IMAGE"
podman pull -q "$IMAGE"
podman image inspect "$IMAGE" --format 'image digest: {{.Digest}}'

RUN=(podman run --rm --network=none --userns=keep-id --user "$(id -u):$(id -g)" -v "$D/synapse:/data")

echo "== generating keys"
"${RUN[@]}" -e SYNAPSE_SERVER_NAME="$SERVER_NAME" -e SYNAPSE_REPORT_STATS=no "$IMAGE" generate >/dev/null

head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$D/secrets/registration-secret"
MACAROON=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
FORM=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')

# Our own configuration replaces the generated one. The homeserver listens on a
# Unix socket only and its container has no network at all.
cat > "$D/synapse/homeserver.yaml" <<YAML
server_name: "$SERVER_NAME"
pid_file: /data/homeserver.pid
listeners:
  - path: /data/run/main.sock
    type: http
    x_forwarded: true
    resources:
      - names: [client]
        compress: false
database:
  name: sqlite3
  args:
    database: /data/homeserver.db
log_config: "/data/$SERVER_NAME.log.config"
media_store_path: /data/media_store
signing_key_path: "/data/$SERVER_NAME.signing.key"
registration_shared_secret: "$(cat "$D/secrets/registration-secret")"
macaroon_secret_key: "$MACAROON"
form_secret: "$FORM"
report_stats: false
enable_registration: false
federation_domain_whitelist: []
trusted_key_servers: []
encryption_enabled_by_default_for_room_type: "off"
url_preview_enabled: false
rc_message:
  per_second: 50
  burst_count: 200
YAML

U="$HOME/.config/systemd/user"
mkdir -p "$U"
cat > "$U/torhaus-demo-synapse.service" <<UNIT
[Unit]
Description=Torhaus demo: Synapse (no network, Unix socket only)

[Service]
ExecStartPre=-/usr/bin/podman rm -f torhaus-demo-synapse
ExecStart=/usr/bin/podman run --rm --name torhaus-demo-synapse --network=none --userns=keep-id --user $(id -u):$(id -g) -v $D/synapse:/data $IMAGE
ExecStop=/usr/bin/podman stop -t 10 torhaus-demo-synapse
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
UNIT
cat > "$U/torhaus-demo-proxy.service" <<UNIT
[Unit]
Description=Torhaus demo: Matrix proxy
After=torhaus-demo-synapse.service

[Service]
ExecStart=$D/bin/torhaus-demo proxy -dir $D \$PROXY_FLAGS
EnvironmentFile=-$D/proxy.env
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
UNIT
for n in a b; do
cat > "$U/torhaus-demo-bot-$n.service" <<UNIT
[Unit]
Description=Torhaus demo: bot agent-$n
After=torhaus-demo-proxy.service

[Service]
ExecStart=$D/bin/torhaus-demo bot -dir $D -name $n
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
UNIT
done

systemctl --user daemon-reload
echo "== starting Synapse"
systemctl --user enable -q --now torhaus-demo-synapse.service
for i in $(seq 1 90); do
  if curl -fsS --unix-socket "$D/synapse/run/main.sock" http://hs/_matrix/client/versions >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS --unix-socket "$D/synapse/run/main.sock" http://hs/_matrix/client/versions >/dev/null || { echo "Synapse did not come up"; journalctl --user -u torhaus-demo-synapse -n 40 --no-pager; exit 1; }

echo "== creating accounts and room"
"$D/bin/torhaus-demo" setup -dir "$D" -server-name "$SERVER_NAME" -human "$HUMAN"

echo "== starting proxy and bots"
systemctl --user enable -q --now torhaus-demo-proxy.service
sleep 1
systemctl --user enable -q --now torhaus-demo-bot-a.service torhaus-demo-bot-b.service
sleep 4
systemctl --user --no-pager --plain list-units 'torhaus-demo-*' | head -8
