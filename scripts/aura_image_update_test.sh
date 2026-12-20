#!/usr/bin/env bash
#
# Drives deploy/aura-image-update.sh's payload sync against a stubbed docker. The payload an
# edge image carries must land on the appliance exactly where it differs, the installed copies
# of the updater and its units must follow it, and a payload that does not match its own
# manifest -- or an image that carries none -- must change nothing at all.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

calls="$fixture/calls.log"
: >"$calls"
image_payload="$fixture/image-payload"

# `docker cp <container>:<dir>/. <dst>` copies the directory's contents into dst; an image
# without that directory makes docker cp fail, which is what an image built before the
# payload stage existed does.
# shellcheck disable=SC2329 # called by the sourced updater, and redefined for the image cleanup below
docker() {
  echo "docker $*" >>"$calls"
  case "$1" in
    create) echo fake-container ;;
    cp)
      [[ -d "$image_payload" ]] || {
        echo "Error: Could not find the file /usr/share/aura/payload in container fake-container" >&2
        return 1
      }
      cp -R "$image_payload/." "$3"
      ;;
    rm) ;;
    *) fail "unexpected docker $*" ;;
  esac
}
# is-enabled answers "enabled" for the units ENABLED_UNITS names, as systemd would on this host.
systemctl() {
  echo "systemctl $*" >>"$calls"
  [[ "$1" != is-enabled ]] || { [[ " ${ENABLED_UNITS:-} " == *" $2 "* ]] && echo enabled || echo disabled; }
}

# shellcheck source=/dev/null
source "$repo_root/deploy/aura-image-update.sh"
declare -F sync_payload >/dev/null || fail "sync_payload undefined after sourcing the updater"
[[ ! -s "$calls" ]] || fail "sourcing the updater ran it: $(cat "$calls")"
echo "ok: the updater sources without running"
# main sources the health waits from the installed payload; the cases below that skip main
# need them too.
# shellcheck source=deploy/aura-health.sh
source "$repo_root/deploy/aura-health.sh"

# Exercise main's sidecar dispatch, not a source-text assertion. No Docker mutation is allowed.
(
  export INSTALL_DIR="$fixture/update-dispatch" AURA_IMAGE_UPDATE_LOCK="$fixture/update.lock"
  # main sources the appliance's defaults; on an appliance they name the real INSTALL_DIR, so
  # the test hands it a file of its own, and this one moves the lock.
  export AURA_DEFAULTS_FILE="$fixture/dispatch-defaults"
  printf 'AURA_IMAGE_UPDATE_LOCK=%s\n' "$fixture/lock-from-defaults" >"$AURA_DEFAULTS_FILE"
  mkdir -p "$INSTALL_DIR"
  touch "$INSTALL_DIR/compose.yaml"
  printf 'database state' >"$INSTALL_DIR/postgres-sentinel"
  printf 'projection state' >"$INSTALL_DIR/projection-sentinel"
  # main sources the consent functions from the installed payload; this one decides to apply
  # and records nothing, so the dispatch below is all that runs (aura_update_consent_test.sh
  # drives the real ones).
  mkdir -p "$INSTALL_DIR/deploy"
  cat >"$INSTALL_DIR/deploy/aura-update-consent.sh" <<'LIB'
update_dir() { printf '%s/update' "${INSTALL_DIR}"; }
ensure_update_channel() { mkdir -p "$(update_dir)"; }
decide_update() { return 0; }
load_status() { :; }
record_status() { :; }
on_apply_exit() { :; }
image_revision() { :; }
record_mcp_sidecars() { :; }
retire_pim() { :; }
rerun_if_asked_meanwhile() { :; }
LIB
  # aura_image_home_test.sh drives the real image-home functions.
  cat >"$INSTALL_DIR/deploy/aura-image-home.sh" <<'LIB'
fetch_image_homes() { echo fetched >>"$INSTALL_DIR/fetched"; }
move_image_registry() { :; }
LIB
  # aura_health_test.sh and the apply cases below drive the real waits.
  cat >"$INSTALL_DIR/deploy/aura-health.sh" <<'LIB'
wait_healthy() { :; }
wait_aura_ready() { echo "ready $1" >>"$INSTALL_DIR/readiness"; }
LIB
  container_image_id() { echo image-id; }
  image_id() { echo image-id; }
  pull_sidecar() { :; }
  pull_sandbox_images() { :; }
  sync_payload() { UPDATER_CHANGED=0; }
  relink_enabled_units() { :; }
  retire_env_keys() { :; }
  refresh_boxes_and_mounts() { :; }
  remove_superseded_images() { :; }
  update_sidecar() { echo "$1" >>"$fixture/updated-services"; }
  bash() { [[ "$1" == scripts/appliance_posture.sh ]] || fail 'unexpected bash'; }
  docker() {
    case "$*" in
      # A running stack: its memory MCP is up, so aura is replaced alone.
      'compose ps -q arcadedb-mcp') echo memory-id ;;
      'compose pull aura aura-migrate garage-bootstrap'|'compose up -d --pull missing aura'|'compose exec -T aura aura version'|'image prune --force') ;;
      'volume prune --force --filter label=com.docker.volume.anonymous') echo pruned >"$fixture/volume-prune" ;;
      *) fail "unexpected Docker mutation: $*" ;;
    esac
  }
  main
  [[ -e "$fixture/lock-from-defaults" ]] || fail "the updater did not read its defaults from AURA_DEFAULTS_FILE"
  [[ "$(cat "$INSTALL_DIR/readiness")" == 'ready 600' ]] ||
    fail "the apply did not wait for /readyz with the health timeout: $(cat "$INSTALL_DIR/readiness" 2>&1)"
  grep -qx aura-cloudflared "$fixture/updated-services" || fail 'cloudflared excluded from update'
  [[ -f "$INSTALL_DIR/fetched" ]] || fail "the tick did not fetch the image homes before deciding"
  # aura.service stops with `compose down`, which orphans every volume an image declares
  # without a compose name. Only anonymous ones may go: the named per-user box workspaces a
  # refresh detaches are recreated by aura and must survive, even on an engine whose bare
  # `volume prune` would still remove named volumes.
  [[ -f "$fixture/volume-prune" ]] || fail 'a finished apply left orphaned anonymous volumes behind'
  [[ "$(cat "$INSTALL_DIR/update/applied-image")" == image-id ]] || fail 'a finished apply did not record the image it applied'
  [[ "$(cat "$INSTALL_DIR/postgres-sentinel")" == 'database state' ]] || fail 'database state changed'
  [[ "$(cat "$INSTALL_DIR/projection-sentinel")" == 'projection state' ]] || fail 'projection state changed'
)

