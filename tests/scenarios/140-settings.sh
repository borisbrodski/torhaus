#!/usr/bin/env bash
# torhaus.yaml is the installation: what it names exists, what it does not name
# does not, and applying it again changes nothing.
#
# Asked for 2026-12-29: models under `inference`, agents that refer to them and
# override what they need, and parts that appear and disappear with the file.
. "$(dirname "$0")/../lib.sh"

X="export XDG_RUNTIME_DIR=/run/user/\$(id -u);"
C="/home/$TEST_USER/.config/torhaus"
unit() { as_user "cat ~/.config/systemd/user/torhaus-$1.service 2>/dev/null"; }
active() { as_user "$X systemctl --user is-active torhaus-$1.service"; }
apply() { as_user "$X ./install/torhaus config apply 2>&1"; }

# What an earlier run of this scenario left behind.
as_user "rm -f $C/agent-prompt-research.md; python3 - <<'PY'
import re,os
p='$C/torhaus.yaml'; s=open(p).read()
open(p,'w').write(re.sub(r'\n    prompt: \|\n      You look things up\.', '', s))
PY" >/dev/null

head1 "an installation has its settings file from the start"
yaml="$(as_user "cat $C/torhaus.yaml")"
assert_contains "models have a section"       "$yaml" "inference:"
assert_contains "agents refer to them"        "$yaml" "agents:"
assert_contains "the constitution is in it"   "$yaml" "constitution: |"
assert_contains "and it has no problems"      "$(torhaus config check)" "no problems"

head1 "an old file is converted, and kept"
as_user "cp $C/torhaus.yaml ~/new-form.yaml; printf 'model:\n  name: general\n  temperature: 0.3\nfirewall:\n  reject_limit: 6\nvm:\n  memory_mb: 2048\n' > $C/torhaus.yaml" >/dev/null
out="$(apply)"
assert_contains "it says so"                  "$out" "converted"
assert_contains "the value is in force"       "$(unit gateway)" "-temperature 0.3"
assert_contains "the firewall's too"          "$(unit harness-proxy)" "-reject-limit 6"
assert_contains "the old file is kept"        "$(as_user "grep -l memory_mb $C/config-versions/*.yaml")" "torhaus-"
assert_contains "the constitution came along" "$(as_user "cat $C/torhaus.yaml")" "constitution: |"

head1 "each agent uses its model in its own way"
as_user "cp ~/new-form.yaml $C/torhaus.yaml; python3 - <<'PY'
import re
p='$C/torhaus.yaml'; s=open(p).read()
s=s.replace('  research:\n','  research:\n    model:\n      thinking_budget: 777\n    prompt: |\n      You look things up.\n    sandbox:\n      memory_gb: 3\n',1)
s+='\npackages:\n  enabled: true\nkeystore:\n  enabled: true\n'
open(p,'w').write(s)
PY" >/dev/null
out="$(apply)"
assert_contains "applied"                          "$out" "applied"
assert_contains "the research agent's own value"   "$(unit gateway)" "-for research.thinking-budget=777"
assert_missing  "the worker does not get it"       "$(unit gateway | sed 's/-for [^ ]*//g')" "777"
assert_contains "its sandbox has its own limit"    "$(unit research)" "--memory=3g"
assert_contains "its prompt is its own"            "$(as_user "cat $C/agent-prompt-research.md")" "You look things up."

head1 "what is switched on appears"
assert_contains "the package mirror runs"          "$(active packages)" "active"
assert_contains "the password store runs"          "$(active keystore)" "active"
assert_contains "the worker's sandbox reaches it"  "$(unit harness)" "-packages-socket"
assert_contains "the agents are back"              "$(sleep 5; active harness; active research)" "active"

assert_contains "the watchman has its own limits" "$(as_user "printf '\nwatchman:\n  memory_free_percent: 1.5\n' >> $C/torhaus.yaml" >/dev/null; apply >/dev/null; unit watch)" "-memory-free 1.5"

assert_contains "the agent says what it does as often as asked" "$(as_user "python3 - <<'PY'
p='$C/torhaus.yaml'; s=open(p).read()
open(p,'w').write(s.replace('  worker:\n','  worker:\n    progress_minutes: 7\n',1))
PY" >/dev/null; apply >/dev/null; unit harness)" "-progress 7m"

