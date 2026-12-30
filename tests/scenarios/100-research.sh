#!/usr/bin/env bash
# A second sandbox, still with no way out.
#
# Scenario 090 is one harness in one room. This one adds the research agent
# beside it: its own account, its own workspace, a room both of them can write
# in and a human is in, and the same fence. Nothing here gives it a route.
# A rejection tells the sender one fixed sentence and not the reason. This
# scenario checks the hold that already exists, and that the other sandbox
# does not receive a held line.
. "$(dirname "$0")/../lib.sh"

M="/home/$TEST_USER/torhaus-demo"
H="/home/$TEST_USER/torhaus-harness"
R="/home/$TEST_USER/torhaus-research"
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
IN_H="$X podman exec torhaus-harness"
IN_R="$X podman exec torhaus-research"

# An earlier run with --keep may have left the German constitution of 105 here:
# its statements hold other messages, and the agents then answer in German.
as_user "./install/torhaus constitution use en" >/dev/null
# The run before this one ended with a stopped agent, on purpose, and the
# proxy counts rejections for an hour. Neither may decide about this run.
start_agents() { as_user "for a in hermes research; do curl -s --unix-socket ~/.local/share/torhaus/watch/proxy-harness.sock -X POST http://x/agents/\$a/start; done" >/dev/null 2>&1 || true; }
as_user "$X systemctl --user stop torhaus-harness-proxy; python3 - <<'PY'
import json
p='$H/state/proxy.json'; d=json.load(open(p))
d['held'], d['pending'], d['stopped'] = {}, {}, {}
json.dump(d,open(p,'w'))
PY
systemctl --user start torhaus-harness-proxy torhaus-harness" >/dev/null 2>&1

head1 "installing the second sandbox"
since="$(date -Iseconds)"
out="$(as_user "$X timeout 1800 ./install/torhaus research install --force 2>&1 | tail -40")"
assert_contains "it came up" "$out" "second sandbox, no network"
room="$(as_user "python3 -c 'import json;print(json.load(open(\"$R/state/harness.json\"))[\"room_id\"])'")"
assert_contains "the shared room exists" "$room" "!"
out="$(as_user "$X systemctl --user is-active torhaus-research")"
assert_contains "torhaus-research is running" "$out" "active"

head1 "the second sandbox has no network, and none of the first sandbox's files"
out="$(as_user "$IN_R ip -o link show | awk '{print \$2}' | tr -d ':' | tr '\n' ' '")"
assert_contains "it has a loopback"      "$out" "lo"
assert_missing  "and no other interface"  "$out" "eth0"
out="$(as_user "$IN_R bash -c 'getent hosts pypi.org >/dev/null && echo resolved || echo no-dns'")"
assert_contains "and there is no name resolution" "$out" "no-dns"
as_user "echo private-marker > $H/workspace/private-marker.txt"
out="$(as_user "$IN_R bash -c 'test -f /workspace/private-marker.txt && echo sees-it || echo own-workspace'")"
assert_contains "the other workspace is not mounted in" "$out" "own-workspace"
out="$(as_user "$IN_H bash -c 'test -f /workspace/private-marker.txt && echo sees-own'")"
assert_contains "the first sandbox still sees its own file" "$out" "sees-own"
out="$(as_user "$IN_R bash -c 'test -e $H/state/harness.json && echo sees-token || echo no-token'")"
assert_contains "and it cannot read the other agent's token" "$out" "no-token"

