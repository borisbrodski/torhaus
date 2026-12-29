#!/usr/bin/env bash
# The installation's own CA: issue, verify, enforce, revoke.
. "$(dirname "$0")/../lib.sh"

CA="/home/$TEST_USER/.local/share/torhaus/ca"

head1 "the CA exists after install, and init is idempotent"
assert_file "the CA certificate"        "$CA/ca.crt"
assert_file "the CA key"                "$CA/ca.key"
out="$(torhaus ca init)"
assert_contains "a second init keeps the existing CA" "$out" "CA already exists"
perm="$(as_user "stat -c %a $CA/ca.key")"
if [ "$perm" = "600" ]; then pass "the CA key is 0600"; else fail "the CA key is 0600" "it is $perm"; fi
basic="$(as_user "openssl x509 -in $CA/ca.crt -noout -text | grep -A1 'Basic Constraints'")"
assert_contains "the CA is marked as a CA, path length 0" "$basic" "CA:TRUE, pathlen:0"

head1 "issuing certificates"
out="$(torhaus ca server testsrv 'localhost' '127.0.0.1')"
assert_contains "a server certificate was issued" "$out" "servers/testsrv/cert.pem"
out="$(torhaus ca client testclient)"
assert_contains "a client certificate was issued" "$out" "testclient.p12"
assert_file "the .p12 bundle for a device" "$CA/clients/testclient/testclient.p12"

v="$(as_user "openssl verify -CAfile $CA/ca.crt $CA/servers/testsrv/cert.pem $CA/clients/testclient/cert.pem")"
assert_contains "the server certificate chains to the CA" "$v" "servers/testsrv/cert.pem: OK"
assert_contains "the client certificate chains to the CA" "$v" "clients/testclient/cert.pem: OK"

srv="$(as_user "openssl x509 -in $CA/servers/testsrv/cert.pem -noout -text")"
assert_contains "the server certificate is for serverAuth" "$srv" "TLS Web Server Authentication"
assert_contains "it carries the addresses it will be reached at" "$srv" "IP Address:127.0.0.1"
cli="$(as_user "openssl x509 -in $CA/clients/testclient/cert.pem -noout -text")"
assert_contains "the client certificate is for clientAuth" "$cli" "TLS Web Client Authentication"
assert_missing  "and may not sign anything"                 "$cli" "CA:TRUE"

p12pass="$(as_user "cat $CA/clients/testclient/p12-password.txt")"
assert_ok "the .p12 opens with the password that was written down" \
  "openssl pkcs12 -in $CA/clients/testclient/testclient.p12 -nokeys -passin pass:$p12pass -out /dev/null"

head1 "a listener that requires them"
# A real HTTPS client against a listener configured the way the proxies are.
# curl is the right instrument here: in TLS 1.3 the refusal arrives after the
# client thinks the handshake is done, so an openssl s_client exit code says
# nothing, while curl reports http=000 for a connection it never got.
as_user "nohup openssl s_server -quiet -www -accept 24443 -naccept 4 \
  -cert $CA/servers/testsrv/cert.pem -key $CA/servers/testsrv/key.pem \
  -CAfile $CA/ca.crt -Verify 1 </dev/null >/tmp/$TEST_USER-s_server.log 2>&1 & echo \$! > /tmp/$TEST_USER-s_server.pid; sleep 1" >/dev/null

out="$(as_user "curl -sS --cacert $CA/ca.crt -o /dev/null -w 'http=%{http_code}' https://127.0.0.1:24443/ 2>&1 | tail -1")"
assert_contains "a client with no certificate never gets a connection" "$out" "http=000"

out="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/testclient/cert.pem --key $CA/clients/testclient/key.pem -o /dev/null -w 'http=%{http_code}' https://127.0.0.1:24443/ 2>&1 | tail -1")"
assert_contains "a client with a certificate from our CA is served" "$out" "http=200"

as_user "kill \$(cat /tmp/$TEST_USER-s_server.pid) 2>/dev/null; rm -f /tmp/$TEST_USER-s_server.pid; true" >/dev/null

head1 "revocation"
out="$(torhaus ca revoke testclient)"
assert_contains "the serial was written to the revocation list" "$out" "revoked 'testclient'"
serial="$(as_user "cat $CA/clients/testclient/serial")"
rev="$(as_user "cat $CA/revoked")"
assert_contains "the list holds that serial" "$rev" "$serial"
out="$(torhaus ca list)"
assert_contains "the listing marks it revoked" "$out" "revoked"
out="$(torhaus ca revoke testclient)"
assert_contains "revoking twice is harmless" "$out" "already revoked"
assert_fails "revoking something that was never issued fails" "./install/torhaus ca revoke nobody"

head1 "the CA that devices trust stays, whatever is wiped"
DEV="/home/$TEST_USER/.local/share/torhaus-ca"
as_user "rm -rf /tmp/$TEST_USER-devca; TORHAUS_DEVICE_CA=/tmp/$TEST_USER-devca ./install/torhaus ca device" >/dev/null
t="$(as_user "openssl x509 -in /tmp/$TEST_USER-devca/ca.crt -noout -text")"
assert_contains "it covers a home network"        "$t" "IP:192.168.0.0/255.255.0.0"
assert_contains "and cannot be read as more"      "$t" "Name Constraints: critical"
as_user "cd /tmp/$TEST_USER-devca && openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout k.pem -out r.pem -subj /CN=x 2>/dev/null; for n in DNS:www.example.org IP:192.168.1.7; do openssl x509 -req -in r.pem -CA ca.crt -CAkey ca.key -set_serial 7 -days 1 -extfile <(echo subjectAltName=\$n) -out \${n%%:*}.pem 2>/dev/null; done" >/dev/null
assert_contains "it can vouch for a machine at home" "$(as_user "openssl verify -CAfile /tmp/$TEST_USER-devca/ca.crt /tmp/$TEST_USER-devca/IP.pem 2>&1")" "OK"
assert_missing  "and not for a site on the internet" "$(as_user "openssl verify -CAfile /tmp/$TEST_USER-devca/ca.crt /tmp/$TEST_USER-devca/DNS.pem 2>&1")" ".pem: OK"
as_user "rm -rf /tmp/$TEST_USER-devca2; TORHAUS_DEVICE_CA=/tmp/$TEST_USER-devca2 ./install/torhaus ca device --from $CA" >/dev/null
assert_contains "a CA taken over keeps its key: old certificates stay valid" "$(as_user "openssl verify -CAfile /tmp/$TEST_USER-devca2/ca.crt $CA/servers/testsrv/cert.pem 2>&1")" "OK"
assert_ok "and a taken-over device CA is the same file" "TORHAUS_DEVICE_CA=/tmp/$TEST_USER-devca3 ./install/torhaus ca device --from /tmp/$TEST_USER-devca && cmp /tmp/$TEST_USER-devca/ca.crt /tmp/$TEST_USER-devca3/ca.crt; r=\$?; rm -rf /tmp/$TEST_USER-devca /tmp/$TEST_USER-devca2 /tmp/$TEST_USER-devca3; exit \$r"

# What this scenario cannot show yet, so that the gap stays visible:
skip "revocation enforced during a handshake — needs a listener built from our own code; proven by hand against the Matrix proxy on torhaus-t1, not yet in the suite"

scenario_result