# A tick that fails never reaches the reclaim at the end of its apply, so superseded images are
# also reclaimed when a tick starts, before it pulls anything: on 2026-12-01 a failed apply left
# them on the lab VM, the next pulls filled its disk, and every later tick failed the same way.
# This tick only waits for an admin, and must still reclaim first.
(
  export INSTALL_DIR="$fixture/update-reclaim" AURA_IMAGE_UPDATE_LOCK="$fixture/reclaim.lock"
  export AURA_DEFAULTS_FILE="$fixture/reclaim-defaults"
  : >"$AURA_DEFAULTS_FILE"
  mkdir -p "$INSTALL_DIR/deploy"
  touch "$INSTALL_DIR/compose.yaml"
  cat >"$INSTALL_DIR/deploy/aura-update-consent.sh" <<'LIB'
update_dir() { printf '%s/update' "${INSTALL_DIR}"; }
ensure_update_channel() { mkdir -p "$(update_dir)"; }
decide_update() { return 1; }
rerun_if_asked_meanwhile() { :; }
LIB
  cat >"$INSTALL_DIR/deploy/aura-image-home.sh" <<'LIB'
fetch_image_homes() { :; }
LIB
  : >"$INSTALL_DIR/deploy/aura-health.sh"
  steps="$fixture/reclaim-steps"
  remove_superseded_images() { echo reclaim >>"$steps"; }
  pull_sidecar() { echo "pull $1" >>"$steps"; }
  pull_sandbox_images() { echo 'pull sandbox' >>"$steps"; }
  apply_update() { fail 'a tick waiting for an admin applied the update'; }
  docker() {
    case "$*" in
      'compose pull aura aura-migrate garage-bootstrap') echo 'pull aura' >>"$steps" ;;
      *) fail "unexpected Docker call before the decision: $*" ;;
    esac
  }
  main
  [[ "$(head -1 "$steps")" == reclaim ]] || fail "the tick pulled before reclaiming: $(tr '\n' ';' <"$steps")"
  [[ "$(grep -c '^pull' "$steps")" -gt 1 ]] || fail "the tick did not pull after reclaiming: $(tr '\n' ';' <"$steps")"
)
echo "ok: every tick reclaims superseded images before it pulls, even one that applies nothing"

