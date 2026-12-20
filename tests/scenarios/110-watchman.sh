#!/usr/bin/env bash
# The watchman: one service that looks at all the others.
#
# Until 2026-12-17 nothing watched an installation. A homeserver that did not
# come back after a reboot went unseen for two days, and an agent a human had
# stopped could not be started again. The scenario stops both agents itself and
# starts them again; what 100 and 105 left behind does not matter.
. "$(dirname "$0")/../lib.sh"

M="/home/$TEST_USER/torhaus-demo"
H="/home/$TEST_USER/torhaus-harness"
W="/home/$TEST_USER/.local/share/torhaus/watch"
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
active() { as_user "$X systemctl --user is-active $1" 2>/dev/null; }
wait_for() { # wait_for UNIT STATE SECONDS
  local i=0
  while [ $i -lt "$3" ]; do [ "$(active "$1")" = "$2" ] && break; sleep 2; i=$((i+2)); done
  active "$1"
}

head1 "the watchman is there and sees the parts"
assert_contains "it runs" "$(active torhaus-watch.service)" "active"
sleep 20 # one round
out="$(as_user "$X ./install/torhaus watch status 2>&1")"
assert_contains "it lists the homeserver's unit"   "$out" "torhaus-demo-synapse.service"
assert_contains "it lists the sandbox"             "$out" "torhaus-harness.service"
assert_contains "it measured the disk"             "$out" "disk free"
assert_contains "the door answers its check"       "$(printf '%s' "$out" | grep -E '^ +door ')" "ok"
assert_contains "and so does the homeserver"       "$(printf '%s' "$out" | grep -E '^ +homeserver ')" "ok"

head1 "a part that stops is started again, and it is written down"
as_user "$X systemctl --user stop torhaus-demo-bot-a.service" >/dev/null
assert_contains "the part is back without anyone asking" "$(wait_for torhaus-demo-bot-a.service active 50)" "active"
out="$(as_user "tail -20 $W/events.jsonl")"
assert_contains "the record says what was done" "$out" "torhaus-demo-bot-a.service was not running and was started"

head1 "a part set to stay stopped stays stopped"
out="$(as_user "$X ./install/torhaus part stop torhaus-demo-bot-a.service 2>&1")"
assert_contains "the watchman takes the order" "$out" '"state":"stop"'
sleep 35
assert_contains "two rounds later it is still down" "$(active torhaus-demo-bot-a.service)" "inactive"
as_user "$X ./install/torhaus part start torhaus-demo-bot-a.service" >/dev/null 2>&1
assert_contains "and it runs again when told to" "$(wait_for torhaus-demo-bot-a.service active 20)" "active"

head1 "a stopped agent is started again"
SAY_H="$X podman exec -e TORHAUS_SAY_WAIT=0 torhaus-harness /home/agent/bin/torhaus-say"
# Its voice only, the way the firewall stops an agent after too many rejections:
# the sandbox goes on running.
as_user "curl -sS -m 10 -X POST --unix-socket $W/proxy-harness.sock http://p/agents/hermes/stop" >/dev/null
out="$(as_user "$SAY_H 'still stopped' 2>&1")"
assert_missing  "the harness arrives here stopped" "$out" "posted"
out="$(as_user "$X ./install/torhaus agent start hermes 2>&1")"
assert_contains "a command on the host starts it" "$out" '"state":"start"'
out="$(as_user "tail -3 $W/events.jsonl")"
assert_contains "the record says it was the command line" "$out" "on the command line started torhaus-harness.service"
sleep 8
out="$(as_user "$SAY_H 'started again' 2>&1")"
assert_contains "and it can send again" "$out" "posted"

out="$(as_user "$X ./install/torhaus agent stop hermes 2>&1")"
assert_contains "the same command stops it" "$out" '"state":"stop"'
assert_contains "its sandbox is down"          "$(wait_for torhaus-harness.service inactive 30)" "inactive"
sleep 35
assert_contains "and stays down"               "$(active torhaus-harness.service)" "inactive"
out="$(as_user "curl -sS -m 10 --unix-socket $W/proxy-harness.sock http://p/agents")"
assert_contains "and the hold proxy refuses its account" "$out" '"hermes":"stopped"'
as_user "$X ./install/torhaus agent start hermes" >/dev/null 2>&1
assert_contains "started again, the sandbox is up" "$(wait_for torhaus-harness.service active 40)" "active"

head1 "the admin view acts only for a human who logs in"
as_user "$X ./install/torhaus agent stop research" >/dev/null 2>&1
eval "$(as_user "grep -E '^PORT_ADMIN' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
CA="/home/$TEST_USER/.local/share/torhaus/ca"
PW="$(as_user "cat ~/.config/torhaus/human-password.txt")"
ADMIN="curl -sS -m 60 --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem"
out="$(as_user "$ADMIN https://127.0.0.1:$PORT_ADMIN/admin/api/watch")"
assert_contains "the view gets the watchman's picture" "$out" '"units"'
out="$(as_user "$ADMIN -w ' http=%{http_code}' -H 'Content-Type: application/json' -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"start\",\"user\":\"boris\",\"password\":\"not-the-password\"}' https://127.0.0.1:$PORT_ADMIN/admin/api/act")"
assert_contains "a wrong password starts nothing" "$out" "http=403"
out="$(as_user "curl -sS -m 10 --unix-socket $W/proxy-harness.sock http://p/agents")"
assert_contains "the research agent is still stopped" "$out" '"research":"stopped"'
out="$(as_user "$ADMIN -w ' http=%{http_code}' -H 'Content-Type: application/json' -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"start\",\"user\":\"boris\",\"password\":\"$PW\"}' https://127.0.0.1:$PORT_ADMIN/admin/api/act")"
assert_contains "the human's own password does" "$out" "http=200"
out="$(as_user "curl -sS -m 10 --unix-socket $W/proxy-harness.sock http://p/agents")"
assert_contains "the research agent may send again" "$out" '"research":"running"'
out="$(as_user "$X journalctl --user -u torhaus-admin -n 30 --no-pager -o cat")"
assert_contains "the admin service wrote down who acted" "$out" "admin_action"

