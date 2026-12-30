#!/usr/bin/env bash
# The review server: a held push is a pull request there, and what the human
# does with it is the decision.
#
# Asked for 2026-12-29: a commit graph, side-by-side changes, comments on lines.
. "$(dirname "$0")/../lib.sh"

X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
C="/home/$TEST_USER/.config/torhaus"
D="/home/$TEST_USER/.local/share/torhaus"
eval "$(as_user "grep -E '^PORT_EDGE_TLS' ~/.config/torhaus/ports.env | sed 's/ *#.*//'")"
DOOR="https://127.0.0.1:$PORT_EDGE_TLS"
CURL="curl -sS --cacert /home/$TEST_USER/.local/share/torhaus-ca/ca.crt"
unit() { as_user "cat ~/.config/systemd/user/torhaus-$1.service 2>/dev/null"; }
apply() { as_user "$X ./install/torhaus config apply 2>&1"; }
api() { as_user "curl -sS --unix-socket $D/review/run/forgejo.sock -H \"Authorization: token \$(cat $D/git/forge-token)\" 'http://f/api/v1/repos/torhaus/self$1'"; }
status() { as_user "python3 -c 'import json,glob;fs=sorted(glob.glob(\"$D/git/pushes/*.json\"));d=json.load(open(fs[-1]));print(d[\"status\"],d.get(\"review_url\",\"\"),d.get(\"decided_by\",\"\"),d.get(\"error\",\"\"))'"; }
wait_status() { local i o; for i in $(seq 1 60); do o="$(status)"; case "$o" in *$1*) echo "$o"; return;; esac; sleep 2; done; echo "$o"; }

# Numbers start at 1: nothing of an earlier run.
as_user "rm -rf $D/review $D/git" >/dev/null

head1 "a repository in the settings brings the git gateway and the review server"
as_user "cp $C/torhaus.yaml ~/before-review.yaml; printf '\ngit:\n  remotes:\n    - name: self\n      url: https://github.com/borisbrodski/torhaus.git\n      fetch: true\n      push:\n        branches: [main]\n        paths: [notes/**]\n        hold: always\n  review:\n    agent:\n      wait_minutes: 0\n' >> $C/torhaus.yaml" >/dev/null
out="$(apply)"
assert_contains "applied"                              "$out" "applied"
assert_contains "Forgejo runs"                         "$(as_user "$X systemctl --user is-active torhaus-review")" "active"
assert_contains "it cannot open a network connection"  "$(unit review)" "RestrictAddressFamilies=AF_UNIX"
assert_contains "its page is behind the door"          "$(as_user "$CURL -L $DOOR/git/")" "Torhaus review"
assert_contains "nothing is shown without a login"     "$(as_user "$CURL -o /dev/null -w '%{http_code} %{redirect_url}' $DOOR/git/torhaus/self")" "user/login"
assert_contains "the additions are served"             "$(as_user "$CURL $DOOR/git/assets/torhaus.js")" "waits for your review"

head1 "a push of the sandbox is a pull request"
for i in $(seq 1 90); do as_user "podman exec torhaus-harness test -s /home/agent/.gitconfig" >/dev/null 2>&1 && break; sleep 1; done
as_user "podman exec -i torhaus-harness bash -s <<'IN'
set -e; cd /workspace; rm -rf self; git clone -q -b main https://github.com/borisbrodski/torhaus.git self; cd self
mkdir -p notes; printf 'one\ntwo\n' > notes/a.md; git add notes; git -c user.name=t -c user.email=t@x.invalid commit -qm 'A note'; git push -q origin main
IN" >/dev/null
out="$(wait_status /pulls/)"
assert_contains "it is held and shown"          "$out" "held /torhaus/self/pulls/1"
assert_contains "with its commit"               "$(api /pulls/1/commits)" "A note"
assert_contains "and the branch it is for"      "$(api /branches/main)" '"name":"main"'

