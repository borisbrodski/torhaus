#!/usr/bin/env bash
# A real harness at work, and the two doors it has.
#
# Scenario 080 proves the channel exists. This one puts an agent harness in it
# and asks the questions that only matter once something real is running:
#
#   - can it reach anything but its two sockets?        (it must not)
#   - can it choose its own model?                      (it must not)
#   - can it do more Matrix than say things and listen? (it must not)
#   - are its words checked where somebody else reads?  (they are)
#   - and with all that in place, can it actually work? (it must)
#
# The last question is the one that needs a model, so it is the only part that
# is skipped when there is none; everything above it is asserted either way.
. "$(dirname "$0")/../lib.sh"

M="/home/$TEST_USER/torhaus-demo"
H="/home/$TEST_USER/torhaus-harness"
UNITS="/home/$TEST_USER/.config/systemd/user"
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
# Inside the sandbox. podman exec is the test's way in; the harness itself has
# no such way out.
IN="$X podman exec torhaus-harness"

head1 "installing the harness"
out="$(as_user "$X timeout 1800 ./install/torhaus harness install --force 2>&1 | tail -60")"
assert_contains "the sandbox image is there or gets built" "$out" "torhaus-agent:"
# A reinstall keeps the room that is already there, so the message differs
# between the first run and the next; what must be true either way is that the
# harness has a room.
room_now="$(as_user "python3 -c 'import json;print(json.load(open(\"$H/state/harness.json\"))[\"room_id\"])'")"
assert_contains "it has an account and a room of its own"  "$room_now" "!"
assert_contains "the gateway, the hold proxy and the sandbox are up" "$out" "gateway, hold proxy, sandbox"

for unit in gateway harness-proxy harness; do
  out="$(as_user "$X systemctl --user is-active torhaus-$unit")"
  assert_contains "torhaus-$unit is running" "$out" "active"
done
out="$(as_user "$X journalctl --user -u torhaus-harness -n 200 --no-pager -o cat | grep -c harness_started")"
assert_more_than "the harness came up inside the sandbox" "$out" 0
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy -n 200 --no-pager -o cat | grep -c message_passed")"
assert_more_than "and said so in the room, through the hold proxy" "$out" 0

# 2026-12-30: from its second compaction on, Hermes summarised nothing in a run
# of an agent that works in silence, and compacted before every step. The image is patched.
out="$(as_user "$X podman exec -e HERMES_HOME=/tmp/check torhaus-harness /opt/hermes/bin/python /opt/hermes-patches/check.py")"
assert_contains "Hermes gets smaller at every compaction" "$out" "ok   a silent agent with a todo list"
# 2026-12-31: the task stood in the process list, and "pkill -f" with a word of it ended Hermes.
assert_contains "Hermes takes its task from stdin"        "$out" "ok   the task comes on stdin"
assert_missing  "in every case that is known"             "$out" "FAIL"

head1 "the sandbox has no network"
out="$(as_user "$IN ip -o link show | awk '{print \$2}' | tr -d ':' | tr '\n' ' '")"
assert_contains "it has a loopback"                "$out" "lo"
assert_missing  "and no other interface"           "$out" "eth0"
eval "$(as_user "grep -E '^TORHAUS_MODEL_BASE_URL' ~/.config/torhaus/config.env | sed 's/ *#.*//'")"
model_host="${TORHAUS_MODEL_BASE_URL#*//}"; model_host="${model_host%%/*}"
out="$(as_user "$IN bash -c 'curl -s -m 3 -o /dev/null -w http=%{http_code} http://$model_host/v1/models; echo'")"
assert_contains "the model's real address is unreachable from in there" "$out" "http=000"
out="$(as_user "$IN bash -c 'getent hosts pypi.org >/dev/null && echo resolved || echo no-dns'")"
assert_contains "and there is no name resolution at all" "$out" "no-dns"
out="$(as_user "$IN bash -c 'ls $H/run/'")"
assert_contains "the gateway's socket is mounted in" "$out" "model.sock"
assert_contains "and the hold proxy's"               "$out" "agents.sock"