# aura reports ready only once its memory MCP is mounted, and that sidecar starts after aura. On
# a stack that is down, aura alone never turned ready (lab VM, 2026-10-14: 600 s, then exit 1
# before the stack came up), so the apply brings the whole stack up with it. aura's Docker health
# is liveness, so the apply then polls /readyz itself, and fails when it never answers.
readyz_probe='exec aura curl -fsS --max-time 3 http://127.0.0.1:9080/readyz'
apply_case() { # <memory: running|stopped> <readyz: ready|never>
  local memory="$1" readyz="$2"
  (
    # shellcheck source=deploy/aura-update-consent.sh
    source "$repo_root/deploy/aura-update-consent.sh"
    INSTALL_DIR="$fixture/apply-$memory-$readyz"
    HEALTH_TIMEOUT_SECONDS=30
    mkdir -p "$INSTALL_DIR/update"
    cd "$INSTALL_DIR"
    sleep() { SECONDS=$((SECONDS + $1)); }
    record_status() { :; }
    on_apply_exit() { :; }
    update_dir() { printf '%s/update' "$INSTALL_DIR"; }
    image_revision() { :; }
    move_image_registry() { :; }
    sync_payload() { UPDATER_CHANGED=0; }
    relink_enabled_units() { echo relink >>steps; }
    retire_env_keys() { :; }
    ensure_edge_sidecar_env() { :; }
    bash() { [[ "$1" == scripts/appliance_posture.sh ]] || fail 'unexpected bash'; }
    record_mcp_sidecars() { :; }
    container_image_id() { echo image-id; }
    image_id() { echo image-id; }
    update_sidecar() { :; }
    refresh_boxes_and_mounts() { :; }
    remove_superseded_images() { :; }
    remove_orphan_volumes() { :; }
    wait_healthy() { echo "wait_healthy $1" >>steps; }
    docker() {
      case "$*" in
        'compose ps -q arcadedb-mcp') [[ "$memory" == stopped ]] || echo memory-id ;;
        'compose up -d --pull missing aura' | 'compose up -d --pull missing') echo "docker $*" >>steps ;;
        "$readyz_probe")
          echo "docker $*" >>steps
          [[ "$readyz" == ready ]] || { echo 'curl: (22) The requested URL returned error: 503' >&2 && return 22; }
          ;;
        'compose exec -T aura aura version' | 'image prune --force') echo "docker $*" >>steps ;;
        # The retired PIM's leftovers, its volume still in use: the apply says so and goes on.
        'container inspect aura-pim-mcp' | 'volume inspect aura_aura-pim-data') ;;
        'rm -f aura-pim-mcp') echo "docker $*" >>steps ;;
        'compose ps -q aura') echo aura-id ;;
        'inspect --format {{index .Config.Labels "com.docker.compose.project"}} aura-id') echo aura ;;
        'volume rm aura_aura-pim-data') echo "Error response from daemon: remove $3: volume is in use" >&2 && return 1 ;;
        *) fail "unexpected docker $*" ;;
      esac
    }
    if [[ "$memory" == running ]]; then want='docker compose up -d --pull missing aura'; else want='docker compose up -d --pull missing'; fi
    want="relink"$'\n'"$want"$'\n'"wait_healthy aura"$'\n'"docker $readyz_probe"
    if [[ "$readyz" == ready ]]; then
      apply_update >out
      [[ "$(head -4 steps)" == "$want" ]] || fail "with the memory MCP $memory, the apply ran: $(tr '\n' ';' <steps)"
      grep -qx 'docker image prune --force' steps || fail "an apply whose aura turned ready did not finish: $(tr '\n' ';' <steps)"
      grep -qx 'docker rm -f aura-pim-mcp' steps && grep -qx \
        'pim: volume aura_aura-pim-data kept: Error response from daemon: remove aura_aura-pim-data: volume is in use' out ||
        fail "the apply did not retire the PIM, or hid the volume docker kept: $(cat out)"
    else
      ! (apply_update >/dev/null 2>err) || fail "an apply went on although aura never answered /readyz"
      grep -q 'did not answer /readyz within 30s' err || fail "the failed apply did not name /readyz: $(cat err)"
      [[ "$(head -4 steps)" == "$want" && "$(grep -cx "docker $readyz_probe" steps)" == 7 ]] ||
        fail "an aura that never turned ready was polled as: $(tr '\n' ';' <steps)"
      ! grep -q 'aura version\|image prune' steps || fail "the apply went on past /readyz: $(tr '\n' ';' <steps)"
    fi
  )
}
for memory in running stopped; do
  apply_case "$memory" ready
done
apply_case running never
echo "ok: a stack that is down comes up whole, a running one has aura replaced alone, and both wait for /readyz"