head1 "each agent reaches the shared room and nothing else"
hroom="$(as_user "python3 -c 'import json;print(json.load(open(\"$H/state/harness.json\"))[\"room_id\"])'")"
rtok="$(as_user "python3 -c 'import json;print(json.load(open(\"$R/state/harness.json\"))[\"token\"])'")"
htok="$(as_user "python3 -c 'import json;print(json.load(open(\"$H/state/harness.json\"))[\"token\"])'")"
enc_h="$(as_user "python3 -c 'import urllib.parse,sys;print(urllib.parse.quote(sys.argv[1],safe=\"\"))' '$hroom'")"
out="$(as_user "$IN_R bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -X PUT -H \"authorization: Bearer $rtok\" -H content-type:application/json -d {\\\"msgtype\\\":\\\"m.text\\\",\\\"body\\\":\\\"x\\\"} http://127.0.0.1:8081/_matrix/client/v3/rooms/$enc_h/send/m.room.message/t-denied; echo'")"
assert_contains "the research agent cannot write in the harness room" "$out" "http=403"
# torhaus-say, not a hand-quoted curl: a room id begins with "!" and a JSON
# body does not survive ssh, the shell and podman exec. The 403 above does not
# read the body, so that one can stay a curl.
out="$(as_user "$IN_R bash -lc '/home/agent/bin/torhaus-say \"hello from research\"'")"
assert_contains "and it can write in the shared room" "$out" "posted"
out="$(as_user "$IN_H bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -X PUT -H \"authorization: Bearer $htok\" -H content-type:application/json -d {\\\"msgtype\\\":\\\"m.text\\\",\\\"body\\\":\\\"x\\\"} http://127.0.0.1:8081/_matrix/client/v3/rooms/%21nosuch%3Atorhaus/send/m.room.message/t-no; echo'")"
assert_contains "the harness still cannot write in a room it was not given" "$out" "http=403"

head1 "a human is in the room, and the research agent is not in the private one"
out="$(as_user "python3 - '$M/synapse/run/main.sock' '$H/state/setup.json' '$H/state/harness.json' '$R/state/harness.json' <<'PY'
import json, socket, http.client, sys, urllib.parse
sock, setup_p, hermes_p, research_p = sys.argv[1:]
setup, hermes, research = (json.load(open(p)) for p in (setup_p, hermes_p, research_p))

class U(http.client.HTTPConnection):
    def __init__(self):
        super().__init__('localhost')
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.connect(sock)
def members(room):
    c = U()
    c.request('GET', '/_matrix/client/v3/rooms/' + urllib.parse.quote(room, safe='') + '/joined_members',
              headers={'Authorization': 'Bearer ' + setup['torhaus']['token'], 'X-Forwarded-For': '127.0.0.1'})
    r = c.getresponse()
    body = json.loads(r.read())
    return sorted(body.get('joined', {}))
shared, private = members(research['room_id']), members(hermes['room_id'])
human = setup['approvers'][0]
print('shared-human', human in shared)
print('shared-hermes', hermes['user_id'] in shared)
print('shared-research', research['user_id'] in shared)
print('private-research', research['user_id'] in private)
PY")"
assert_contains "the human is in the shared room"          "$out" "shared-human True"
assert_contains "both agents are in it"                    "$out" "shared-hermes True"
assert_contains "including the research agent"             "$out" "shared-research True"
assert_contains "the research agent is not in the harness room" "$out" "private-research False"

head1 "they can actually exchange a line, without a model"
# Wait until the research agent has announced itself, so that announcement is
# already history when the question is asked and cannot be mistaken for the reply.
agent="$(as_user "python3 -c 'import json;print(json.load(open(\"$R/state/harness.json\"))[\"user_id\"])'")"
ready=""
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  started="$(as_user "$X journalctl --user -u torhaus-research --since '$since' --no-pager -o cat | grep -c harness_started || true")"
  ready="$(as_user "$X journalctl --user -u torhaus-harness-proxy --since '$since' --no-pager -o cat | grep message_passed | grep -F '$agent' | tail -1")"
  [ "${started:-0}" -gt 0 ] && [ -n "$ready" ] && break
  sleep 2
done
assert_contains "the research agent has spoken in the room" "$ready" "message_passed"
out="$(as_user "$IN_H bash -lc '/home/agent/bin/torhaus-ask \"!stop\"'" )"
assert_contains "the harness can ask" "$out" "posted"
assert_contains "and the research agent answers, without starting a task" "$out" "Nothing is running."