assert_contains "its pages may load nothing from outside" "$(as_user "$CURL -o /dev/null -D - $DOOR/git/user/login")" "default-src 'self'"

head1 "the humans have a room that tells them, and only that"
S="/home/$TEST_USER/torhaus-demo"
mx() { as_user "curl -sS --unix-socket $S/synapse/run/main.sock -H 'X-Forwarded-For: 127.0.0.1' -H \"Authorization: Bearer \$(python3 -c 'import json;print(json.load(open(\"$S/state/setup.json\"))[\"torhaus\"][\"token\"])')\" 'http://m/_matrix/client/v3$1'"; }
for i in $(seq 1 20); do [ -n "$(as_user "cat $D/git/review-room.json 2>/dev/null")" ] && break; sleep 1; done
ROOM="$(as_user "python3 -c 'import json,urllib.parse;print(urllib.parse.quote(json.load(open(\"$D/git/review-room.json\"))[\"room_id\"],safe=\"\"))'")"
sleep 2
said="$(mx "/rooms/$ROOM/messages?dir=b&limit=20")"
assert_contains "a push waits, with its commits" "$said" "Review #1 waits for you"
assert_contains "and the way there"              "$said" "/admin/api/reviews/open?at=/torhaus/self/pulls/1"
assert_contains "nobody but Torhaus writes there" "$(mx "/rooms/$ROOM/state/m.room.power_levels")" '"events_default":50'
members="$(mx "/rooms/$ROOM/joined_members")"
assert_contains "the human is in it"             "$members" "@boris:"
assert_missing  "no agent is"                    "$members" "@agent"

head1 "a comment reaches the agent, and the agent can answer"
hpost() { as_user "curl -sS -o /dev/null -w '%{http_code}' --unix-socket $D/review/run/forgejo.sock -u \"\$(cat $D/review/ui-user):\$(cat $D/review/ui-password)\" -H 'Content-Type: application/json' 'http://f/api/v1/repos/torhaus/self$1' -d '$2'"; }
hpost /issues/1/comments '{"body":"Why two lines? Answer in one sentence, change nothing."}' >/dev/null
HROOM="$(as_user "python3 -c 'import json,urllib.parse;print(urllib.parse.quote(json.load(open(\"/home/$TEST_USER/torhaus-harness/state/harness.json\"))[\"room_id\"],safe=\"\"))'")"
for i in $(seq 1 20); do said="$(mx "/rooms/$HROOM/messages?dir=b&limit=20")"; case "$said" in *"Why two lines"*) break;; esac; sleep 2; done
assert_contains "it is told in its room"         "$said" "It is still held; nothing is decided"
for i in $(seq 1 20); do heard="$(as_user "$X journalctl --user -u torhaus-harness --since '-5min' --no-pager -o cat | grep -A3 review_result")"; case "$heard" in *task_started*) break;; esac; sleep 2; done
assert_contains "the agent itself hears it, as a task" "$heard" "task_started"
assert_contains "the push stays held"            "$(status)" "held /torhaus/self/pulls/1"
R="podman exec torhaus-harness /home/agent/bin/torhaus-review"
for i in $(seq 1 20); do out="$(as_user "$R 2>&1")"; case "$out" in *self#1*) break;; esac; sleep 2; done
assert_contains "it has a command for reviews"   "$out" "self#1  push #1 for main: held"
assert_contains "which shows what was said"      "$(as_user "$R show 'self#1'")" "boris: Why two lines?"
assert_contains "and answers"                    "$(as_user "$R reply 'self#1' 'One line for each of two things.'")" "posted in self#1"
assert_contains "under a name of its own"        "$(api /issues/1/comments)" '"login":"torhaus-agent"'
assert_contains "a token in an answer is refused" "$(as_user "$R reply 'self#1' 'ghp_$(printf 'aB3dE6gH9%.0s' 1 2 3 4)' 2>&1")" "like a credential"
assert_contains "it cannot reach the server itself" "$(as_user "podman exec torhaus-harness curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:8084/api/v1/repos/torhaus/self 2>&1")" "404"
sleep 3
assert_contains "the humans hear the answer"     "$(mx "/rooms/$ROOM/messages?dir=b&limit=20")" "The agent wrote in review #1"