# The PIM left the stack on 2026-12-20. An apply removes its container, then its data volume, named
# by the compose project aura runs in, each only when present: once on a machine that ran it, never
# on one that did not, and never again after. A volume docker refuses is named, and the next apply
# removes it.
(
  # shellcheck source=deploy/aura-update-consent.sh
  source "$repo_root/deploy/aura-update-consent.sh"
  mkdir -p "$fixture/pim" && cd "$fixture/pim"
  docker() {
    echo "docker $*" >>"$calls"
    case "$*" in
      'container inspect aura-pim-mcp') [[ -e container ]] ;;
      'rm -f aura-pim-mcp') rm container ;;
      'compose ps -q aura') echo aura-id ;;
      'inspect --format {{index .Config.Labels "com.docker.compose.project"}} aura-id') cat project ;;
      'volume inspect '*) [[ -e "volume-$3" ]] ;;
      'volume rm '*)
        [[ ! -e in-use ]] || { echo "Error response from daemon: remove $3: volume is in use - [c0ffee]" >&2 && return 1; }
        rm "volume-$3"
        ;;
      *) fail "unexpected docker $*" ;;
    esac
  }
  removed() { sed -n 's/^docker \(rm -f\|volume rm\) //p' "$calls" | tr '\n' ' '; }
  # pim_case <project> <leftover>...: a machine whose aura runs in compose project <project>, with
  # the files the stub reads (container, volume-<name>, in-use); retires the PIM once.
  pim_case() {
    rm -f container volume-* in-use
    echo "$1" >project
    shift
    (($# == 0)) || touch "$@"
    retire_again
  }
  retire_again() {
    : >"$calls"
    retire_pim >out
  }

  pim_case aura container volume-aura_aura-pim-data
  [[ "$(removed)" == 'aura-pim-mcp aura_aura-pim-data ' ]] || fail "a machine running the PIM removed: $(removed)"
  [[ "$(cat out)" == $'pim: container aura-pim-mcp removed.\npim: volume aura_aura-pim-data removed.' ]] ||
    fail "the PIM's removal was logged as: $(cat out)"
  retire_again
  [[ -z "$(removed)" && ! -s out ]] || fail "a second apply removed $(removed) and said: $(cat out)"

  pim_case aura
  [[ -z "$(removed)" && ! -s out ]] || fail "a machine that never ran the PIM removed $(removed) and said: $(cat out)"

  pim_case aura container
  [[ "$(removed)" == 'aura-pim-mcp ' ]] || fail "a PIM without its volume removed: $(removed)"

  pim_case aura volume-aura_aura-pim-data
  [[ "$(removed)" == 'aura_aura-pim-data ' ]] || fail "a volume the PIM left without its container removed: $(removed)"

  pim_case lab container volume-lab_aura-pim-data volume-aura_aura-pim-data
  [[ "$(removed)" == 'aura-pim-mcp lab_aura-pim-data ' && -e volume-aura_aura-pim-data ]] ||
    fail "in compose project lab the apply removed: $(removed)"

  pim_case aura volume-aura_aura-pim-data in-use
  [[ "$(cat out)" == 'pim: volume aura_aura-pim-data kept: Error response from daemon: remove aura_aura-pim-data: volume is in use - [c0ffee]' ]] ||
    fail "a volume docker refused was logged as: $(cat out)"
  [[ -e volume-aura_aura-pim-data ]] || fail "the stub lost a volume docker refused"
  rm in-use && retire_again
  [[ "$(removed)" == 'aura_aura-pim-data ' && ! -e volume-aura_aura-pim-data ]] ||
    fail "the next apply did not remove the volume docker had refused: $(removed)"
)
echo "ok: an apply removes the retired PIM's container and volume once, each only when present"

write() {
  mkdir -p "$(dirname "$1")"
  printf '%s' "$2" >"$1"
}
content() { cat "$1"; }
mode() { stat -c %a "$1"; }
seal() {
  local sums
  sums="$(cd "$image_payload" && find . -type f ! -name payload_manifest.txt | sed 's|^\./||' | LC_ALL=C sort |
    while read -r rel; do sha256sum "$rel"; done)"
  printf '%s\n' "$sums" >"$image_payload/payload_manifest.txt"
}
backups() { find "$INSTALL_DIR/backups" -mindepth 1 -maxdepth 1 -type d -name 'payload-*' 2>/dev/null | wc -l; }

INSTALL_DIR="$fixture/opt/aura"
UPDATER_BIN="$fixture/sbin/aura-image-update.sh"
SYSTEMD_DIR="$fixture/systemd"
export TMPDIR="$fixture/tmp"
mkdir -p "$TMPDIR"

write "$image_payload/compose.yaml" "compose v2"
write "$image_payload/deploy/aura-image-update.sh" "updater v2"
write "$image_payload/deploy/aura-image-update.timer" "timer v2"
write "$image_payload/deploy/aura-image-update.service" "update service v1"
write "$image_payload/deploy/aura.service" "service v1"
write "$image_payload/observability/tempo/tempo.yml" "tempo v1"
write "$image_payload/scripts/garage_bootstrap.sh" "bootstrap v1"
seal