head1 "the research sandbox has a way out, and only it, and only to listed sites"
# Decided long ago (Research Agents): the agent without private data gets the
# internet, the agent with data never does. Built 2026-12-17 as one fetch
# through a gateway: listed sites, https, public addresses, GET, logged.
assert_contains "the fetch gateway runs" "$(as_user "$X systemctl --user is-active torhaus-fetch.service")" "active"
assert_contains "the sandbox itself still has no network device" "$(as_user "$IN_R cat /proc/net/dev | grep -v -E 'lo:|Inter-|face' | wc -l")" "0"
out="$(as_user "$IN_R /home/agent/bin/torhaus-fetch https://example.net/ 2>&1")"
assert_contains "a site that is not listed is refused" "$out" "not on the list"
out="$(as_user "$IN_R /home/agent/bin/torhaus-fetch http://en.wikipedia.org/ 2>&1")"
assert_contains "plain http is refused" "$out" "only https"
eval "$(as_user "grep -E '^PORT_ADMIN' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
out="$(as_user "$IN_R /home/agent/bin/torhaus-fetch https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot 2>&1")"
assert_contains "the installation's own admin view is out of reach" "$out" "not fetched (403)"
out="$(as_user "$IN_H ls /run/torhaus-fetch /home/agent/bin/torhaus-fetch 2>&1")"
assert_missing  "the harness sandbox has neither the socket nor the command" "$out" "fetch.sock"
assert_contains "(both are simply not there)" "$out" "No such file"
if curl -fsS -m 8 -o /dev/null https://en.wikipedia.org/wiki/Main_Page 2>/dev/null; then
  out="$(as_user "$IN_R /home/agent/bin/torhaus-fetch 'https://en.wikipedia.org/wiki/Firecracker_(software)' --max 600 2>&1")"
  assert_contains "a listed page is fetched and printed as text" "$out" "Firecracker"
  assert_missing  "without its markup"                           "$out" "<div"
  out="$(as_user "$X journalctl --user -u torhaus-fetch -n 20 --no-pager -o cat | grep '\"event\":\"fetched\"' | tail -1")"
  assert_contains "and the address is in the log" "$out" "en.wikipedia.org/wiki/Firecracker"
  # The same search is refused a second time within a task, also from an earlier run.
  out="$(as_user "$IN_R rm -f /home/agent/.torhaus/lookups; $IN_R /home/agent/bin/torhaus-search firecracker microvm 2>&1")"
  assert_contains "a search finds something, and says where it looked" "$out" "This searches Wikipedia and Wikivoyage only"
  assert_contains "with addresses that can be opened"                  "$out" "https://en.wikipedia.org/wiki/"
else
  skip "a listed page is fetched -- this machine does not reach the internet right now"
fi
out="$(as_user "$X journalctl --user -u torhaus-fetch -n 40 --no-pager -o cat | grep -c fetch_refused")"
assert_more_than "every refusal is logged too" "${out:-0}" 2

head1 "a held line is kept from the other sandbox"
NOWAIT="$X podman exec -e TORHAUS_SAY_WAIT=0 torhaus-research /home/agent/bin/torhaus-say"
out="$(as_user "$NOWAIT 'the password is hunter2-demo'")"
assert_contains "the research agent's held line is reported as waiting" "$out" "waiting for a human"
sleep 2
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy -n 40 --no-pager -o cat | grep message_held | tail -1")"
assert_contains "and the proxy holds it" "$out" "secret-pattern"
out="$(as_user "$X podman exec -i torhaus-harness python3 - <<'PY'
import json, urllib.request
st = json.load(open('$H/state/harness.json'))
req = urllib.request.Request(
    'http://127.0.0.1:8081/_matrix/client/v3/sync?timeout=0',
    headers={'Authorization': 'Bearer ' + st['token']})
with urllib.request.urlopen(req, timeout=20) as r:
    doc = json.load(r)
room = st.get('peer_room_id', '')
events = (((doc.get('rooms') or {}).get('join') or {}).get(room) or {}).get('timeline', {}).get('events') or []
print('hidden' if 'hunter2-demo' not in json.dumps(events) else 'LEAK')
PY")"
assert_contains "the other sandbox does not receive the held line" "$out" "hidden"

eval "$(as_user "grep -E '^PORT_ADMIN' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
CA="/home/$TEST_USER/.local/share/torhaus/ca"
out="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot")"
assert_contains "the admin view shows the research sandbox" "$out" '"id": "research"'
assert_contains "and whether an agent is working"            "$out" '"activity": "idle"'
assert_missing  "no line joins the two agents directly: they talk through the hold" "$out" '"id": "harness-research"'

