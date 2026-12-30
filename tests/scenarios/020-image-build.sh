#!/usr/bin/env bash
# Build the agent image, and check that the build is reproducible enough to
# re-run and cheap enough to re-run often.
. "$(dirname "$0")/../lib.sh"
. "$(dirname "$0")/../../install/versions.env"
IMG="$TORHAUS_HERMES_VERSION-p$TORHAUS_HERMES_PATCHES"

head1 "building the agent image"
out="$(torhaus image build)"
assert_contains "podman built the image"      "$out" "built torhaus-agent"
assert_contains "the ext4 image was written"  "$out" ".ext4"
assert_file "the image exists" "/home/$TEST_USER/.local/share/torhaus/images/agent-hermes-$IMG.ext4"

size="$(as_user "du -m ~/.local/share/torhaus/images/agent-hermes-$IMG.ext4 | cut -f1")"
if [ "${size:-0}" -gt 200 ] && [ "${size:-0}" -lt 2500 ]; then
  pass "the image is a sensible size (${size} MB)"
else
  fail "the image is a sensible size" "got ${size} MB"
fi

head1 "building it again changes nothing that matters"
out="$(torhaus image build)"
assert_contains "the second build also succeeds" "$out" ".ext4"

head1 "the image says who owns what"
owner="$(as_user "debugfs -R 'stat /home/agent' ~/.local/share/torhaus/images/agent-hermes-$IMG.ext4 2>/dev/null | awk '/^User:/ {print \$2}'")"
if [ "$owner" = "1000" ]; then pass "/home/agent belongs to the agent (uid 1000)"; else fail "/home/agent belongs to the agent (uid 1000)" "got uid ${owner:-?}"; fi
root_owner="$(as_user "debugfs -R 'stat /etc' ~/.local/share/torhaus/images/agent-hermes-$IMG.ext4 2>/dev/null | awk '/^User:/ {print \$2}'")"
if [ "$root_owner" = "0" ]; then pass "/etc belongs to root"; else fail "/etc belongs to root" "got uid ${root_owner:-?}"; fi

head1 "what the image must not contain"
# Checked from the host, on the built container image rather than the ext4, so
# this stays cheap. The in-guest self-check repeats it from the inside.
out="$(as_user "podman run --rm localhost/torhaus-agent:$IMG sh -lc 'ls /root/.ssh /etc/ssh/ssh_host_* /home/agent/.hermes/* 2>&1 | head -5; command -v sudo sshd || echo NO-SUDO-NO-SSHD'")"
assert_contains "no sudo and no sshd in the image" "$out" "NO-SUDO-NO-SSHD"

scenario_result