write "$INSTALL_DIR/compose.yaml" "compose v1"
write "$INSTALL_DIR/deploy/aura-image-update.sh" "updater v1"
write "$INSTALL_DIR/deploy/aura-image-update.timer" "timer v2"
write "$INSTALL_DIR/deploy/aura-image-update.service" "update service v1"
write "$INSTALL_DIR/deploy/aura.service" "service v1"
write "$INSTALL_DIR/scripts/garage_bootstrap.sh" "bootstrap v1"
write "$UPDATER_BIN" "updater v1"
# The installed unit can lag the /opt/aura copy (a hand-copied payload never reached
# systemd); it is compared against the payload itself, not against its sibling.
write "$SYSTEMD_DIR/aura-image-update.timer" "timer v1"
write "$SYSTEMD_DIR/aura.service" "service v1"
# The stack was last brought up on an older payload; a changed file must invalidate that
# record so the whole stack is re-applied, even if this tick dies before doing it.
write "$INSTALL_DIR/$APPLIED_MANIFEST" "manifest of the payload before"

sync_payload ghcr.io/example/aura:edge >"$fixture/sync1.out"

[[ "$UPDATER_CHANGED" == 1 ]] || fail "a new updater did not report UPDATER_CHANGED"
cmp -s "$image_payload/payload_manifest.txt" "$INSTALL_DIR/payload_manifest.txt" || fail "the payload manifest was not installed beside it"
[[ ! -e "$INSTALL_DIR/$APPLIED_MANIFEST" ]] || fail "a changed payload left the stack recorded as up to date"
[[ "$(LC_ALL=C sort "$INSTALL_DIR/$PENDING_PAYLOAD" | tr '\n' ' ')" == "compose.yaml deploy/aura-image-update.sh observability/tempo/tempo.yml " ]] ||
  fail "the changed paths were not recorded for the apply: $(cat "$INSTALL_DIR/$PENDING_PAYLOAD")"
[[ "$(content "$INSTALL_DIR/compose.yaml")" == "compose v2" ]] || fail "compose.yaml was not replaced"
[[ "$(content "$INSTALL_DIR/observability/tempo/tempo.yml")" == "tempo v1" ]] || fail "a payload file new to this host was not created"
[[ "$(content "$INSTALL_DIR/deploy/aura-image-update.sh")" == "updater v2" ]] || fail "the /opt/aura updater copy was not replaced"
[[ "$(content "$UPDATER_BIN")" == "updater v2" ]] || fail "the installed updater was not replaced"
[[ "$(mode "$UPDATER_BIN")" == 755 ]] || fail "the installed updater is not executable: $(mode "$UPDATER_BIN")"
[[ "$(mode "$INSTALL_DIR/deploy/aura-image-update.sh")" == 755 ]] || fail "an installed script is not 0755"
[[ "$(mode "$INSTALL_DIR/compose.yaml")" == 644 ]] || fail "an installed config file is not 0644: sidecars read it as non-root"
[[ "$(content "$SYSTEMD_DIR/aura-image-update.timer")" == "timer v2" ]] || fail "a stale installed unit was not replaced"
[[ ! -e "$SYSTEMD_DIR/aura-image-update.service" ]] || fail "a unit this host never installed was created"
grep -qx 'systemctl daemon-reload' "$calls" || fail "a replaced unit was not followed by daemon-reload"
grep -q '^docker rm ' "$calls" || fail "the extraction container was left behind"
[[ "$(backups)" == 1 ]] || fail "expected one backup directory, found $(backups)"
backup="$(find "$INSTALL_DIR/backups" -mindepth 1 -maxdepth 1 -type d)"
[[ "$(content "$backup/compose.yaml")" == "compose v1" ]] || fail "the replaced compose.yaml was not backed up"
[[ "$(content "$backup/deploy/aura-image-update.sh")" == "updater v1" ]] || fail "the replaced updater was not backed up"
[[ ! -e "$backup/scripts/garage_bootstrap.sh" ]] || fail "an unchanged file was backed up"
[[ -z "$(ls -A "$TMPDIR")" ]] || fail "the extracted payload was left in $TMPDIR"
echo "ok: a differing payload is installed, backed up, and reaches the updater and its units"

