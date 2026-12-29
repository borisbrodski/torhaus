#!/usr/bin/env bash
# The door: outside traffic gets in without a certificate, the inside still
# demands one, and nothing a caller says about itself survives the crossing.
. "$(dirname "$0")/../lib.sh"

CA="/home/$TEST_USER/.local/share/torhaus/ca"
BIN="/home/$TEST_USER/.local/share/torhaus/bin"

head1 "building the door"
out="$(torhaus build)"
assert_contains "it builds with the pinned toolchain" "$out" "torhaus-edge"
assert_file "the binary is there" "$BIN/torhaus-edge"
out="$(torhaus ca client edge-from-outside)"
assert_contains "it has an identity of its own" "$out" "edge-from-outside.p12"
out="$(torhaus ca server edge-outside localhost 127.0.0.1)"
assert_contains "and a server certificate for the outside" "$out" "IP.1:127.0.0.1"

head1 "an inside service that demands a certificate"
# A stand-in inside service: TLS, client certificate required, and it answers
# with what it received — which is how the test can see what the inside was
# told about the caller, instead of assuming.
as_user "nohup python3 tests/helpers/inside-service.py \
  $CA/servers/testsrv/cert.pem $CA/servers/testsrv/key.pem $CA/ca.crt 127.0.0.1 24444 \
  >/tmp/$TEST_USER-inside.log 2>&1 & echo \$! > /tmp/$TEST_USER-inside.pid; sleep 1" >/dev/null
as_user "nohup $BIN/torhaus-edge -listen 127.0.0.1:24080 -listen-tls 127.0.0.1:24443 \
  -tls-cert $CA/servers/edge-outside/cert.pem -tls-key $CA/servers/edge-outside/key.pem \
  -ca $CA/ca.crt \
  -client-cert $CA/clients/edge-from-outside/cert.pem \
  -client-key $CA/clients/edge-from-outside/key.pem \
  -route /_matrix=https://127.0.0.1:24444 >/tmp/$TEST_USER-edge.log 2>&1 & echo \$! > /tmp/$TEST_USER-edge.pid; sleep 1" >/dev/null

out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' https://127.0.0.1:24444/_matrix/x --cacert $CA/ca.crt 2>&1 | tail -1")"
assert_contains "the inside refuses a caller with no certificate" "$out" "http=000"

out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' http://127.0.0.1:24080/_matrix/x 2>&1 | tail -1")"
assert_contains "the same caller gets in through the door" "$out" "http=200"

head1 "the same door over HTTPS, and it asks nothing of the caller"
# HTTPS on the outside is about the wire, not about identity: it keeps a
# password and an access token off the local network. A caller with no
# certificate — which is every phone and browser — must still get in.
out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' --cacert $CA/ca.crt https://127.0.0.1:24443/_matrix/x 2>&1 | tail -1")"
assert_contains "a caller with no certificate gets in over HTTPS" "$out" "http=200"
out="$(as_user "openssl s_client -connect 127.0.0.1:24443 -CAfile $CA/ca.crt -brief </dev/null 2>&1")"
assert_contains "the door's own certificate verifies against our CA" "$out" "Verification: OK"
assert_contains "and names the door"                                "$out" "CN = edge-outside"
assert_missing  "the door does not ask the outside for a certificate" "$out" "Acceptable client certificate CA names"
out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' https://127.0.0.1:24443/_matrix/x 2>&1 | tail -1")"
assert_contains "an untrusted CA is the caller's problem, not an open door" "$out" "http=000"
body="$(as_user "curl -sS --cacert $CA/ca.crt -H 'X-Torhaus-Origin: internal' https://127.0.0.1:24443/_matrix/x 2>&1")"
assert_contains "HTTPS tells the inside the same one thing" "$body" '"X-Torhaus-Origin": "outside"'
assert_contains "and the same door name"                    "$body" '"client_cn": "edge-from-outside"'

head1 "what the inside is told"
body="$(as_user "curl -sS -H 'X-Torhaus-Origin: internal' -H 'X-Torhaus-Agent: agent-a' -H 'X-Forwarded-For: 10.9.9.9' http://127.0.0.1:24080/_matrix/x 2>&1")"
assert_contains "the inside knows the traffic came from outside" "$body" '"X-Torhaus-Origin": "outside"'
assert_missing  "a caller cannot claim to be internal"           "$body" '"outside, internal"'
assert_missing  "a caller cannot name itself as an agent"        "$body" "X-Torhaus-Agent"
assert_missing  "a caller cannot forge its own address"          "$body" "10.9.9.9"
assert_contains "the inside knows which door it came through"    "$body" '"client_cn": "edge-from-outside"'
assert_contains "the path survives the crossing"                 "$body" '"path": "/_matrix/x"'

head1 "it is a door, not a proxy"
out="$(as_user "curl -sS -o /dev/null -w 'http=%{http_code}' http://127.0.0.1:24080/_synapse/admin/v1/users 2>&1 | tail -1")"
assert_contains "a path with no route is refused" "$out" "http=404"
log_out="$(as_user "grep edge_refused /tmp/$TEST_USER-edge.log | tail -1")"
assert_contains "and the refusal is logged" "$log_out" "this is a door, not a proxy"

head1 "the door's own identity"
log_out="$(as_user "grep edge_started /tmp/$TEST_USER-edge.log | tail -1")"
assert_contains "it says which certificate it presents" "$log_out" "edge-from-outside"
assert_contains "and that it demands none from outside"  "$log_out" '"asks_outside_for_a_certificate":"no"'
assert_contains "and names both listeners"               "$log_out" '"https":"127.0.0.1:24443"' 

as_user "kill \$(cat /tmp/$TEST_USER-edge.pid) \$(cat /tmp/$TEST_USER-inside.pid) 2>/dev/null; rm -f /tmp/$TEST_USER-edge.pid /tmp/$TEST_USER-inside.pid; true" >/dev/null
scenario_result