head1 "the model is the installation's choice, not the agent's"
out="$(as_user "$IN bash -c 'curl -s -m 10 http://127.0.0.1:8080/v1/models'")"
assert_contains "the gateway offers the pinned model" "$out" '"id":"'
out="$(as_user "$IN bash -c \"curl -s -m 10 http://127.0.0.1:8080/v1/models | python3 -c 'import json,sys; print(len(json.load(sys.stdin)[\\\"data\\\"]))'\"")"
assert_contains "and exactly one of them"             "$out" "1"
out="$(as_user "$IN bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -X POST -d {} http://127.0.0.1:8080/v1/embeddings; echo'")"
assert_contains "a call the gateway does not serve is refused" "$out" "http=403"
# The request body is written where the sandbox can read it, instead of being
# quoted through ssh, a shell and podman exec, which is how the first version of
# this test ended up asserting its own mangled JSON.
as_user "cat > $H/workspace/probe.json" <<'JSON'
{"model":"gpt-4o-mini","messages":[{"role":"user","content":"Say: hi"}],"max_tokens":8}
JSON
out="$(as_user "$IN curl -s -m 180 -H content-type:application/json -d @/workspace/probe.json http://127.0.0.1:8080/v1/chat/completions | head -c 400")"
case "$out" in
  *'"model":"gpt-4o-mini"'*) fail "asking for another model gets the pinned one" "it answered as gpt-4o-mini" ;;
  *'"model"'*)               pass "asking for another model gets the pinned one" ;;
  *)                         skip "asking for another model: the model did not answer ($(printf '%s' "$out" | tail -1))" ;;
esac
out="$(as_user "$X journalctl --user -u torhaus-gateway -n 200 --no-pager -o cat | grep -o 'model_asked_for\":\"gpt-4o-mini' | head -1")"
assert_contains "and the audit log says what was asked for" "$out" "gpt-4o-mini"
out="$(as_user "$X ss -ltnp 2>/dev/null | grep -c torhaus-gateway")"
assert_contains "the gateway itself listens on no port at all" "$out" "0"

head1 "the harness can say things and listen, and nothing else"
tok="$(as_user "python3 -c 'import json;print(json.load(open(\"$H/state/harness.json\"))[\"token\"])'")"
out="$(as_user "$IN bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -H \"authorization: Bearer $tok\" http://127.0.0.1:8081/_matrix/client/v3/account/whoami; echo'")"
assert_contains "it may ask who it is"                 "$out" "http=200"
out="$(as_user "$IN bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -H \"authorization: Bearer $tok\" http://127.0.0.1:8081/_matrix/client/v3/joined_rooms; echo'")"
assert_contains "it may not list its rooms"            "$out" "http=403"
out="$(as_user "$IN bash -c 'curl -s -m 10 -o /dev/null -w http=%{http_code} -X PUT -H \"authorization: Bearer $tok\" -H content-type:application/json -d {\\\"msgtype\\\":\\\"m.text\\\",\\\"body\\\":\\\"x\\\"} http://127.0.0.1:8081/_matrix/client/v3/rooms/%21nosuch%3Atorhaus/send/m.room.message/t1; echo'")"
assert_contains "and it may not write in another room" "$out" "http=403"

holds() { as_user "python3 -c 'import json;h=json.load(open(\"$H/state/proxy.json\"))[\"held\"];print(sorted((v[\"state\"],v[\"rule\"]) for v in h.values() if v[\"state\"]==\"held\" and v[\"room_id\"]==\"$room_now\"))'"; }

# Decided 2026-12-30: the human who would decide about a held message reads it
# in the room anyway. Where nobody else reads, nothing is held.
head1 "in the room that only its reviewer reads, nothing is held"
firewall "" >/dev/null
out="$(as_user "$X podman exec -e TORHAUS_SAY_WAIT=2 torhaus-harness /home/agent/bin/torhaus-say 'For the reviewer the password is hunter1-demo'; echo exit=\$?")"
assert_contains "a line that looks like a credential arrives at once" "$out" "posted"
assert_missing  "and nothing waits for a decision" "$(holds)" "held"
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy -n 20 --no-pager -o cat | grep message_passed | tail -1")"
assert_contains "the log says that it was not checked" "$out" '"checked":"no"'