: >"$calls"
cp "$INSTALL_DIR/payload_manifest.txt" "$INSTALL_DIR/$APPLIED_MANIFEST"
sync_payload ghcr.io/example/aura:edge >"$fixture/sync2.out"
[[ "$UPDATER_CHANGED" == 0 ]] || fail "an identical payload reported a new updater"
! grep -q 'updated' "$fixture/sync2.out" || fail "an identical payload rewrote files: $(cat "$fixture/sync2.out")"
! grep -q 'systemctl' "$calls" || fail "an identical payload reloaded systemd"
[[ "$(backups)" == 1 ]] || fail "an identical payload wrote a backup"
cmp -s "$INSTALL_DIR/payload_manifest.txt" "$INSTALL_DIR/$APPLIED_MANIFEST" || fail "an identical payload invalidated the applied record"
[[ "$(wc -l <"$INSTALL_DIR/$PENDING_PAYLOAD")" == 3 ]] || fail "an identical payload recorded changed paths: $(cat "$INSTALL_DIR/$PENDING_PAYLOAD")"
echo "ok: an identical payload changes nothing"

write "$image_payload/compose.yaml" "compose v3"
if sync_payload ghcr.io/example/aura:edge 2>"$fixture/corrupt.err"; then
  fail "a payload that does not match its own manifest was accepted"
fi
[[ "$(content "$INSTALL_DIR/compose.yaml")" == "compose v2" ]] || fail "a refused payload still replaced compose.yaml"
[[ "$(backups)" == 1 ]] || fail "a refused payload wrote a backup"
[[ -z "$(ls -A "$TMPDIR")" ]] || fail "a refused payload was left in $TMPDIR"
echo "ok: a payload that does not match its manifest is refused and installs nothing"

rm -rf "$image_payload"
: >"$calls"
if sync_payload ghcr.io/example/aura:edge 2>"$fixture/missing.err"; then
  fail "an image without a payload was accepted"
fi
grep -q '^docker rm ' "$calls" || fail "the extraction container was left behind after a failed copy"
[[ "$(content "$INSTALL_DIR/compose.yaml")" == "compose v2" ]] || fail "an image without a payload changed compose.yaml"
echo "ok: an image without a payload is refused, never half-applied"

: >"$calls"
sync_payload ""
[[ "$UPDATER_CHANGED" == 0 ]] || fail "no configured image reported a new updater"
[[ ! -s "$calls" ]] || fail "no configured image still called docker: $(cat "$calls")"
echo "ok: a host with no AURA_IMAGE skips the sync"

# Updates land many times a day on the edge channel, so backups must not pile up: only the
# payload the latest change replaced is kept, and nothing else under backups/ is touched.
mkdir -p "$INSTALL_DIR/backups/payload-20000101T000000Z" "$INSTALL_DIR/backups/restore-drill"
write "$image_payload/compose.yaml" "compose v4"
write "$image_payload/deploy/aura-image-update.sh" "updater v2"
write "$image_payload/deploy/aura-image-update.timer" "timer v2"
write "$image_payload/deploy/aura-image-update.service" "update service v1"
write "$image_payload/deploy/aura.service" "service v1"
write "$image_payload/observability/tempo/tempo.yml" "tempo v1"
write "$image_payload/scripts/garage_bootstrap.sh" "bootstrap v1"
seal
sleep 1 # a distinct backup stamp from the first sync's
sync_payload ghcr.io/example/aura:edge >/dev/null
[[ "$(backups)" == 1 ]] || fail "expected only the latest payload backup, found $(backups)"
[[ ! -e "$INSTALL_DIR/backups/payload-20000101T000000Z" ]] || fail "an older payload backup survived"
latest="$(find "$INSTALL_DIR/backups" -mindepth 1 -maxdepth 1 -type d -name 'payload-*')"
[[ "$(content "$latest/compose.yaml")" == "compose v2" ]] || fail "the kept backup is not the payload this change replaced"
[[ -d "$INSTALL_DIR/backups/restore-drill" ]] || fail "a backup that is not a payload backup was removed"
echo "ok: only the latest payload backup is kept"

# A payload that only ADDS files replaces nothing, so no backup is written -- and a host with
# no backups/ directory at all must still converge instead of failing the tick on it.
saved_install_dir="$INSTALL_DIR"
INSTALL_DIR="$fixture/fresh-host"
mkdir -p "$INSTALL_DIR"
sync_payload ghcr.io/example/aura:edge >/dev/null
[[ "$(content "$INSTALL_DIR/compose.yaml")" == "compose v4" ]] || fail "a host with no backups/ did not receive the payload"
[[ ! -d "$INSTALL_DIR/backups" ]] || fail "a payload that replaced nothing wrote a backup"
INSTALL_DIR="$saved_install_dir"
echo "ok: a payload that only adds files converges without a backups/ directory"

