#!/usr/bin/env bash
#
# Drives deploy/aura-health.sh's wait_aura_ready against a stubbed docker on a virtual clock.
# aura's Docker health is liveness, so the updater and the installer wait on /readyz with it: it
# reports ready only when the probe succeeds, takes a docker exec that fails while aura restarts
# for "not ready yet", and gives up at its timeout with a message that names /readyz.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

# shellcheck source=deploy/aura-health.sh
source "$repo_root/deploy/aura-health.sh"

probe='exec aura curl -fsS --max-time 3 http://127.0.0.1:9080/readyz'
attempts="$fixture/attempts"
# ANSWERS holds what each poll meets, in order; the last one repeats. The probe runs inside a
# command substitution, so its count lives in a file, not in a variable of this shell.
docker() {
  [[ "$*" == "$probe" ]] || fail "unexpected docker $*"
  echo poll >>"$attempts"
  local n
  n="$(wc -l <"$attempts")"
  ((n <= ${#ANSWERS[@]})) || n=${#ANSWERS[@]}
  case "${ANSWERS[$((n - 1))]}" in
    ready) echo '{"status":"ready"}' ;;
    503) echo 'curl: (22) The requested URL returned error: 503' >&2 && return 22 ;;
    restarting) echo 'Error response from daemon: Container aura is restarting, wait until the container is running' >&2 && return 1 ;;
    *) fail "unknown answer ${ANSWERS[$((n - 1))]}" ;;
  esac
}
# The wait reads its clock from SECONDS, so a sleep moves SECONDS forward. A case's elapsed time
# is the sum of its sleeps: SECONDS itself also follows the wall clock, and on a slow runner it
# crossed one more second than the wait slept (CI, 2026-12-17: 16 s for 15 s of sleeps).
sleep() {
  slept=$((slept + $1))
  SECONDS=$((SECONDS + $1))
}
polls() { wc -l <"$attempts"; }
# wait_case <timeout> <answer>...: runs the wait, leaving its status, output and elapsed time.
wait_case() {
  local timeout="$1"
  shift
  ANSWERS=("$@")
  : >"$attempts"
  SECONDS=0
  slept=0
  status=0
  wait_aura_ready "$timeout" >"$fixture/out" 2>"$fixture/err" || status=$?
  elapsed=$slept
}

wait_case 30 ready
((status == 0 && $(polls) == 1 && elapsed == 0)) || fail "a ready aura: status $status, $(polls) polls, ${elapsed}s"
grep -q '/readyz answered ready' "$fixture/out" || fail "the ready line is missing: $(cat "$fixture/out")"
echo "ok: a ready aura is reported at the first poll"

wait_case 600 restarting restarting 503 ready
((status == 0 && $(polls) == 4 && elapsed == 15)) || fail "aura ready after a restart: status $status, $(polls) polls, ${elapsed}s"
echo "ok: a docker exec that fails while aura restarts, and a 503, mean not ready yet"

wait_case 30 503
((status == 1)) || fail "a /readyz that never answers 2xx was reported ready"
((elapsed <= 31 && $(polls) == 7)) || fail "the wait for 30 s polled $(polls) times over ${elapsed}s"
grep -q 'did not answer /readyz within 30s: curl: (22) The requested URL returned error: 503' "$fixture/err" ||
  fail "the failure does not name /readyz and its last error: $(cat "$fixture/err")"
echo "ok: a /readyz that never answers fails the wait at its timeout, naming /readyz"

wait_case 12 restarting
((status == 1 && elapsed <= 13 && $(polls) == 4)) || fail "the wait for 12 s: status $status, $(polls) polls, ${elapsed}s"
echo "ok: the last poll falls on the deadline, never past it"

wait_case 0 ready
((status == 0 && $(polls) == 1)) || fail "a zero timeout did not poll once: status $status, $(polls) polls"
wait_case 0 503
((status == 1 && $(polls) == 1 && elapsed == 0)) || fail "a zero timeout: status $status, $(polls) polls, ${elapsed}s"
echo "ok: a zero timeout polls once"

for bad in '' 'abc' '-1' '5s' '1 2' '08' '00'; do
  wait_case "$bad" ready
  ((status == 1 && $(polls) == 0)) || fail "timeout '$bad': status $status, $(polls) polls"
  grep -q 'must be whole seconds' "$fixture/err" || fail "timeout '$bad' was not refused by name: $(cat "$fixture/err")"
done
echo "ok: a timeout that is not whole seconds is refused without polling"
