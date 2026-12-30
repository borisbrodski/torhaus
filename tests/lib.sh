# Shared helpers for the Torhaus test scenarios.
#
# A scenario is a plain shell script that runs commands in a throw-away
# installation and makes assertions about what came back. Nothing here knows
# about a particular scenario, and no scenario talks to anything but its own
# test user.

set -uo pipefail

: "${TEST_USER:?lib.sh needs TEST_USER}"
: "${TEST_LOG:?lib.sh needs TEST_LOG}"
TEST_HOST="${TEST_HOST:-localhost}"
TEST_CHECKOUT="${TEST_CHECKOUT:-/home/$TEST_USER/torhaus}"

_t_pass=0
_t_fail=0

if [ -t 1 ]; then _G=$'\e[32m'; _R=$'\e[31m'; _Y=$'\e[33m'; _B=$'\e[1m'; _N=$'\e[0m'
else _G=""; _R=""; _Y=""; _B=""; _N=""; fi

log()  { printf '%s\n' "$*" | tee -a "$TEST_LOG" >/dev/null; }
say()  { printf '%s\n' "$*"; log "$*"; }
head1(){ printf '\n%s%s%s\n' "$_B" "$*" "$_N"; log ""; log "== $*"; }

pass() { _t_pass=$((_t_pass+1)); printf '  %sok%s   %s\n' "$_G" "$_N" "$1"; log "ok   $1"; }
fail() { _t_fail=$((_t_fail+1)); printf '  %sFAIL%s %s\n' "$_R" "$_N" "$1"; log "FAIL $1"; [ -n "${2:-}" ] && printf '       %s\n' "$2" && log "     $2"; }
skip() { printf '  %sskip%s %s\n' "$_Y" "$_N" "$1"; log "skip $1"; }

# Run a command inside the installation, as its own user. Everything a
# scenario does goes through here, so a scenario can never touch the host by
# accident.
as_user() {
  ssh -o BatchMode=yes -o ConnectTimeout=10 "$TEST_USER@$TEST_HOST" \
    "cd '$TEST_CHECKOUT' 2>/dev/null || cd ~; $*" 2>&1
}

torhaus() { as_user "./install/torhaus $*"; }

# Put the current source in front of the test user. The runner does this once
# before any scenario, and the wipe scenario repeats it after clearing the
# home, so a single scenario can always be run on its own.
deliver_source() {
  case "${TORHAUS_TEST_FROM:-worktree}" in
    worktree)
      rsync -a --delete --exclude .git --exclude 'poc/matrix-e2ee/target' \
        "$TORHAUS_TEST_REPO/" "$TEST_USER@$TEST_HOST:torhaus/" >/dev/null 2>&1 || return 1
      # The Rust parts are built where cargo is, which is not the test machine.
      # They travel as binaries, into the place the installer looks for them.
      local rel="$TORHAUS_TEST_REPO/poc/matrix-e2ee/target/release"
      if [ -x "$rel/torhaus-e2ee" ]; then
        ssh -o BatchMode=yes "$TEST_USER@$TEST_HOST" \
          'mkdir -p ~/torhaus/poc/matrix-e2ee/target/release' >/dev/null 2>&1
        rsync -a "$rel/torhaus-e2ee" "$rel/recovery" "$rel/readcheck" \
          "$TEST_USER@$TEST_HOST:torhaus/poc/matrix-e2ee/target/release/" >/dev/null 2>&1
      fi
      ;;
    git)
      ssh -o BatchMode=yes "$TEST_USER@$TEST_HOST" \
        'rm -rf ~/torhaus && git clone -q https://github.com/borisbrodski/torhaus.git ~/torhaus' >/dev/null 2>&1
      ;;
    *) return 1 ;;
  esac
}

# --- assertions ---------------------------------------------------------------

assert_ok() {       # description command...
  local what="$1"; shift
  local out rc
  out="$(as_user "$@")"; rc=$?
  if [ $rc -eq 0 ]; then pass "$what"; else fail "$what" "exit $rc: $(printf '%s' "$out" | tail -3 | tr '\n' ' ')"; fi
  printf '%s' "$out" >> "$TEST_LOG"
}

assert_fails() {    # description command...   (the command MUST fail)
  local what="$1"; shift
  local out rc
  out="$(as_user "$@")"; rc=$?
  if [ $rc -ne 0 ]; then pass "$what"; else fail "$what" "it succeeded, which it must not"; fi
  printf '%s' "$out" >> "$TEST_LOG"
}

assert_contains() { # description haystack needle
  local what="$1" hay="$2" needle="$3"
  case "$hay" in
    *"$needle"*) pass "$what" ;;
    *) fail "$what" "did not contain: $needle" ;;
  esac
}

assert_missing() {  # description haystack needle   (needle must NOT appear)
  local what="$1" hay="$2" needle="$3"
  case "$hay" in
    *"$needle"*) fail "$what" "found what must not be there: $needle" ;;
    *) pass "$what" ;;
  esac
}

# A count, not a string: assert_missing with "0" says nothing about "10", which
# is how three assertions in 090 managed to fail on a successful run.
assert_more_than() { # description count minimum
  local what="$1" got="$2" min="$3"
  case "$got" in ''|*[!0-9]*) fail "$what" "not a count: '$got'"; return ;; esac
  if [ "$got" -gt "$min" ]; then pass "$what"; else fail "$what" "$got is not more than $min"; fi
}

assert_file() {     # description path
  if as_user "test -e '$2'" >/dev/null; then pass "$1"; else fail "$1" "missing: $2"; fi
}

assert_no_file() {
  if as_user "test -e '$2'" >/dev/null; then fail "$1" "still there: $2"; else pass "$1"; fi
}

scenario_result() { [ "$_t_fail" -eq 0 ]; }
scenario_counts() { printf '%d %d' "$_t_pass" "$_t_fail"; }

# The firewall section of torhaus.yaml, replaced and applied. Waits until the
# harness sandbox is back: applying restarts it with the hold proxy.
firewall() { # firewall <yaml lines, or nothing>: what the firewall section says
  as_user "$X python3 - '$1' <<'PY'
import re,sys
p='/home/$TEST_USER/.config/torhaus/torhaus.yaml'; s=open(p).read()
s=re.sub(r'(?m)^firewall:\n(?:[ \t].*\n|\n)*', '', s).rstrip('\n')+'\n'
if sys.argv[1]: s+='\nfirewall:\n  '+sys.argv[1]+'\n'
open(p,'w').write(s)
PY
  ./install/torhaus config apply 2>&1 | tail -3; for i in \$(seq 60); do podman exec torhaus-harness test -x /home/agent/bin/torhaus-say 2>/dev/null && break; sleep 1; done; sleep 3"
}