head1 "the human's word there decides"
as_user "curl -sS -o /dev/null --unix-socket $D/review/run/forgejo.sock -u \"\$(cat $D/review/ui-user):\$(cat $D/review/ui-password)\" -H 'Content-Type: application/json' http://f/api/v1/repos/torhaus/self/pulls/1/reviews -d '{\"event\":\"REQUEST_CHANGES\",\"body\":\"Shorter.\"}'" >/dev/null
assert_contains "request changes refuses it"    "$(wait_status refused)" "refused /torhaus/self/pulls/1 boris"
assert_contains "the refused commits can be fetched" "$(as_user "podman exec torhaus-harness bash -c 'cd /workspace/self && git fetch -q origin refs/pushes/1 && git log -1 --format=%s FETCH_HEAD'")" "A note"
as_user "podman exec -i torhaus-harness bash -s <<'IN'
set -e; cd /workspace/self; printf 'one\n' > notes/a.md; git -c user.name=t -c user.email=t@x.invalid commit -qam 'Shorter'; git push -q origin main
IN" >/dev/null
assert_contains "the next push is in the same place" "$(wait_status "held /")" "held /torhaus/self/pulls/1"
out="$(as_user "podman exec -i torhaus-harness bash -s <<'IN' 2>&1
set -e; cd /workspace/self; git fetch -q origin refs/upstream/main; git reset -q --soft FETCH_HEAD
git -c user.name=t -c user.email=t@x.invalid commit -qm 'One short note'; git push --force origin HEAD:main
IN")"
assert_contains "waiting commits can be combined"      "$out" "2 waiting commits are now 1"
assert_contains "the gateway says whether the files changed" "$out" "exactly the same"
assert_contains "the review shows the new version"     "$(sleep 4; wait_status "held /")" "held /torhaus/self/pulls/1"
for i in 1 2 3 4 5 6; do pr="$(api /pulls/1)"; case "$pr" in *"One short note"*) break;; esac; sleep 2; done
assert_contains "under the same number"                "$pr" '"title":"main: One short note"'
assert_contains "with one commit"                      "$(api /pulls/1/commits | python3 -c 'import json,sys;print(len(json.load(sys.stdin)),"commit")')" "1 commit"
out="$(as_user "podman exec torhaus-harness bash -c 'cd /workspace/self && git push --force origin HEAD~2:main' 2>&1")"
assert_contains "what is upstream is out of reach"     "$out" "Only commits that wait for review may be replaced"
# Right after a push the server looks for a moment whether it can be merged.
for i in 1 2 3 4 5 6; do code="$(as_user "curl -sS -o /dev/null -w '%{http_code}' --unix-socket $D/review/run/forgejo.sock -u \"\$(cat $D/review/ui-user):\$(cat $D/review/ui-password)\" -H 'Content-Type: application/json' http://f/api/v1/repos/torhaus/self/pulls/1/merge -d '{\"Do\":\"fast-forward-only\"}'")"; [ "$code" = 200 ] && break; sleep 2; done
assert_contains "a merge approves it; without a token it waits" "$(wait_status "approved ")" "no secret"

head1 "without the repository, both are gone"
as_user "cp ~/before-review.yaml $C/torhaus.yaml; rm -f ~/before-review.yaml; podman exec torhaus-harness rm -rf /workspace/self" >/dev/null
apply >/dev/null
assert_missing  "no git gateway"         "$(unit git)" "ExecStart"
assert_missing  "no review server"       "$(unit review)" "ExecStart"
assert_contains "the door is closed too" "$(as_user "$CURL -o /dev/null -w 'http=%{http_code}' $DOOR/git/")" "http=404"

scenario_result