# aura.service gained WantedBy=docker.service (2026-10-15), and on an existing host the unit is
# copied by the updater it replaces, which never re-enables it. The links are what count: an
# enabled unit missing one is re-enabled, a linked one is left alone, and a frozen host's
# disabled timer stays disabled.
(
  SYSTEMD_DIR="$fixture/relink"
  write "$SYSTEMD_DIR/aura.service" $'[Install]\nWantedBy=multi-user.target docker.service\n'
  write "$SYSTEMD_DIR/aura-image-update.timer" $'[Install]\nWantedBy=timers.target\n'
  mkdir -p "$SYSTEMD_DIR/multi-user.target.wants"
  ln -s ../aura.service "$SYSTEMD_DIR/multi-user.target.wants/aura.service"
  ENABLED_UNITS="aura.service"
  : >"$calls"
  relink_enabled_units >/dev/null
  [[ "$(grep -c '^systemctl reenable' "$calls")" == 1 ]] && grep -qx 'systemctl reenable aura.service' "$calls" ||
    fail "an enabled unit missing its docker.service link was not re-enabled alone: $(cat "$calls")"
  mkdir -p "$SYSTEMD_DIR/docker.service.wants"
  ln -s ../aura.service "$SYSTEMD_DIR/docker.service.wants/aura.service"
  : >"$calls"
  relink_enabled_units >/dev/null
  ! grep -q '^systemctl reenable' "$calls" || fail "a unit holding every link it names was re-enabled: $(cat "$calls")"
)
echo "ok: an enabled unit missing a link its WantedBy= names is re-enabled, and only that one"

# Keys an earlier installer wrote that no compose file reads any more must leave .env on their
# own: left behind they look like settings an operator can change, and change nothing.
cat >"$INSTALL_DIR/.env" <<'ENV'
POSTGRES_PASSWORD=do-not-print-me
POSTGRES_IMAGE=postgres:18.4-alpine3.24
# POSTGRES_IMAGE used to pin the database here
AURA_EMBED_IMAGE=ghcr.io/ggml-org/llama.cpp:server-vulkan
AURA_EMBED_IMAGE_NOTE=a longer key that only starts like a retired one
AURA_EMBED_NGL=99
ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M
AURA_PIM_MCP_OAUTH_RESOURCE=http://127.0.0.1:8093
ARCADEDB_PASSWORD=do-not-print-me-either
ENV
chmod 600 "$INSTALL_DIR/.env"
retire_env_keys >"$fixture/retire1.out"
[[ "$(cat "$INSTALL_DIR/.env")" == "POSTGRES_PASSWORD=do-not-print-me
# POSTGRES_IMAGE used to pin the database here
AURA_EMBED_IMAGE_NOTE=a longer key that only starts like a retired one
AURA_EMBED_NGL=99
ARCADEDB_PASSWORD=do-not-print-me-either" ]] || fail "retiring keys left .env as: $(cat "$INSTALL_DIR/.env")"
[[ "$(mode "$INSTALL_DIR/.env")" == 600 ]] || fail "retiring keys widened .env to $(mode "$INSTALL_DIR/.env")"
[[ "$(cat "$fixture/retire1.out")" == "env: retired ARCADEDB_OPTS_MEMORY AURA_EMBED_IMAGE AURA_PIM_MCP_OAUTH_RESOURCE POSTGRES_IMAGE removed from .env." ]] ||
  fail "the retired keys were not named in the log: $(cat "$fixture/retire1.out")"
! grep -q 'do-not-print-me\|server-vulkan\|Xmx768M' "$fixture/retire1.out" || fail "retiring keys printed .env values"
retire_env_keys >"$fixture/retire2.out"
[[ ! -s "$fixture/retire2.out" ]] || fail "a clean .env still reported retirements: $(cat "$fixture/retire2.out")"
echo "ok: keys no compose file reads any more are removed from .env, and nothing else is"

# A home no file names, so a default written out by hand cannot pass.
(
  INSTALL_DIR="$fixture/cloudflared"
  IMAGE_HOME=registry.elsewhere/home
  mkdir -p "$INSTALL_DIR"
  printf 'AURA_IMAGE=registry.elsewhere/home/aura:edge\n' >"$INSTALL_DIR/.env"
  ensure_edge_sidecar_env >/dev/null
  for image in cloudflared crm; do
    grep -qx "AURA_${image^^}_IMAGE=registry.elsewhere/home/aura-${image}:edge" "$INSTALL_DIR/.env" &&
      grep -qx "AURA_${image^^}_PULL_POLICY=always" "$INSTALL_DIR/.env" ||
      fail "the ${image} default does not follow IMAGE_HOME: $(cat "$INSTALL_DIR/.env")"
  done
)
echo "ok: the cloudflared and crm defaults name IMAGE_HOME"

# A service reads a bind-mounted payload file only when it starts, and `compose up` does not
# recreate it for a changed file: the services mounting a changed path are restarted, a
# directory mount covers the files under it, and nothing else is touched.
readers="$fixture/readers"
mkdir -p "$readers"
docker() {
  echo "docker $*" >>"$calls"
  case "$*" in
    'compose ps -q') printf '%s\n' garage-id prometheus-id aura-id ;;
    'inspect --format '*)
      echo "garage $INSTALL_DIR/docker/garage/garage.toml"
      echo "prometheus $INSTALL_DIR/observability/prometheus/prometheus.yml $INSTALL_DIR/observability/prometheus/rules"
      echo "aura $INSTALL_DIR/update"
      ;;
    'compose restart --no-deps '*) ;;
    *) fail "unexpected docker $*" ;;
  esac
}
wait_healthy() { echo "$1" >>"$readers/healthy"; }
restarted() { sed -n 's/^docker compose restart --no-deps //p' "$calls"; }
readers_case() { # <pending path>... | none, for no record at all
  : >"$calls"
  rm -f "$readers/healthy" "$PENDING_PAYLOAD"
  [[ "$1" == none ]] || printf '%s\n' "$@" >"$PENDING_PAYLOAD"
  restart_payload_readers >"$readers/out"
}
(
  cd "$readers"
  INSTALL_DIR="$readers"
  printf '%s  %s\n' a compose.yaml b docker/garage/garage.toml c observability/prometheus/prometheus.yml >payload_manifest.txt

  readers_case docker/garage/garage.toml compose.yaml docker/garage/garage.toml
  [[ "$(restarted)" == garage ]] || fail "a changed garage.toml restarted: $(restarted)"
  [[ "$(cat "$readers/healthy")" == garage ]] || fail "the restarted service was not awaited"
  grep -q 'restarted garage, which mount' "$readers/out" || fail "the restart was not reported"

  readers_case observability/prometheus/rules/aura-alerts.yml
  [[ "$(restarted)" == prometheus ]] || fail "a file under a mounted directory restarted: $(restarted)"

  readers_case observability/prometheus/rules-old/aura-alerts.yml compose.yaml deploy/aura.service
  ! grep -q 'restart' "$calls" || fail "paths no service mounts restarted: $(restarted)"

  readers_case none
  [[ "$(restarted)" == "garage prometheus" ]] || fail "without a record, every payload reader was not restarted: $(restarted)"
)
echo "ok: services mounting a changed payload file are restarted, and only those"

