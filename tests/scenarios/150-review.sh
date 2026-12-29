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
CURL="curl -sS --cacert $D/ca/ca.crt"
unit() { as_user "cat ~/.config/systemd/user/torhaus-$1.service 2>/dev/null"; }
apply() { as_user "$X ./install/torhaus config apply 2>&1"; }
api() { as_user "curl -sS --unix-socket $D/review/run/forgejo.sock -H \"Authorization: token \$(cat $D/git/forge-token)\" 'http://f/api/v1/repos/torhaus/self$1'"; }
status() { as_user "python3 -c 'import json,glob;fs=sorted(glob.glob(\"$D/git/pushes/*.json\"));d=json.load(open(fs[-1]));print(d[\"status\"],d.get(\"review_url\",\"\"),d.get(\"decided_by\",\"\"),d.get(\"error\",\"\"))'"; }
wait_status() { local i o; for i in $(seq 1 60); do o="$(status)"; case "$o" in *$1*) echo "$o"; return;; esac; sleep 2; done; echo "$o"; }

# Numbers start at 1: nothing of an earlier run.
as_user "rm -rf $D/review $D/git" >/dev/null

head1 "a repository in the settings brings the git gateway and the review server"
as_user "cp $C/torhaus.yaml ~/before-review.yaml; printf '\ngit:\n  remotes:\n    - name: self\n      url: https://github.com/borisbrodski/torhaus.git\n      fetch: true\n      push:\n        branches: [main]\n        paths: [notes/**]\n        hold: always\n' >> $C/torhaus.yaml" >/dev/null
out="$(apply)"
assert_contains "applied"                              "$out" "applied"
assert_contains "Forgejo runs"                         "$(as_user "$X systemctl --user is-active torhaus-review")" "active"
assert_contains "it cannot open a network connection"  "$(unit review)" "RestrictAddressFamilies=AF_UNIX"
assert_contains "its page is behind the door"          "$(as_user "$CURL -L $DOOR/git/")" "Torhaus review"
assert_contains "nothing is shown without a login"     "$(as_user "$CURL -o /dev/null -w '%{http_code} %{redirect_url}' $DOOR/git/torhaus/self")" "user/login"
assert_contains "the additions are served"             "$(as_user "$CURL $DOOR/git/assets/torhaus.js")" "waits for your review"

head1 "a push of the sandbox is a pull request"
as_user "podman exec -i torhaus-harness bash -s <<'IN'
set -e; cd /workspace; rm -rf self; git clone -q -b main https://github.com/borisbrodski/torhaus.git self; cd self
mkdir -p notes; printf 'one\ntwo\n' > notes/a.md; git add notes; git -c user.name=t -c user.email=t@x.invalid commit -qm 'A note'; git push -q origin main
IN" >/dev/null
out="$(wait_status /pulls/)"
assert_contains "it is held and shown"          "$out" "held /torhaus/self/pulls/1"
assert_contains "with its commit"               "$(api /pulls/1/commits)" "A note"
assert_contains "and the branch it is for"      "$(api /branches/main)" '"name":"main"'

head1 "the human's word there decides"
as_user "curl -sS -o /dev/null --unix-socket $D/review/run/forgejo.sock -u \"\$(cat $D/review/ui-user):\$(cat $D/review/ui-password)\" -H 'Content-Type: application/json' http://f/api/v1/repos/torhaus/self/pulls/1/reviews -d '{\"event\":\"REQUEST_CHANGES\",\"body\":\"Shorter.\"}'" >/dev/null
assert_contains "request changes refuses it"    "$(wait_status refused)" "refused /torhaus/self/pulls/1 boris"
as_user "podman exec -i torhaus-harness bash -s <<'IN'
set -e; cd /workspace/self; printf 'one\n' > notes/a.md; git -c user.name=t -c user.email=t@x.invalid commit -qam 'Shorter'; git push -q origin main
IN" >/dev/null
assert_contains "the next push is in the same place" "$(wait_status "held /")" "held /torhaus/self/pulls/1"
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