head1 "a showroom installation: the buttons ask for no login, when it is switched on"
# Asked for 2026-12-18. Off unless switched on; switching touches one line of
# one unit and rebuilds nothing.
ACT="$ADMIN -w ' http=%{http_code}' -H 'Content-Type: application/json' https://127.0.0.1:$PORT_ADMIN/admin/api/act"
out="$(as_user "$ADMIN https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot")"
assert_contains "the page is told that a login is asked" "$out" '"actions": "login"'
out="$(as_user "$ACT -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"stop\"}'")"
assert_contains "without a login nothing happens" "$out" "http=403"
room_before="$(as_user "python3 -c 'import json;print(json.load(open(\"/home/$TEST_USER/torhaus-research/state/harness.json\"))[\"room_id\"])'")"
out="$(as_user "$X ./install/torhaus admin actions open 2>&1")"
assert_contains "switching it on says what that means" "$out" "anyone who reaches the page"
as_user "i=0; while [ \$i -lt 20 ]; do $ADMIN -o /dev/null https://127.0.0.1:$PORT_ADMIN/admin/api/health 2>/dev/null && break; sleep 1; i=\$((i+1)); done" >/dev/null
out="$(as_user "$ADMIN https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot")"
assert_contains "the page is told" "$out" '"actions": "open"'
out="$(as_user "$ACT -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"stop\"}'")"
assert_contains "now the button works without one" "$out" "http=200"
out="$(as_user "curl -sS -m 10 --unix-socket $W/proxy-harness.sock http://p/agents")"
assert_contains "the research agent is stopped" "$out" '"research":"stopped"'
out="$(as_user "$ACT -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"start\"}'")"
assert_contains "and started again" "$out" "http=200"
out="$(as_user "$X journalctl --user -u torhaus-admin -n 20 --no-pager -o cat")"
assert_contains "the record says nobody was identified" "$out" "no login"
out="$(as_user "$X ./install/torhaus admin actions login 2>&1")"
assert_contains "switching it off again" "$out" "ask for a Matrix name and password"
as_user "i=0; while [ \$i -lt 20 ]; do $ADMIN -o /dev/null https://127.0.0.1:$PORT_ADMIN/admin/api/health 2>/dev/null && break; sleep 1; i=\$((i+1)); done" >/dev/null
out="$(as_user "$ACT -d '{\"kind\":\"agents\",\"name\":\"research\",\"verb\":\"stop\"}'")"
assert_contains "and a login is asked again" "$out" "http=403"
assert_contains "the rooms were not touched" "$(as_user "python3 -c 'import json;print(json.load(open(\"/home/$TEST_USER/torhaus-research/state/harness.json\"))[\"room_id\"])'")" "$room_before"
out="$(as_user "tail -5 $W/events.jsonl")"
assert_contains "and the watchman's record names the human" "$out" "@boris:"
out="$(as_user "$ADMIN https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot")"
assert_contains "the picture has the trusted model in it"        "$out" '"id": "trusted-model"'
assert_contains "and the watchman"                               "$out" '"id": "watchman"'
assert_contains "the demo scripts are drawn as scripts"          "$out" '"kind": "script"'
assert_contains "an agent carries the name it is stopped by"     "$out" '"agent": "research"'
assert_missing  "and never the password"                 "$out" "$PW"

head1 "none of this is reachable from a sandbox"
out="$(as_user "$X podman exec torhaus-harness ls $W 2>&1")"
assert_contains "the control sockets are not in the harness sandbox" "$out" "No such file"
out="$(as_user "$X podman exec torhaus-research ls $W 2>&1")"
assert_contains "nor in the research sandbox" "$out" "No such file"

head1 "the humans are told in a room of their own"
out="$(as_user "cat $W/watch.json")"
assert_contains "the watchman made its admin room" "$out" '"admin_room": "!'
room="$(as_user "python3 -c 'import json;print(json.load(open(\"$W/watch.json\"))[\"admin_room\"])'")"
out="$(as_user "python3 - <<PY
import json, urllib.request, urllib.parse, http.client, socket
tok = json.load(open('$M/state/setup.json'))['torhaus']['token']
class U(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX); self.sock.connect('$M/synapse/run/main.sock')
c = U('hs'); c.request('GET', '/_matrix/client/v3/rooms/' + urllib.parse.quote('$room') + '/joined_members', headers={'Authorization': 'Bearer ' + tok, 'X-Forwarded-For': '127.0.0.1'})
print(sorted(json.load(c.getresponse()).get('joined', {})))
c = U('hs'); c.request('GET', '/_matrix/client/v3/rooms/' + urllib.parse.quote('$room') + '/members', headers={'Authorization': 'Bearer ' + tok, 'X-Forwarded-For': '127.0.0.1'})
print('all:', sorted(e['state_key'] for e in json.load(c.getresponse()).get('chunk', [])))
PY")"
assert_contains "the human is invited"            "$out" "@boris:"
assert_missing  "and no agent is, in any way"     "$out" "@agent"

scenario_result