# GHCR stalls one request now and then: on the lab VM, 2026-10-10, five pulls ended in
# "timeout awaiting response headers" while the requests around them took 0.3 s. A pull gets
# one more try before its image waits for the next tick.
(
  INSTALL_DIR="$fixture/stalls"
  mkdir -p "$INSTALL_DIR"
  printf '%s\n' AURA_SANDBOX_IMAGE=box:edge AURA_SANDBOX_EGRESS_IMAGE=egress:edge >"$INSTALL_DIR/.env"
  declare -A stalls_left
  docker() {
    echo "docker $*" >>"$calls"
    local ref="${*: -1}"
    case "$1 $2" in
      'pull -q' | 'compose pull')
        if ((${stalls_left[$ref]:-0} > 0)); then
          stalls_left[$ref]=$((stalls_left[$ref] - 1))
          echo "Error response from daemon: net/http: timeout awaiting response headers" >&2
          return 1
        fi
        ;;
      'compose ps') echo "$ref-id" ;;
      *) fail "unexpected docker $*" ;;
    esac
  }
  sleep() { echo "sleep $*" >>"$calls"; }
  pulls() { grep -c "^docker $1\$" "$calls" || true; }

  : >"$calls"
  stalls_left=([box:edge]=1)
  out="$(pull_sandbox_images 2>/dev/null)"
  [[ -z "$out" && "$(pulls 'pull -q box:edge')" == 2 && "$(pulls 'pull -q egress:edge')" == 1 ]] ||
    fail "a box pull that stalled once was not retried: $out $(cat "$calls")"
  grep -qx 'sleep 10' "$calls" || fail "the retry did not wait: $(cat "$calls")"

  : >"$calls"
  stalls_left=([box:edge]=2)
  out="$(pull_sandbox_images 2>/dev/null)"
  [[ "$out" == *'sandbox: pull failed'* && "$(pulls 'pull -q box:edge')" == 2 ]] ||
    fail "a box pull that stalled twice was not skipped after one retry: $out $(cat "$calls")"

  : >"$calls"
  stalls_left=([aura-ingest]=1)
  out="$(pull_sidecar aura-ingest)"
  [[ -z "$out" && "$(pulls 'compose pull aura-ingest')" == 2 ]] ||
    fail "a sidecar pull that stalled once was not retried: $out $(cat "$calls")"
)
echo "ok: a pull the registry stalls gets one more try before it waits for the next tick"
