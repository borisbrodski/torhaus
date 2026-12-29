#!/usr/bin/env bash
# The admin view: reachable only with a certificate, read-only, and the picture
# it draws is the installation that is actually there.
. "$(dirname "$0")/../lib.sh"

CA="/home/$TEST_USER/.local/share/torhaus/ca"
BIN="/home/$TEST_USER/.local/share/torhaus/bin"

head1 "building it"
out="$(torhaus build)"
assert_contains "the admin service builds" "$out" "torhaus-admin"
out="$(torhaus ca server admintest 'localhost' '127.0.0.1')"
assert_contains "it gets a server certificate" "$out" "servers/admintest"

head1 "it demands a certificate like everything inside"
as_user "nohup $BIN/torhaus-admin -listen 127.0.0.1:24543 -base-path /admin \
  -tls-cert $CA/servers/admintest/cert.pem -tls-key $CA/servers/admintest/key.pem \
  -tls-ca $CA/ca.crt -tls-revoked $CA/revoked >/tmp/$TEST_USER-admin.log 2>&1 & echo \$! > /tmp/$TEST_USER-admin.pid; sleep 1" >/dev/null

out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' --cacert $CA/ca.crt https://127.0.0.1:24543/admin/api/snapshot 2>&1 | tail -1")"
assert_contains "no certificate, no view" "$out" "http=000"

snap="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/edge-from-outside/cert.pem --key $CA/clients/edge-from-outside/key.pem https://127.0.0.1:24543/admin/api/snapshot 2>&1")"
assert_contains "with one, it answers"                "$snap" '"installation"'
assert_contains "it names this installation"          "$snap" "$TEST_USER"
assert_contains "the door is in the picture"          "$snap" '"id": "edge"'
assert_contains "so is the VM this user built"        "$snap" '"kind": "vm"'
assert_contains "and what it cannot reach yet"        "$snap" "no network device yet"
assert_contains "it counts the certificates issued"   "$snap" '"certificates"'

head1 "a page can be built from what it serves"
# A nil slice in Go marshals to `null`, and a page that was promised a list
# stops rendering at the first `.length`. That is how this view went blank on
# an installation where nothing had been held yet -- the one state every fresh
# installation is in.
out="$(printf '%s' "$snap" | python3 -c 'import sys,json;d=json.load(sys.stdin);print(" ".join(k for k in ("nodes","links","events","counts") if d.get(k) is None) or "every list is a list")')"
assert_contains "no list in the snapshot is null" "$out" "every list is a list"
# The picture is laid out in columns by the zone each node reports. A node
# without one would land in a default column and quietly mean something false.
out="$(printf '%s' "$snap" | python3 -c 'import sys,json;d=json.load(sys.stdin);print(" ".join(n["id"] for n in d["nodes"] if not n.get("zone")) or "every node says where it stands")')"
assert_contains "and every node says which zone it is in" "$out" "every node says where it stands"

head1 "who looked at it is written down"
log="$(as_user "grep admin_client /tmp/$TEST_USER-admin.log | tail -1")"
assert_contains "the certificate that looked is named" "$log" "edge-from-outside"

head1 "it reads, it does not act"
# A view that can change things is a second control plane. This one has two
# endpoints and both are GETs; anything else must 404 rather than quietly work.
for path in /admin/api/approve /admin/api/restart /admin/api/vm/start; do
  out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' -X POST --cacert $CA/ca.crt --cert $CA/clients/edge-from-outside/cert.pem --key $CA/clients/edge-from-outside/key.pem https://127.0.0.1:24543$path 2>&1 | tail -1")"
  assert_contains "there is no $path" "$out" "http=404"
done

as_user "kill \$(cat /tmp/$TEST_USER-admin.pid) 2>/dev/null; rm -f /tmp/$TEST_USER-admin.pid; true" >/dev/null
scenario_result
