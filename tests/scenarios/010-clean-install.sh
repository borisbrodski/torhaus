#!/usr/bin/env bash
# Wipe the installation completely, put the source back, install from scratch.
. "$(dirname "$0")/../lib.sh"

head1 "clearing everything that belongs to $TEST_USER"

as_user 'systemctl --user stop "torhaus-*" 2>/dev/null; pkill -f firecracker 2>/dev/null; true' >/dev/null
as_user 'rm -rf ~/.local/share/torhaus ~/.config/torhaus ~/.cache/torhaus ~/torhaus' >/dev/null
if [ "${TORHAUS_TEST_KEEP_PODMAN:-0}" = 0 ]; then
  as_user 'podman system reset -f 2>&1 | tail -1' >/dev/null
fi
assert_no_file "the installation directory is gone"  "/home/$TEST_USER/.local/share/torhaus"
assert_no_file "the config is gone"                  "/home/$TEST_USER/.config/torhaus"
assert_no_file "the checkout is gone"                "/home/$TEST_USER/torhaus"

head1 "delivering the source ($TORHAUS_TEST_FROM)"
case "$TORHAUS_TEST_FROM" in
  worktree)
    rsync -a --delete --exclude .git --exclude 'poc/matrix-e2ee/target' \
      "$TORHAUS_TEST_REPO/" "$TEST_USER@$TEST_HOST:torhaus/" >/dev/null 2>&1 \
      && pass "working tree copied to the test user" \
      || fail "working tree copied to the test user"
    ;;
  git)
    assert_ok "cloned from github" "git clone -q https://github.com/borisbrodski/torhaus.git ~/torhaus && echo cloned"
    ;;
  *) fail "unknown source '$TORHAUS_TEST_FROM'" ;;
esac

head1 "the root part is not needed"
out="$(torhaus root-steps "$TEST_USER")"
assert_contains "the user exists"            "$out" "nothing to do"
assert_contains "it may use KVM"             "$out" "is in the group kvm"
assert_missing  "nothing is left to run as root" "$out" "sudo usermod"
# The strongest statement the suite can make about the installer: it cannot
# become root even if it wanted to.
# It prints sudo commands for a human to read; what it must never do is run
# one, so the check is for sudo at the start of a command, not in a string.
noroot="$(as_user "grep -nE '^[[:space:]]*(sudo|pkexec|doas)[[:space:]]|[;&|][[:space:]]*(sudo|pkexec|doas)[[:space:]]' install/torhaus || echo CLEAN")"
assert_contains "the installer never calls sudo" "$noroot" "CLEAN"

head1 "install"
out="$(torhaus install)"
assert_contains "firecracker was verified against its pinned hash" "$out" "verified firecracker"
assert_contains "the guest kernel was verified"                    "$out" "verified vmlinux"
assert_file "firecracker is in the user's own home" "/home/$TEST_USER/.local/share/torhaus/bin/firecracker"
assert_file "the guest kernel is there"             "/home/$TEST_USER/.local/share/torhaus/kernels/vmlinux-6.1.141"
assert_file "the config was written"                "/home/$TEST_USER/.config/torhaus/config.env"
assert_no_file "nothing was installed system-wide"  "/usr/local/lib/torhaus"

head1 "doctor"
out="$(torhaus doctor)"
assert_contains "doctor finds KVM usable"    "$out" "/dev/kvm is readable and writable"
assert_contains "doctor finds firecracker"   "$out" "firecracker Firecracker v1.18.0"
assert_contains "doctor says the host is ready" "$out" "ready"

scenario_result