# 2026-12-31, for the MIG-Ace tester: a program more in the sandbox is a line in
# the file. Nothing in Torhaus knows it by name.
head1 "a program more in the sandbox is a line in the file"
packages() { as_user "python3 - <<'PY'
import re
p='$C/torhaus.yaml'; s=re.sub(r'      debian_packages: .*\n', '', open(p).read())
new='      debian_packages: [$1]\n' if '$1' else ''
s=s.replace('    sandbox:\n','    sandbox:\n'+new,1) if '    sandbox:\n' in s else s.replace('  worker:\n','  worker:\n    sandbox:\n      image: standard\n'+new,1)
open(p,'w').write(s)
PY" >/dev/null; apply; }
in_box() { as_user "$X podman exec torhaus-harness bash -c '$1' 2>&1"; }
out="$(packages pgbouncer)"
assert_contains "it is installed from Debian"      "$out" "pgbouncer 1."
sleep 5
assert_contains "the agent finds it on its PATH"   "$(in_box "PATH=/usr/local/bin:/usr/bin:/bin pgbouncer --version")" "PgBouncer 1."
assert_contains "and there is still no network"    "$(in_box "ls /sys/class/net | xargs")" "lo"
out="$(packages "pgbouncer, no-such-package")"
assert_contains "a name Debian does not have is named" "$out" "Debian has no package named no-such-package"
assert_contains "and the sandbox runs as before"   "$(active harness)$(in_box "pgbouncer --version")" "activePgBouncer"
out="$(packages "")"
assert_contains "without the line its image goes"  "$out" "removed the old image localhost/torhaus-agent-packages:"
sleep 5
assert_contains "and the program with it"          "$(in_box "command -v pgbouncer || echo gone")" "gone"

head1 "applying the same file again disturbs nothing"
before="$(as_user "$X systemctl --user show torhaus-harness torhaus-gateway torhaus-keystore torhaus-research -p MainPID --value")"
assert_contains "it says so" "$(apply)" "nothing changed"
after="$(as_user "$X systemctl --user show torhaus-harness torhaus-gateway torhaus-keystore torhaus-research -p MainPID --value")"
[ "$before" = "$after" ] && pass "no part restarted" || fail "no part restarted" "$before / $after"

head1 "a file with a problem changes nothing"
as_user "cp $C/torhaus.yaml ~/good.yaml; sed -i 's/^    inference: .*/    inference: nobody/' $C/torhaus.yaml" >/dev/null
out="$(apply)"
assert_contains "the line is named"     "$out" "torhaus.yaml line"
assert_contains "and the reason"        "$out" "nobody"
assert_contains "everything still runs" "$(active gateway)" "active"
as_user "cp ~/good.yaml $C/torhaus.yaml" >/dev/null

head1 "what is switched off disappears"
as_user "sed -i '/^packages:/,\$ s/enabled: true/enabled: false/' $C/torhaus.yaml" >/dev/null
apply >/dev/null
assert_missing "no package mirror"            "$(unit packages)" "ExecStart"
assert_missing "no password store"            "$(unit keystore)" "ExecStart"
assert_missing "the sandbox knows nothing"    "$(unit harness)" "-packages-socket"
as_user "cp ~/new-form.yaml $C/torhaus.yaml; rm -f ~/new-form.yaml ~/good.yaml" >/dev/null
assert_contains "and back to the first file"  "$(apply)" "applied"
assert_contains "the agents run"              "$(sleep 5; active harness; active research)" "active"

head1 "a new program is started, an unchanged one is left alone"
as_user "$X ./install/torhaus build" >/dev/null 2>&1
out="$(as_user "$X ./install/torhaus build 2>&1")"
assert_missing  "nothing changed, nothing restarts" "$out" "restarted"
sleep 1; as_user "cp ~/.local/share/torhaus/bin/torhaus-harness ~/x; printf x >> ~/x; mv ~/x ~/.local/share/torhaus/bin/torhaus-harness" >/dev/null
out="$(as_user "$X ./install/torhaus build 2>&1")"
assert_contains "a program inside a sandbox counts too" "$out" "restarted torhaus-harness: its program is new"

scenario_result
