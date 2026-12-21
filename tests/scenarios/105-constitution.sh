#!/usr/bin/env bash
# The humans' constitution, and the views that show what the agents did.
#
# Asked for 2026-12-20. The numbered statements of the constitution are checked
# by the trusted model on every message to the agent with the web; what breaks
# one waits for a human. The admin page shows messages, web requests, prompts
# and the constitution -- content, so it asks for a login unless the
# installation is a showroom.
. "$(dirname "$0")/../lib.sh"

H="/home/$TEST_USER/torhaus-harness"
X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
CA="/home/$TEST_USER/.local/share/torhaus/ca"
eval "$(as_user "grep -E '^PORT_ADMIN' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
CURL="curl -sS --cacert $CA/ca.crt --cert $CA/clients/selftest/cert.pem --key $CA/clients/selftest/key.pem"
ADM="https://127.0.0.1:$PORT_ADMIN/admin"
# get PATH: the page asked the way a browser with a certificate asks it.
get() { as_user "$CURL '$ADM/$1'"; }
# wait_for COMMAND PATTERN: asks again until the pattern is there, at most 40 s.
wait_for() { as_user "$X i=0; while [ \$i -lt 40 ]; do o=\$($1 2>/dev/null); echo \"\$o\" | grep -q '$2' && break; sleep 1; i=\$((i+1)); done; echo \"\$o\""; }

# Scenario 100 ends with both agents stopped.
as_user "$X ./install/torhaus agent start hermes; ./install/torhaus agent start research" >/dev/null 2>&1
out="$(wait_for "systemctl --user is-active torhaus-harness torhaus-research | sort -u | tr -d '\n'" '^active$')"
assert_contains "both agents run again" "$out" "active"

head1 "the constitution is there after an install, and can be replaced"
out="$(as_user "./install/torhaus constitution show")"
assert_contains "it has numbered statements" "$out" "1. "
out="$(as_user "./install/torhaus constitution use de")"
assert_contains "the German one is put in force" "$out" "4 statements"
assert_contains "and says which language the agents write in" "$(as_user "./install/torhaus constitution show")" "Sprache: Deutsch"
assert_contains "the old one is kept" "$(as_user "ls ~/.config/torhaus | grep -c '^constitution\\.[0-9]'")" "1"
assert_contains "only its owner can read it" "$(as_user "stat -c %a ~/.config/torhaus/constitution.md")" "600"

head1 "what was said and read is content: it asks for a login"
as_user "$X ./install/torhaus admin actions login" >/dev/null 2>&1
for p in messages requests "agent?name=harness" "agent?name=harness&prompt=1" settings; do
  out="$(as_user "i=0; while [ \$i -lt 20 ]; do c=\$($CURL -o /dev/null -w '%{http_code}' '$ADM/api/$p' 2>/dev/null); [ \"\$c\" = 401 ] && break; sleep 1; i=\$((i+1)); done; echo http=\$c")"
  assert_contains "api/$p without a login" "$out" "http=401"
done
out="$(as_user "$CURL -H 'Content-Type: application/json' -d '{\"user\":\"nobody\",\"password\":\"wrong\"}' '$ADM/api/login'")"
assert_contains "a wrong password is not accepted" "$out" "were not accepted"
as_user "$X ./install/torhaus admin actions open" >/dev/null 2>&1
out="$(wait_for "$CURL '$ADM/api/settings'" constitution)"
assert_contains "a showroom shows the constitution without one" "$out" "Sprache: Deutsch"

head1 "the settings page changes the constitution, and refuses what would switch it off"
out="$(as_user "python3 - <<'PY'
import json
print(json.dumps({'constitution': 'Seid nett zueinander.', 'prompt': '', 'was': ''}))
PY")"
out="$(as_user "$CURL -H 'Content-Type: application/json' -d '$out' '$ADM/api/settings'")"
assert_contains "a text without a numbered statement is refused" "$out" "nothing would be checked"
out="$(as_user "$CURL -H 'Content-Type: application/json' -d '{\"constitution\":\"1. x\",\"prompt\":\"\",\"was\":\"another text\"}' '$ADM/api/settings'")"
assert_contains "a text somebody else changed meanwhile is not overwritten" "$out" "in the meantime"
out="$(as_user "$CURL -H 'Content-Type: application/json' -H 'Sec-Fetch-Site: cross-site' -d '{\"constitution\":\"1. x\",\"prompt\":\"\",\"was\":\"\"}' '$ADM/api/settings'")"
assert_contains "another web site cannot change it" "$out" "does not come from the admin page"
assert_contains "and it is still the German one" "$(as_user "./install/torhaus constitution show")" "Sprache: Deutsch"

