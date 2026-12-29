#!/usr/bin/env bash
# A Matrix client in the browser, handed out by the installation's own door.
#
# Asked for 2026-12-20: testing should need a browser and nothing else. It is
# an optional step, for test installations: the client is third-party code.
. "$(dirname "$0")/../lib.sh"

CA="/home/$TEST_USER/.local/share/torhaus/ca"
eval "$(as_user "grep -E '^PORT_EDGE_TLS' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
DOOR="https://127.0.0.1:$PORT_EDGE_TLS"
C="curl -sS --cacert /home/$TEST_USER/.local/share/torhaus-ca/ca.crt"

head1 "the door serves no web client until one is installed"
out="$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/element/")"
assert_contains "a default installation has none" "$out" "http=404"
assert_contains "and says so" "$(torhaus element status)" "not installed"

head1 "installing it: pinned, hash-checked, and only the door's unit changes"
out="$(torhaus element install)"
assert_contains "it is unpacked"                    "$out" "unpacking Element Web"
assert_contains "and the address is printed"        "$out" "/element/"
assert_contains "with a warning what it is"         "$out" "third-party"
sleep 3
out="$(as_user "$C $DOOR/element/")"
assert_contains "the page is served through the door, with no certificate asked" "$out" "<title>Element</title>"
out="$(as_user "$C $DOOR/element/config.json")"
assert_contains "the client is told the door is its homeserver" "$out" "\"base_url\":\"https://127.0.0.1:$PORT_EDGE_TLS\""
assert_contains "and that no other homeserver may be typed in"  "$out" '"disable_custom_urls":true'
assert_missing  "the packaged configuration is not what is served" "$out" "matrix.org"
out="$(as_user "$C -o /dev/null -w 'http=%{http_code}' -X POST $DOOR/element/")"
assert_contains "the client is read, never written" "$out" "http=405"
out="$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/_matrix/client/versions")"
assert_contains "the homeserver still answers behind the same door" "$out" "http=200"
out="$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/admin/")"
assert_contains "and so does the admin view" "$out" "http=200"
assert_contains "status knows the version" "$(torhaus element status)" "Element Web v"

head1 "taking it away again, and putting it back for whoever looks at this installation"
out="$(torhaus element uninstall)"
sleep 3
assert_contains "the door stops serving it" "$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/element/")" "http=404"
assert_contains "the homeserver is untouched" "$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/_matrix/client/versions")" "http=200"
torhaus element install >/dev/null
sleep 3
assert_contains "installed again from the cached, verified archive" "$(as_user "$C -o /dev/null -w 'http=%{http_code}' $DOOR/element/")" "http=200"

scenario_result
