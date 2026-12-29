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
CONF="/home/$TEST_USER/.config/torhaus"
UNITS="/home/$TEST_USER/.config/systemd/user"
# systemctl --user over ssh needs to be told where the user bus is.
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"

head1 "installing the channel from scratch"
# 1800 and tail -80: this one command now also builds the harness and, on a
# machine that has never built it, the sandbox image with it.
out="$(as_user "$X timeout 1800 ./install/torhaus matrix install --demo --force 2>&1 | tail -80")"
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

# The state, not the install's chatter: what matters is that the channel came
# with a harness that has a room, whatever the output looked like.
out="$(as_user "python3 -c 'import json;print(json.load(open(\"/home/$TEST_USER/torhaus-harness/state/harness.json\"))[\"room_id\"])' 2>&1")"
assert_contains "the channel brings a harness with a room of its own" "$out" "!"

head1 "everything runs"
for unit in demo-synapse demo-proxy demo-bot-a demo-bot-b e2ee-crypto e2ee-proxy e2ee-bot-a e2ee-bot-b edge \
            gateway harness-proxy harness; do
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

# The encrypted run is watched by a client that signs in first and stays, the
# way a person's Element does. A megolm key goes to the devices that exist when
# a message is sent, so a device that arrives later shows grey boxes for ever.
# Everything else about the encrypted path can be right while this is wrong,
# which is why it is asserted from the human's side, not the server's.
#
# Watcher and conversation share one session on purpose: a client left behind
# by a closed ssh session keeps syncing but stops being served new events,
# which cost an hour to find and says nothing about Torhaus.
if as_user "test -x poc/matrix-e2ee/target/release/readcheck" >/dev/null 2>&1; then
  out="$(as_user "$X cd ~/torhaus
    ./poc/matrix-e2ee/target/release/readcheck -socket ~/torhaus-demo/synapse/run/main.sock \
      -user boris -password \$(cat ~/torhaus-demo/secrets/human-password.txt) \
      -state ~/torhaus-e2ee/state/setup.json -wait 300 -expect 'Step 5' \
      >/tmp/readcheck.json 2>/tmp/readcheck.err &
    watcher=\$!
    sleep 10
    timeout 600 python3 poc/matrix-e2ee/deploy/selftest-e2ee.py 2>&1 | tail -2
    wait \$watcher
    echo '--- the human client:'; cat /tmp/readcheck.json")"
  assert_contains "the hold works in the encrypted rooms, where nobody in the sandbox holds a key" "$out" "ALL OK"
  head1 "and the human can read what the agents wrote"
  assert_contains "the human's own device decrypted it"     "$out" '"found_expected":true'
  assert_contains "nothing arrived as an undecryptable box" "$out" '"undecryptable":0'
  assert_missing  "and it was not reading an empty room"    "$out" '"decrypted":0'
else
  out="$(as_user "$X timeout 600 python3 poc/matrix-e2ee/deploy/selftest-e2ee.py 2>&1 | tail -3")"
  assert_contains "the hold works in the encrypted rooms, where nobody in the sandbox holds a key" "$out" "ALL OK"
  skip "the human-side read check needs poc/matrix-e2ee/target/release/readcheck (cargo build --release)"
fi

head1 "the picture the installation has of itself"
# The admin view is the only place a human sees the whole installation at once,
# so it has to know about the parts that were added last, not just the first
# ones.
snap="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot")"
assert_contains "the admin view answers, with a certificate" "$snap" '"installation"'
assert_contains "the harness is in the picture"              "$snap" '"id": "harness"'
assert_contains "and so is the gateway it reaches a model through" "$snap" '"id": "gateway"'
out="$(printf '%s' "$snap" | python3 -c 'import sys,json;d=json.load(sys.stdin);print(" ".join(k for k in ("nodes","links","events","counts") if d.get(k) is None) or "every list is a list")')"
assert_contains "and nothing a page would read as a list is null" "$out" "every list is a list"

head1 "the homeserver comes back after it was cut off"
# A reboot, a power cut, an OOM kill: the homeserver dies without tidying up.
# It leaves its socket and a lock beside it, and the lock names the process
# that held it -- process 1 of a container, which is also what the next
# container's homeserver is. So the new one finds the lock "held", refuses to
# listen, and the installation stays down until a human removes a file. That is
# how a live installation was found two days after the machine restarted.
as_user "podman kill -s KILL torhaus-demo-synapse" >/dev/null 2>&1
out="$(as_user "i=0; while [ \$i -lt 45 ]; do sleep 2; curl -fsS --unix-socket $M/synapse/run/main.sock http://hs/_matrix/client/versions >/dev/null 2>&1 && { echo answers; break; }; i=\$((i+1)); done")"
assert_contains "killed outright, it answers again without help" "$out" "answers"
# Through the door, the way a person would notice: edge, proxy, homeserver.
out="$(as_user "curl -sk -o /dev/null -w 'http=%{http_code}' https://127.0.0.1:$PORT_EDGE_TLS/_matrix/client/versions 2>&1 | tail -1")"
assert_contains "and the door reaches it again" "$out" "http=200"

head1 "the human's login survives a reinstall"
# The accounts are made again on every install -- a new homeserver has no users
# -- but the password they are made with is not. It is the one thing a person
# has written down, and it must not move under them on every reinstall.
assert_file "the password is kept in the config, not in the installation" "$CONF/human-password.txt"
out="$(as_user "stat -c %a $CONF/human-password.txt")"
assert_contains "and nobody but its owner may read it" "$out" "600"
pw="$(as_user "cat $CONF/human-password.txt")"
out="$(as_user "cat $M/secrets/human-password.txt")"
assert_contains "the account was made with that password" "$out" "$pw"

# The state again, not the chatter: what the last lines of a growing installer
# say is not a property of the installation.
as_user "$X timeout 1800 ./install/torhaus matrix install --demo --force >/tmp/reinstall.log 2>&1" >/dev/null
out="$(as_user "$X systemctl --user is-active torhaus-demo-synapse torhaus-demo-proxy torhaus-harness | tr '\n' ' '")"
assert_contains "a second install brings the whole channel back up" "$out" "active active active"
out="$(as_user "cat $CONF/human-password.txt")"
assert_contains "and the human's password is still the same one" "$out" "$pw"
out="$(as_user "cat $M/secrets/human-password.txt")"
assert_contains "the fresh account was made with it too"         "$out" "$pw"
# The proof is a login through the human listener: the password the person
# wrote down opens the installation that was just built from nothing.
login="{\"type\":\"m.login.password\",\"identifier\":{\"type\":\"m.id.user\",\"user\":\"boris\"},\"password\":\"$pw\",\"initial_device_display_name\":\"torhaus test (password check)\"}"
out="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem -X POST https://127.0.0.1:$PORT_MATRIX/_matrix/client/v3/login -H 'Content-Type: application/json' --data-binary '$login'")"
assert_contains "and it opens the new installation" "$out" "access_token"
# Leave no device behind in the human's account, and no stale session for the
# scenarios that come after this one.
tok="$(printf '%s' "$out" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("access_token",""))' 2>/dev/null)"
[ -n "$tok" ] && as_user "curl -sS -o /dev/null --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem -X POST -H 'Authorization: Bearer $tok' --data '{}' https://127.0.0.1:$PORT_MATRIX/_matrix/client/v3/logout" >/dev/null 2>&1
as_user "rm -f /home/$TEST_USER/.cache/torhaus-room-talk.json" >/dev/null 2>&1

scenario_result
