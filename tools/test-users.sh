#!/usr/bin/env bash
# test-users.sh — work with the throw-away Linux users torhaus-t<n>, which are
# used to test several Torhaus installations side by side.
#
# Needs NO root. Everything is done over SSH as the test user itself, so the
# caller's SSH key must be in that user's ~/.ssh/authorized_keys.
# Creating and deleting the users is a manual admin step and not done here.
#
#   test-users.sh list                  show the test users
#   test-users.sh check [user|all]      login, groups, lingering, sub-uids, leftovers
#   test-users.sh reset [-y] <user|all> stop everything the user runs and wipe
#                                       its home back to /etc/skel
#
# reset keeps only ~/.ssh/authorized_keys and ~/.ssh/id_* .
set -euo pipefail

PREFIX="torhaus-t"
HOST=${HOST:-localhost}
SSH=(ssh -o BatchMode=yes -o ConnectTimeout=5 -o LogLevel=ERROR)

die() { echo "error: $*" >&2; exit 1; }
users() { getent passwd | cut -d: -f1 | grep -E "^${PREFIX}[0-9]+$" | sort -V || true; }
# Only ever act on torhaus-t<n>.
check_name() { [[ $1 =~ ^${PREFIX}[0-9]+$ ]] || die "refusing to touch '$1' (not ${PREFIX}<n>)"; }
targets() {
  if [[ ${1:-all} == all ]]; then users
  else check_name "$1"; id "$1" >/dev/null 2>&1 || die "no such user $1"; echo "$1"; fi
}
# Run a script (stdin) as the test user. The remote side re-checks who it is.
as_user() {
  local u=$1
  { printf 'case "$(id -un)" in %s[0-9]*) ;; *) echo "not a test user: $(id -un)" >&2; exit 99;; esac\n' "$PREFIX"
    cat; } | "${SSH[@]}" "$u@$HOST" bash -s
}

cmd_list() { users; }

cmd_check() {
  local u rc=0
  for u in $(targets "${1:-all}"); do
    echo "== $u"
    as_user "$u" <<'REMOTE' || { echo "  FAIL  no SSH login (key missing?)"; rc=1; }
ok()   { echo "  ok    $*"; }
warn() { echo "  WARN  $*"; }
ok "SSH login"
id -nG | tr ' ' '\n' | grep -qx kvm && ok "in group kvm" || warn "not in group kvm (Firecracker needs /dev/kvm)"
[ -r /dev/kvm ] && [ -w /dev/kvm ] && ok "/dev/kvm usable" || warn "/dev/kvm not usable"
id -nG | tr ' ' '\n' | grep -qx docker && warn "in group docker: that is root-equivalent, isolation tests are not valid" || ok "not in group docker"
[ "$(loginctl show-user "$USER" -p Linger --value 2>/dev/null)" = yes ] && ok "lingering on" || warn "lingering off (user services stop at logout)"
grep -q "^$USER:" /etc/subuid && grep -q "^$USER:" /etc/subgid && ok "sub-uids/gids set (rootless Podman)" || warn "no sub-uids/gids"
echo "  info  processes: $(ps -u "$USER" --no-headers | wc -l), home: $(du -sh "$HOME" 2>/dev/null | cut -f1), files outside home: $(find /tmp /var/tmp /dev/shm -xdev -user "$USER" 2>/dev/null | wc -l)"
REMOTE
  done
  return $rc
}

reset_one() {
  local u=$1
  echo "== reset $u"
  # 1. Remove autostarting user units, then kill every process of the user.
  #    The kill also ends this SSH session, so a failure here is expected.
  as_user "$u" <<'REMOTE' 2>/dev/null || true
systemctl --user list-units --type=service,timer,socket --state=running --no-legend --plain 2>/dev/null \
  | awk '{print $1}' | grep -E '^(torhaus|podman|container)' | xargs -r systemctl --user stop 2>/dev/null
rm -rf "$HOME/.config/systemd/user" "$HOME/.config/containers/systemd"
systemctl --user daemon-reload 2>/dev/null
kill -9 -1
REMOTE
  sleep 2
  # 2. Wipe home and temp files, restore the skeleton.
  as_user "$u" <<'REMOTE'
set -u
cd "$HOME" || exit 1
# Rootless Podman leaves files owned by sub-uids; only Podman can remove them.
if command -v podman >/dev/null && [ -d "$HOME/.local/share/containers" ]; then
  podman system reset -f >/dev/null 2>&1 || podman unshare rm -rf "$HOME/.local/share/containers" 2>/dev/null
fi
chmod -R u+rwX "$HOME" 2>/dev/null
find "$HOME" -mindepth 1 -maxdepth 1 ! -name .ssh -exec rm -rf {} +
find "$HOME/.ssh" -mindepth 1 ! -name authorized_keys ! -name 'id_*' -exec rm -rf {} + 2>/dev/null
find /tmp /var/tmp /dev/shm -xdev -depth -user "$USER" -delete 2>/dev/null
cp -a /etc/skel/. "$HOME"/
left=$(find "$HOME" -mindepth 1 -maxdepth 1 | wc -l)
echo "  home wiped, skeleton restored ($left entries)"
REMOTE
  # 3. Kill once more, so the user's service manager restarts on the clean home.
  as_user "$u" <<<'kill -9 -1' 2>/dev/null || true
  sleep 2
  as_user "$u" <<<'echo "  processes now: $(ps -u "$USER" --no-headers | wc -l)"'
}

cmd_reset() {
  local yes=0
  [[ ${1:-} == -y ]] && { yes=1; shift; }
  [[ -n ${1:-} ]] || die "usage: test-users.sh reset [-y] <user|all>"
  local list; list=$(targets "$1")
  [[ -n $list ]] || die "no test users found"
  if (( ! yes )); then
    echo "This stops all processes and deletes the home directory content of:"
    echo "$list" | sed 's/^/  /'
    read -r -p "Continue? [y/N] " a; [[ $a == y || $a == Y ]] || die "aborted"
  fi
  local u; for u in $list; do reset_one "$u"; done
}

case "${1:-}" in
  list)  cmd_list ;;
  check) cmd_check "${2:-all}" ;;
  reset) shift; cmd_reset "$@" ;;
  *) sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; exit 1 ;;
esac