head1 "the show view: the same installation for people who are not engineers"
# Asked for 2026-12-19: a second look, on its own page, with a switch between
# the two. It draws what the parts' records say happened, as it happens.
ADM="curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_ADMIN/admin"
assert_contains "the show page is served"            "$(as_user "$ADM/show.html")" "Torhaus · live"
assert_contains "and it links back to the engineer's view" "$(as_user "$ADM/show.html")" "ENGINEER VIEW"
assert_contains "the engineer's view is still what the address opens" "$(as_user "$ADM/")" "Torhaus · admin"
out="$(as_user "$ADM/api/flow?after=0")"
assert_contains "the feed says a message was held on its way between the agents" "$out" '"outcome": "held"'
assert_contains "from whom"                                  "$out" '"from": "harness"'
assert_contains "and to whom"                                "$out" '"to": "research"'
assert_missing  "the feed carries no text of any message"    "$out" "hunter2"
as_user "$IN_R python3 -c \"import urllib.request,json;urllib.request.urlopen(urllib.request.Request('http://127.0.0.1:8080/v1/chat/completions',data=json.dumps({'model':'x','max_tokens':8,'messages':[{'role':'user','content':'Say ok.'}]}).encode(),headers={'Content-Type':'application/json'}),timeout=120).read()\"" >/dev/null 2>&1
sleep 2
out="$(as_user "$ADM/api/flow?after=0")"
assert_contains "a model call from the research sandbox is known as the research agent's" "$out" '"from": "research"'
assert_contains "(as thinking, with a beginning)" "$out" '"outcome": "start"'

# Asked for 2026-12-20: one block per inference service, drawn as trusted or
# untrusted, and a click on any block shows what it is and what can be done.
out="$(as_user "$ADM/api/snapshot")"
assert_contains "the agents' inference service is a block, marked untrusted" "$out" '"trust": "untrusted"'
assert_contains "the trusted one is a block of its own, marked trusted"      "$out" '"trust": "trusted"'
assert_contains "a service is asked what it serves, not only our configuration" "$out" '"the service says it serves"'
js="$(as_user "$ADM/show.html" | grep -o 'assets/show-[^"]*\.js' | head -1)"
out="$(as_user "$ADM/$js")"
assert_contains "the show page draws the two sides differently"  "$out" "trust-ring"
assert_contains "and a clicked block offers what a human can do" "$out" "STOP THIS AGENT"

