#!/usr/bin/env bash
# Running the installer again must be boring: nothing re-downloaded, nothing
# overwritten that the user may have edited.
. "$(dirname "$0")/../lib.sh"

head1 "the config survives a second install"
as_user "printf '\n# a line the operator added\nTORHAUS_VM_VCPUS=3\n' >> ~/.config/torhaus/config.env" >/dev/null
out="$(torhaus install)"
assert_contains "the config was kept, not rewritten" "$out" "config kept"
keep="$(as_user "grep -c 'a line the operator added' ~/.config/torhaus/config.env")"
if [ "${keep:-0}" = "1" ]; then pass "the operator's own edit is still there"; else fail "the operator's own edit is still there"; fi

head1 "nothing is downloaded twice"
out="$(torhaus fetch)"
assert_contains "firecracker was recognised as current" "$out" "already at v1.18.0"
assert_contains "the kernel came from the cache"        "$out" "cached vmlinux-6.1.141"
assert_missing  "nothing was downloaded again"          "$out" "downloading firecracker"

head1 "update reports the pinned versions"
out="$(torhaus update)"
assert_contains "update names the pinned firecracker" "$out" "v1.18.0"
assert_contains "update sees the built image"         "$out" "image for hermes 0.19.0 exists"

head1 "a tampered download is refused"
as_user "printf 'rubbish' > ~/.cache/torhaus/downloads/firecracker-v1.18.0-aarch64.tgz; rm -f ~/.local/share/torhaus/bin/firecracker" >/dev/null
out="$(torhaus fetch)"
assert_contains "the bad cache entry was noticed" "$out" "wrong hash"
assert_contains "and replaced with a verified one" "$out" "verified firecracker"

scenario_result
