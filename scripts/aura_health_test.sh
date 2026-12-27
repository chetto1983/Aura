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

# A module that is off: Aura stops its container, which `unless-stopped` never does by itself.
(
  source "$repo_root/deploy/aura-image-update.sh"
  calls="$fixture/calls"
  # STATES holds the container's state at each `docker inspect` of it; the last one repeats.
  # `compose ps -q` lists it only while it runs, as Compose does.
  docker() {
    echo "$*" >>"$calls"
    local state
    state="$(head -1 "$fixture/states")"
    case "$*" in
      'compose ps -q crm') [[ "$state" != running* ]] || echo crm-id ;;
      'compose ps -aq crm') [[ "$state" == absent ]] || echo crm-id ;;
      'compose up --no-start '*) [[ -z "${REFUSES:-}" ]] ;;
      'compose ps crm' | 'compose pull crm' | 'compose up '*) ;;
      'inspect --format {{.State.Status}} {{.HostConfig.RestartPolicy.Name}} crm-id') echo "${state%%:*} ${POLICY}" ;;
      'inspect --format {{.State.Status}} crm-id') echo "${state%%:*}" ;;
      'inspect --format {{.Image}} crm-id') echo image ;;
      'inspect --format {{if .State.Health}}'*) echo "${state##*:}" ;;
      *) fail "unexpected docker $*" ;;
    esac
  }
  sleep() {
    SECONDS=$((SECONDS + $1))
    (($(wc -l <"$fixture/states") == 1)) || sed -i 1d "$fixture/states"
  }
  # sidecar_case <policy> <state>...: runs update_sidecar over those states.
  sidecar_case() {
    POLICY="$1" HEALTH_TIMEOUT_SECONDS=20 SECONDS=0
    shift
    printf '%s\n' "$@" >"$fixture/states"
    : >"$calls"
    status=0
    (update_sidecar crm) >"$fixture/out" 2>&1 || status=$?
  }

  sidecar_case unless-stopped exited
  ((status == 0)) && grep -qx 'compose up --no-start --no-deps --pull missing crm' "$calls" ||
    fail "a stopped module was not moved to its current image: $(cat "$calls")"
  ! grep -q 'compose up -d' "$calls" || fail "the updater started a module that is off"
  echo "ok: a stopped module gets its current image and is not started"

  REFUSES=1 sidecar_case unless-stopped exited
  ((status == 0)) || fail "a stopped module whose image is not here failed the apply: $(cat "$fixture/out")"
  echo "ok: a stopped module whose image cannot be had is left for the next apply"

  sidecar_case unless-stopped absent
  ((status == 0)) && ! grep -q 'compose up' "$calls" || fail "a service with no container was created: $(cat "$calls")"
  sidecar_case no exited
  ((status == 0)) && ! grep -q 'compose up' "$calls" || fail "a one-shot service was recreated: $(cat "$calls")"
  echo "ok: a service that is not here stays so"

  sidecar_case unless-stopped running:starting running:starting exited
  ((status == 0)) || fail "a module stopped while the updater waited for it failed the tick: $(cat "$fixture/out")"
  echo "ok: a module stopped during the wait ends the wait"

  sidecar_case unless-stopped running:unhealthy
  ((status == 1)) && grep -q 'did not become healthy' "$fixture/out" || fail "an unhealthy sidecar passed: $(cat "$fixture/out")"
  echo "ok: a sidecar that runs and never turns healthy still fails the tick"

  : >"$calls"
  echo exited >"$fixture/states"
  (POLICY=unless-stopped HEALTH_TIMEOUT_SECONDS=4 wait_healthy crm) >/dev/null 2>&1 && fail "aura itself stopped would pass for healthy"
  pull_sidecar crm
  grep -qx 'compose pull crm' "$calls" || fail "a stopped module's image was not downloaded"
  echo "ok: a stopped module's image is downloaded"
)