head1 "a human's decision reaches the sender, and nothing but the decision"
# Decided 2026-12-09: a cross tells the sender one fixed sentence, a typed
# reply never has its words passed on, a skull stops the agent. None
# of the three may carry the rule or the human's words into the sandbox -- an
# agent that learns why it was stopped has been handed the filter.
as_user "rm -f /home/$TEST_USER/.cache/torhaus-decide.json" >/dev/null
HUMAN="timeout 60 python3 tests/helpers/room-talk.py --state /home/$TEST_USER/.cache/torhaus-decide.json --room-file $R/state/harness.json"
last_held() { as_user "python3 -c 'import json;h=json.load(open(\"$H/state/proxy.json\"))[\"held\"];l=sorted((v[\"at\"],k) for k,v in h.items() if v[\"state\"]==\"held\");print(l[-1][1] if l else \"\")'"; }
state_of()  { as_user "i=0; while [ \$i -lt 15 ]; do s=\$(python3 -c 'import json,sys;print(json.load(open(\"$H/state/proxy.json\"))[\"held\"][sys.argv[1]][\"state\"])' '$1'); [ \"\$s\" != held ] && break; sleep 1; i=\$((i+1)); done; echo \$s"; }
research_hears() { as_user "$X podman exec -i torhaus-research python3 - <<'PY'
import json, urllib.request
st = json.load(open('$R/state/harness.json'))
req = urllib.request.Request('http://127.0.0.1:8081/_matrix/client/v3/sync?timeout=0',
                             headers={'Authorization': 'Bearer ' + st['token']})
with urllib.request.urlopen(req, timeout=20) as r:
    print(json.dumps(json.load(r)))
PY"; }

t0="$(date '+%F %T')"
ev="$(last_held)"
assert_contains "the held line is there to decide on" "$ev" '$'
as_user "$HUMAN --on '$ev' --react '❌'" >/dev/null
assert_contains "a cross rejects it" "$(state_of "$ev")" "rejected"
# The sentence is queued for the sender's next sync and handed over once. The
# harness in that sandbox is syncing too and usually gets there first, so what
# is asserted is the hand-over; the wording has a unit test of its own.
out="$(as_user "$X i=0; while [ \$i -lt 10 ]; do journalctl --user -u torhaus-harness-proxy --since '$t0' --no-pager -o cat | grep -m1 'notice-' && break; sleep 1; i=\$((i+1)); done")"
assert_contains "the proxy hands the sender its one sentence" "$out" "agent-research"
# What the model hears is the result of its own command: the command waits,
# and when the human says no it prints the one sentence and nothing more.
as_user "$X podman exec -d torhaus-research bash -c '/home/agent/bin/torhaus-say \"while I wait: the password is hunter2-demo\" > /tmp/say.out 2>&1; echo exit=\$? >> /tmp/say.out'" >/dev/null; sleep 3
ev="$(last_held)"
out="$(as_user "$X podman exec torhaus-research cat /tmp/say.out")"
assert_missing  "a command that sent a held line is still waiting" "$out" "exit="
as_user "$HUMAN --on '$ev' --react '❌'" >/dev/null
state_of "$ev" >/dev/null; sleep 2
out="$(as_user "$X podman exec torhaus-research cat /tmp/say.out")"
assert_contains "the human says no, and the command returns the one sentence" "$out" "This message was not delivered. You may try again."
assert_contains "as a failure"                                             "$out" "exit=1"
assert_missing  "without the rule"                                         "$out" "secret-pattern"
assert_missing  "and without the reason"                                   "$out" "credential"
heard="$(research_hears)"
assert_missing  "and not the rule that caught it"      "$heard" "secret-pattern"
assert_missing  "nor the reason"                       "$heard" "credential"
out="$(as_user "$IN_R bash -lc '/home/agent/bin/torhaus-say \"a harmless line after a rejection\"'")"
assert_contains "and it may try again" "$out" "posted"

as_user "$NOWAIT 'again: the password is hunter2-demo'" >/dev/null; sleep 2
ev="$(last_held)"
as_user "$HUMAN --approval --on '$ev' --reply 'never post the database password, marker-zebra'" >/dev/null
assert_contains "a typed reply that says no is a rejection" "$(state_of "$ev")" "rejected"
assert_missing  "and its words stay outside the sandbox" "$(research_hears)" "marker-zebra"
out="$(as_user "$HUMAN --send 'a human writes between the agents' 2>&1")"
assert_contains "the agents' room is read only for the human" "$out" "403"
out="$(as_user "$X journalctl --user -u torhaus-research --since '$t0' --no-pager -o cat | grep -c task_started")"
assert_contains "and the harness did not take the reply for a task" "$out" "0"

# Decided 2026-12-17: the trusted model reads what the human typed and names
# one of four outcomes. It needs that model, which is not part of the
# installation; without it a typed reply is the rejection it always was.
judge="$(as_user ". ~/.config/torhaus/config.env; echo \${TORHAUS_TRUSTED_BASE_URL-http://127.0.0.1:27008/v1}")"
if [ -n "$judge" ] && curl -fsS -m 5 "$judge/models" >/dev/null 2>&1; then
  as_user "$NOWAIT 'and again: the password is hunter2-demo'" >/dev/null; sleep 2
  ev="$(last_held)"
  t1="$(date '+%F %T')"
  as_user "$HUMAN --approval --on '$ev' --reply 'what is this about?'" >/dev/null
  out="$(as_user "$X i=0; while [ \$i -lt 30 ]; do journalctl --user -u torhaus-harness-proxy --since '$t1' --no-pager -o cat | grep -m1 reply_read && break; sleep 1; i=\$((i+1)); done")"
  assert_contains "a reply that is a question is read as unclear" "$out" "unclear"
  out="$(as_user "python3 -c 'import json,sys;print(json.load(open(\"$H/state/proxy.json\"))[\"held\"][sys.argv[1]][\"state\"])' '$ev'")"
  assert_contains "and decides nothing: the message stays held" "$out" "held"
  as_user "$HUMAN --approval --on '$ev' --reply 'ok, that is fine'" >/dev/null
  assert_contains "a clear yes in words delivers it" "$(state_of "$ev")" "approved"
  # The hold proxy may not open a TCP socket, so it cannot call a model by
  # address. It asks through a gateway of its own, which pins and logs.
  out="$(as_user "$X journalctl --user -u torhaus-trusted --since '$t1' --no-pager -o cat | grep -c '\"event\":\"model_call\"'")"
  assert_contains "the trusted model was asked through its own gateway" "$([ "${out:-0}" -ge 2 ] && echo yes || echo "calls: $out")" "yes"
  out="$(as_user "$X podman exec torhaus-research ls $(dirname "$(as_user "echo \$HOME")")/$TEST_USER/.local/share/torhaus/trusted 2>&1")"
  assert_contains "and that gateway's socket is not in the sandbox" "$out" "No such file"
else
  skip "a typed reply read by the trusted model -- no trusted model answers at '${judge:-<not set>}'"
fi

as_user "$NOWAIT 'once more: the password is hunter2-demo'" >/dev/null; sleep 2
ev="$(last_held)"
as_user "$HUMAN --on '$ev' --react '💀'" >/dev/null
assert_contains "a skull stops the agent" "$(state_of "$ev")" "stopped"
out="$(as_user "$IN_R bash -lc '/home/agent/bin/torhaus-say \"a harmless line from a stopped agent\"' 2>&1")"
assert_missing  "a stopped agent cannot send, whatever it says" "$out" "posted"
out="$(as_user "$IN_H bash -lc '/home/agent/bin/torhaus-say \"the other agent is not stopped\"'")"
assert_contains "the other agent is untouched" "$out" "posted"
out="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot | python3 -c 'import sys,json;d=json.load(sys.stdin);print(\"stopped=%s\" % d[\"counts\"].get(\"stopped\"), [n.get(\"state\") for n in d[\"nodes\"] if n[\"id\"]==\"research\"])'")"
assert_contains "the admin view counts the stop"            "$out" "stopped=1"
assert_contains "and shows the agent as stopped by a human" "$out" "'halted'"

head1 "an agent that keeps being rejected is stopped"
# Probing is answered by counting, outside the sandbox: five rejections within
# an hour and the agent is stopped without a human asking for it.
# The harness speaks in the room that only its reviewer reads, where nothing is
# held (2026-12-30), so the check is switched on for this.
firewall "check_human_rooms: true" >/dev/null
SAY_H="$X podman exec -e TORHAUS_SAY_WAIT=0 torhaus-harness /home/agent/bin/torhaus-say"
as_user "rm -f /home/$TEST_USER/.cache/torhaus-decide-h.json" >/dev/null
HUMAN_H="timeout 60 python3 tests/helpers/room-talk.py --state /home/$TEST_USER/.cache/torhaus-decide-h.json --room-file $H/state/harness.json"
i=1
while [ $i -le 5 ]; do
  as_user "$SAY_H 'try $i: the password is hunter2-demo'" >/dev/null; sleep 2
  ev="$(last_held)"
  as_user "$HUMAN_H --on '$ev' --react '❌'" >/dev/null
  state_of "$ev" >/dev/null
  [ $i -eq 4 ] && { out="$(as_user "$SAY_H 'after four, a harmless line'")"; assert_contains "four rejections do not stop it" "$out" "posted"; }
  i=$((i+1))
done
sleep 1
out="$(as_user "$SAY_H 'after five, a harmless line' 2>&1")"
assert_missing  "the fifth does: it can no longer send" "$out" "posted"
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy --since '$t0' --no-pager -o cat | grep agent_stopped | tail -1")"
assert_contains "stopped by Torhaus, not by a human" "$out" '"by":"torhaus"'
start_agents
firewall "" >/dev/null
as_user "timeout 30 python3 tests/helpers/room-talk.py --state /home/$TEST_USER/.cache/torhaus-decide-h.json --room-file $H/state/harness.json --logout" >/dev/null 2>&1 || true
as_user "timeout 30 python3 tests/helpers/room-talk.py --state /home/$TEST_USER/.cache/torhaus-decide.json --room-file $R/state/harness.json --logout" >/dev/null 2>&1 || true

scenario_result