head1 "with the setting on, its words are checked there too"
firewall "check_human_rooms: true" >/dev/null
# Where the human's timeline stands now, before anything is sent: a reaction
# that arrives in between would otherwise be history by the time we look.
as_user "rm -f /home/$TEST_USER/.cache/torhaus-room-talk.json; timeout 60 python3 tests/helpers/room-talk.py --mark >/dev/null 2>&1" || true
# Sent with the very command the agent is given for talking while it works. The
# first version of that command built its URL with Python %-formatting, and a
# room id begins with "!" -> "%21", so every line the agent tried to say died in
# a traceback. Hence this test.
out="$(as_user "$IN bash -lc '/home/agent/bin/torhaus-say \"a line with nothing in it to hold\"'")"
assert_contains "the agent's own command gets a line out" "$out" "posted"
# Sending waits for what became of the message (decided 2026-12-17). A held
# line is not "posted": the command says so, after a wait cut short here.
out="$(as_user "$X podman exec -e TORHAUS_SAY_WAIT=2 torhaus-harness /home/agent/bin/torhaus-say 'For the database the password is hunter2-demo'; echo exit=\$?")"
assert_contains "a held line is reported as waiting for a human" "$out" "waiting for a human"
assert_missing  "and not as posted"                              "$out" "posted"
assert_contains "with an exit code of its own"                   "$out" "exit=3"
sleep 3
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy -n 50 --no-pager -o cat | grep message_held | tail -1")"
assert_contains "and the proxy holds it, because it looks like a credential" "$out" "secret-pattern"
# The human *is* shown it, marked: deciding is their job. What is held back is
# delivery to the other agents, which the demo rooms in 080 prove with two of
# them; here there is one, so the hold is asserted where it is recorded.
out="$(as_user "timeout 60 python3 tests/helpers/room-talk.py --watch 25 2>&1")"
assert_contains "the human is told there is something to decide" "$out" "reacted ⚠️"
out="$(holds)"
assert_contains "and it waits on the hold list for their decision" "$out" "'held', 'secret-pattern'"

# The admin view is where a human notices there is something to decide without
# having the room open. It reads every hold proxy in the installation, not only
# the demo one, or a message held here would wait unseen.
eval "$(as_user "grep -E '^PORT_ADMIN' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
CA="/home/$TEST_USER/.local/share/torhaus/ca"
out="$(as_user "curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem https://127.0.0.1:$PORT_ADMIN/admin/api/snapshot | python3 -c 'import sys,json;d=json.load(sys.stdin);print(d[\"counts\"][\"held\"], [e[\"text\"] for e in d[\"events\"]])'")"
assert_contains "and the admin view counts it too" "$out" "secret-pattern"

head1 "with the setting off again, what waited is released"
firewall "" >/dev/null
assert_missing  "nothing waits any more" "$(holds)" "held"
out="$(as_user "$X journalctl --user -u torhaus-harness-proxy -n 50 --no-pager -o cat | grep message_approved | tail -1")"
assert_contains "and the log says why" "$out" "only its reviewers read the room"

head1 "and with all that, it can work"
if as_user "curl -fsS -m 5 $TORHAUS_MODEL_BASE_URL/models >/dev/null"; then
  task="Write the single word torhaus into a file called hello.txt in your workspace, then answer with exactly: done"
  out="$(as_user "timeout 900 python3 tests/helpers/room-talk.py --mark --send '$task' --watch 600 --expect done --from '$(as_user "python3 -c 'import json;print(json.load(open(\"$H/state/harness.json\"))[\"user_id\"])'")' 2>&1 | tail -20")"
  assert_contains "the harness answered the human"     "$out" "expected text seen"
  out="$(as_user "cat $H/workspace/hello.txt 2>&1")"
  assert_contains "and did the work in its workspace"  "$out" "torhaus"
  out="$(as_user "$X journalctl --user -u torhaus-gateway -n 500 --no-pager -o cat | grep -c '\"event\":\"model_call\"'")"
  assert_more_than "every model call it made is in the audit log" "$out" 0
  out="$(as_user "$X journalctl --user -u torhaus-gateway -n 500 --no-pager -o cat | grep -o 'prompt_tokens\":\"[0-9]*' | tail -1")"
  assert_contains "with the token counts"              "$out" "prompt_tokens"
else
  skip "the end-to-end run needs a model at $TORHAUS_MODEL_BASE_URL"
fi
as_user "timeout 30 python3 tests/helpers/room-talk.py --logout >/dev/null 2>&1" || true

scenario_result