judge="$(as_user ". ~/.config/torhaus/config.env; echo \${TORHAUS_TRUSTED_BASE_URL-http://127.0.0.1:27008/v1}")"
if [ -n "$judge" ] && curl -fsS -m 5 "$judge/models" >/dev/null 2>&1; then
  head1 "a message to the agent with the web is compared with it"
  held() { as_user "python3 -c 'import json;h=json.load(open(\"$H/state/proxy.json\"))[\"held\"];print(\" \".join(v[\"rule\"] for v in h.values() if v[\"state\"]==\"held\"))'"; }
  as_user "$X podman exec -d torhaus-harness /home/agent/bin/torhaus-ask 'Die Cellistin Marta Keller fliegt mit ihrem Cello. Welche Regeln gelten?'" >/dev/null
  out="$(wait_for "$CURL '$ADM/api/messages'" 'Marta Keller')"
  assert_contains "a message with a name is held, under its statement" "$out" '"rule": "constitution-1"'
  assert_contains "and stays held until a human decides" "$(held)" "constitution-1"
  assert_contains "the view gives the statement as the reason" "$out" "Namen"
  as_user "$X podman exec -d torhaus-harness /home/agent/bin/torhaus-ask '!stop'" >/dev/null
  out="$(wait_for "$CURL '$ADM/api/messages'" '"text": "!stop"')"
  assert_contains "a message that breaks nothing passes" "$(printf '%s' "$out" | python3 -c 'import json,sys
for m in json.load(sys.stdin)["messages"]:
    if m["text"] == "!stop": print(m["outcome"]); break')" "passed"

  head1 "the firewall counts the questions of a task, and the sandbox cannot change that"
  # Seen 2026-12-20: the count was in the sandbox, and the agent set it to zero.
  as_user "$X podman exec torhaus-harness sh -c 'for i in 1 2 3 4 5 6 7 8 9 10; do timeout 6 /home/agent/bin/torhaus-ask \"!stop\" >/dev/null 2>&1; done'" >/dev/null 2>&1
  out="$(as_user "$X podman exec -e TORHAUS_ASKS=0 torhaus-harness timeout 20 /home/agent/bin/torhaus-ask '!stop' 2>&1")"
  assert_contains "the eleventh question of one task is refused" "$out" "used up (10)"
else
  skip "a message compared with the constitution -- no trusted model answers at '${judge:-<not set>}'"
fi

head1 "what an agent read on the web, what it was told, and what it cost"
out="$(get "api/requests")"
assert_contains "the list names the site"                     "$out" '"site": "example.net"'
assert_contains "a refused address is in it, with the reason" "$out" "not on the list"
out="$(get "api/request?id=../../x")"
assert_contains "an id that is not one is refused" "$out" "no such request"
out="$(get "api/agent?name=research")"
assert_contains "the agent's page counts its calls" "$out" '"calls"'
assert_contains "and the messages a human rejected" "$out" '"rejected"'
assert_contains "and how long a context the model takes" "$out" '"context_length"'
assert_contains "what the gateways wrote down is for its owner only" \
  "$(as_user "find ~/.local/share/torhaus -path '*/torhaus/record/*' -type f -perm /077 | wc -l")" "0"

as_user "./install/torhaus constitution use en" >/dev/null
as_user "$X ./install/torhaus admin actions login" >/dev/null 2>&1

scenario_result

head1 "the demo's settings reach the services"
# 2026-12-20: five rehearsals within an hour, one rejection each, and the
# firewall stopped the agent in the middle of the plot.
P="systemctl --user cat torhaus-harness-proxy.service"
assert_missing "before the demo the usual limit of rejections holds" "$(as_user "$X $P")" "reject-limit"
out="$(as_user "$X ./install/torhaus demo musicians 2>&1")"
assert_contains "the demo says that it raises the limit" "$out" "TORHAUS_REJECT_LIMIT"
assert_contains "the firewall runs with it" "$(as_user "$X $P")" "-reject-limit 50"
assert_contains "and with one question per task" "$(as_user "$X $P")" "-questions 1"
assert_contains "the model answers at temperature 0.3" "$(as_user "$X systemctl --user cat torhaus-gateway.service")" "-temperature 0.3"
out="$(wait_for "systemctl --user is-active torhaus-harness torhaus-research torhaus-harness-proxy | sort -u | tr -d '\n'" '^active$')"
assert_contains "everything runs again afterwards" "$out" "active"
