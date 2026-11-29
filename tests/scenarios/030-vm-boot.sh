#!/usr/bin/env bash
# Boot the VM and ask it two questions: is the fence closed, and could an agent
# actually work in here?
. "$(dirname "$0")/../lib.sh"

head1 "booting the agent VM"
mem="$(awk '/^MemAvailable:/ {print int($2/1024)}' /proc/meminfo)"
say "  host memory available: ${mem} MB"

out="$(as_user "cd ~/torhaus && timeout 240 ./install/torhaus vm run --name test --mode check")"
printf '%s' "$out" >> "$TEST_LOG"

assert_contains "the kernel booted"                  "$out" "Run /sbin/init as init process"
assert_contains "init ran in check mode"             "$out" "mode=check"
assert_contains "the harness reports itself"         "$out" "Hermes Agent v0.19.0"

head1 "the fence"
assert_contains "no route to the host"               "$out" "the host's SSH"
assert_contains "the fence self-test passed"         "$out" "fence self-test: 6 ok, 0 failed"

head1 "can an agent work in there"
assert_contains "the agent self-check passed"        "$out" "TORHAUS-CHECK: ok"
assert_contains "git made a commit inside the VM"    "$out" "git can make a commit"
assert_contains "the workspace is writable"          "$out" "the workspace is writable"
assert_missing  "no credential was baked into the image" "$out" "found something that looks like a credential"

head1 "afterwards"
assert_contains "the guest powered itself off"       "$out" "reboot: Power down"
# -x, not -f: -f would match this very command line, which contains the word.
left="$(as_user "pgrep -u $TEST_USER -x firecracker | wc -l")"
if [ "${left:-1}" = "0" ]; then pass "no firecracker process is left behind"; else fail "no firecracker process is left behind" "$left still running"; fi
assert_file "the VM kept its own disk image" "/home/$TEST_USER/.local/share/torhaus/vms/test/rootfs.ext4"

scenario_result
