#!/usr/bin/env bash
# The keystore's own web page, behind the installation's one door.
#
# Asked for 2026-12-29: a human stores a token in a browser, without a shell.
# The page shares its address with a chat client that shows what agents write,
# so its login may store a secret, and reads one back only where the admin pages are open.
. "$(dirname "$0")/../lib.sh"

CA="/home/$TEST_USER/.local/share/torhaus/ca"
eval "$(as_user "grep -E '^PORT_EDGE_TLS' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
DOOR="https://127.0.0.1:$PORT_EDGE_TLS"
C="curl -sS --cacert /home/$TEST_USER/.local/share/torhaus-ca/ca.crt"

head1 "without a keystore the door knows nothing about one"
assert_contains "no page" "$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/ui/")" "http=404"

head1 "with one, its page is behind the door"
as_user "sed -i '/^TORHAUS_KEYSTORE=/d' ~/.config/torhaus/config.env; echo TORHAUS_KEYSTORE=true >> ~/.config/torhaus/config.env" >/dev/null
out="$(torhaus keystore install)"
assert_contains "the address is printed" "$out" "/ui/"
sleep 5
assert_contains "the page is served" "$(as_user "$C $DOOR/ui/")" "<title>OpenBao"
port="$(as_user "sed -n 's/^api_addr.*:\([0-9]*\)\"/\1/p' ~/.local/share/torhaus/keystore/bao.hcl")"
assert_missing "not without the door's certificate" "$(as_user "$C https://127.0.0.1:$port/v1/sys/health")" "initialized"

head1 "the login stores a secret and cannot read it back"
login="$(torhaus keystore login)"
assert_contains "the login is named" "$login" "admin"
as_user "$C $DOOR/v1/auth/userpass/login/admin -d \"{\\\"password\\\":\\\"\$(cat ~/.local/share/torhaus/keystore/ui-password)\\\"}\" | python3 -c 'import json,sys;print(json.load(sys.stdin)[\"auth\"][\"client_token\"])' > ~/.ks-test" >/dev/null
H="-H \"X-Vault-Token: \$(cat ~/.ks-test)\""
assert_contains "it stores"        "$(as_user "$C $H -o /dev/null -w 'http=%{http_code}' $DOOR/v1/secret/data/test/one -d '{\"data\":{\"token\":\"x\"}}'")" "http=200"
assert_contains "it lists names"   "$(as_user "$C $H '$DOOR/v1/secret/metadata/test?list=true'")" "one"
assert_contains "it reads no value" "$(as_user "$C $H -w 'http=%{http_code}' $DOOR/v1/secret/data/test/one")" "http=403"
torhaus admin actions open >/dev/null
assert_contains "where the admin pages are open, it reads" "$(as_user "$C $H -w 'http=%{http_code}' $DOOR/v1/secret/data/test/one")" "http=200"
torhaus admin actions login >/dev/null
assert_contains "and not any more when they ask for a login" "$(as_user "$C $H -w 'http=%{http_code}' $DOOR/v1/secret/data/test/one")" "http=403"
assert_contains "it changes no policy" "$(as_user "$C $H -o /dev/null -w 'http=%{http_code}' $DOOR/v1/sys/policies/acl/torhaus-human -X DELETE")" "http=403"

head1 "a second install keeps the login, and switching it off closes the page"
before="$(as_user "sha256sum ~/.local/share/torhaus/keystore/ui-password")"
torhaus keystore install >/dev/null; sleep 5
assert_contains "the same password" "$(as_user "sha256sum ~/.local/share/torhaus/keystore/ui-password")" "${before%% *}"
as_user "rm -f ~/.ks-test; sed -i 's/^TORHAUS_KEYSTORE=.*/TORHAUS_KEYSTORE=false/' ~/.config/torhaus/config.env" >/dev/null
torhaus keystore install >/dev/null; sleep 2
assert_contains "the door is closed again" "$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/ui/")" "http=404"

scenario_result
