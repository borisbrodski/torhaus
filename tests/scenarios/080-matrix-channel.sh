#!/usr/bin/env bash
# The human-in-the-loop channel, installed from scratch by the installer.
#
# Two things are tested here that nothing else covers: that `torhaus matrix
# install` produces a working installation at all, and that the human side of
# it cannot be reached from the agent side — not by a missing password, but
# because an agent process cannot open a TCP socket and there is no Unix
# socket to find.
. "$(dirname "$0")/../lib.sh"

M="/home/$TEST_USER/torhaus-demo"
E="/home/$TEST_USER/torhaus-e2ee"
CA="/home/$TEST_USER/.local/share/torhaus/ca"
UNITS="/home/$TEST_USER/.config/systemd/user"
# systemctl --user over ssh needs to be told where the user bus is.
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"

head1 "installing the channel from scratch"
out="$(as_user "$X timeout 900 ./install/torhaus matrix install --force 2>&1 | tail -40")"
assert_contains "the homeserver comes up"        "$out" "running"
assert_contains "accounts and rooms are created" "$out" "the agents' room and the approvals room"
assert_contains "the encrypted rooms too"        "$out" "encrypted"
assert_contains "a recovery key is made at setup time, before any login" "$out" "recovery-key.txt"
assert_file "the key is on disk for the human" "$M/secrets/recovery-key.txt"
out="$(as_user "grep -oE '([A-Za-z0-9]{4} ){11}[A-Za-z0-9]{4}' $M/secrets/recovery-key.txt | head -1")"
assert_contains "and it looks like a recovery key" "$out" " "

# A machine carries several installations, so the ports are chosen once per
# installation and written down. Everything below asks which ones they are
# instead of assuming.
eval "$(as_user "grep -E '^PORT_' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
say "  ports: door $PORT_EDGE_TLS, matrix $PORT_MATRIX, admin $PORT_ADMIN"

head1 "everything runs"
for unit in demo-synapse demo-proxy demo-bot-a demo-bot-b e2ee-crypto e2ee-proxy e2ee-bot-a e2ee-bot-b edge; do
  out="$(as_user "$X systemctl --user is-active torhaus-$unit")"
  assert_contains "torhaus-$unit" "$out" "active"
done

head1 "the human side has one way in, and it is a certificate"
assert_no_file "there is no human Unix socket to find" "$M/run/human.sock"
assert_no_file "and none beside the encrypted rooms"   "$E/run/human.sock"
assert_file    "the agents' socket is there"           "$M/run/agents.sock"
out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' --cacert $CA/ca.crt https://127.0.0.1:$PORT_MATRIX/_matrix/client/versions 2>&1 | tail -1")"
assert_contains "no certificate, no Matrix" "$out" "http=000"
out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_MATRIX/_matrix/client/versions 2>&1 | tail -1")"
assert_contains "with one, it answers" "$out" "http=200"

head1 "what the network can see"
out="$(as_user "ss -ltnH | awk '{print \$4}' | grep -E ':($PORT_EDGE_TLS|$PORT_MATRIX|$PORT_ADMIN)\$' | sort -u | tr '\n' ' '")"
assert_contains "the door is on the network"      "$out" ":$PORT_EDGE_TLS"
assert_contains "Matrix is on loopback only"      "$out" "127.0.0.1:$PORT_MATRIX"
assert_contains "the admin UI is on loopback too" "$out" "127.0.0.1:$PORT_ADMIN"
assert_missing  "no plaintext Matrix port anywhere" "$out" ":18008"
out="$(as_user "ss -ltnH | awk '{print \$4}' | grep -cE '^(0\.0\.0\.0|\*|\[::\]):($PORT_EDGE_TLS|$PORT_MATRIX|$PORT_ADMIN)\$'")"
assert_contains "exactly one listener faces the network" "$out" "1"

head1 "an agent cannot get to any of it"
# Started exactly as the installer starts a bot. The restriction is the unit's,
# not the program's: a process cannot lift it off itself.
probe="$X systemd-run --user -q -p RestrictAddressFamilies=AF_UNIX --wait --pipe --collect bash -c"
for target in "127.0.0.1/$PORT_EDGE_TLS" "127.0.0.1/$PORT_MATRIX" "127.0.0.1/$PORT_ADMIN"; do
  out="$(as_user "$probe 'timeout 3 bash -c \"exec 3<>/dev/tcp/$target\" 2>&1; echo rc=\$?'")"
  assert_contains "an agent process cannot reach ${target/\//:}" "$out" "rc=1"
done
out="$(as_user "$probe 'timeout 3 bash -c \"exec 3<>/dev/tcp/8.8.8.8/53\" 2>&1; echo rc=\$?'")"
assert_contains "nor anything else on the network" "$out" "rc=1"
out="$(as_user "$probe 'curl -s -o /dev/null -w http=%{http_code} --unix-socket $M/run/agents.sock http://p/_matrix/client/v3/account/whoami'")"
assert_contains "its own socket still works (401: it needs a token)" "$out" "http=401"
out="$(as_user "grep -h RestrictAddressFamilies $UNITS/torhaus-demo-bot-a.service $UNITS/torhaus-e2ee-bot-b.service $UNITS/torhaus-e2ee-proxy.service | sort -u")"
assert_contains "and that is what the units say" "$out" "RestrictAddressFamilies=AF_UNIX"

head1 "agents can actually work in it"
out="$(as_user "$X timeout 420 python3 poc/matrix-hold/deploy/selftest-remote.py 2>&1 | tail -3")"
assert_contains "the hold works in the plain rooms" "$out" "ALL OK"
out="$(as_user "$X timeout 600 python3 poc/matrix-e2ee/deploy/selftest-e2ee.py 2>&1 | tail -3")"
assert_contains "and in the encrypted ones, where nobody in the sandbox holds a key" "$out" "ALL OK"

scenario_result
