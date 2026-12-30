#!/usr/bin/env bash
# Sourced by scripts/aura_update_crm_cutover_test.sh and scripts/aura_update_crm_restart_test.sh: an
# installation on which the updater's whole tick (deploy/aura-image-update.sh with
# deploy/aura-crm-cutover.sh) moves the CRM from Relaticle to the Go service, against a docker stub
# that keeps the machine in files. The shell the updater runs inside the Postgres container is run for
# real, on stand-ins for Postgres's own tools. Whatever starts a container of the new version while
# Relaticle's volume is there fails the test unless a whole copy is on the disk, and so does a
# Relaticle worker still running when the Go service starts.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

# Postgres's tools as the scripts call them. A whole dump ends in END. As the real one does
# (measured 2026-12-30), pg_restore --list reads a dump cut short without complaint.
mkdir "$fixture/bin"
cat >"$fixture/bin/psql" <<'STUB'
#!/bin/sh
for sql; do :; done
echo "psql $sql" >>"$MACHINE/calls"
[ ! -e "$MACHINE/sql-fails" ] || exit 2
[ ! -e "$MACHINE/sql-mute" ] || exit 0
case "$sql" in
  *pg_database*) if [ -d "$MACHINE/db" ]; then echo 1; else echo 0; fi ;;
  *'version = 2 AND NOT dirty'*) if [ -e "$MACHINE/go-served" ]; then echo new; else echo old; fi ;;
  *pg_tables*)
    if [ -e "$MACHINE/go-served" ] || [ -e "$MACHINE/drop-failed" ]; then echo served
    elif [ -n "$(ls "$MACHINE/db")" ]; then echo old; else echo empty; fi ;;
  *to_regclass*) t="${sql#*public.}" && t="${t%%\'*}" && [ ! -e "$MACHINE/db/$t" ] || echo "$t" ;;
  *'count(*) FROM public.'*) cat "$MACHINE/db/${sql##*public.}" ;;
  *) echo "unexpected sql $sql" >&2 && exit 3 ;;
esac
STUB
cat >"$fixture/bin/pg_dump" <<'STUB'
#!/bin/sh
echo "pg_dump $*" >>"$MACHINE/calls"
while [ "$1" != -f ]; do shift; done
printf 'DUMP of ' >"$2"
[ ! -e "$MACHINE/disk-full" ] || { echo 'pg_dump: error: could not write to output file: No space left on device' >&2 && exit 1; }
[ ! -e "$MACHINE/cut-short" ] || exit 0
echo "$(cat "$MACHINE/db/companies") companies END" >>"$2"
STUB
cat >"$fixture/bin/tar" <<'STUB'
#!/bin/sh
[ "$1" != -cf ] || [ ! -e "$MACHINE/files-unreadable" ] || { echo half >"$2" && echo 'tar: write error: No space left on device' >&2 && exit 1; }
exec /usr/bin/tar "$@"
STUB
cat >"$fixture/bin/pg_restore" <<'STUB'
#!/bin/sh
[ "$1" != --list ] || exit 0
grep -q 'END$' "$3" || { echo 'pg_restore: error: could not read from input file: end of file' >&2 && exit 1; }
STUB
printf '#!/bin/sh\n' >"$fixture/bin/sync"
chmod +x "$fixture"/bin/*

# shellcheck source=/dev/null
source "$repo_root/deploy/aura-image-update.sh"
export AURA_DEFAULTS_FILE="$fixture/defaults" AURA_IMAGE_UPDATE_HEALTH_TIMEOUT=30 AURA_SYSTEMD_DIR="$fixture"
: >"$AURA_DEFAULTS_FILE"

# Out of scope here: the updater's other tests drive these.
# shellcheck disable=SC2034 # read by the sourced apply_update
sync_payload() {
  UPDATER_CHANGED=0
  [[ ! -e restart-now ]] || { rm restart-now && restart_machine; }
}
relink_enabled_units() { :; }
ensure_edge_sidecar_env() { :; }
pull_sandbox_images() { :; }
stale_boxes() { :; }
restart_payload_readers() { :; }
refresh_boxes_and_mounts() { rm -f "${MCP_RECORD}"; }
sleep() { SECONDS=$((SECONDS + $1)); }
flock() { :; }
# env-full: the disk has no room for the copy of .env that sed makes.
sed() {
  [[ ! -e env-full || "$*" != "-i "*AURA_CRM_COPIED* ]] || { echo "sed: couldn't flush ./sedXXXXXX: No space left on device" >&2 && return 4; }
  command sed "$@"
}
bash() { [[ "$1" == scripts/appliance_posture.sh ]] || fail "unexpected bash $*"; }

# The machine, as files in $MACHINE: c-<name> is a container, "<state> <relaticle|go|other>";
# volume and files/ are Relaticle's; db/<table> holds a row count; images is the image store.
# A knob is an empty file: postgres-down, go-sick (its health check fails), die (the tick is
# killed at the first `up`), volume-in-use, docker-mute (docker does not answer), refuses (the Go
# service's check of the database says no), old-tag (the tag is still on Relaticle's image, its fetch
# having failed), restart-now (the machine restarts between the payload and the copy).
state() { cut -d' ' -f1 "c-$1" 2>/dev/null || true; }
kind() { cut -d' ' -f2 "c-$1"; }
image_of() { if [[ "$(kind "$1")" == relaticle ]]; then echo sha256:relaticle; else echo "sha256:$(kind "$1")"; fi; }
copy_is_whole() {
  grep -q 'END$' backups/crm-before-go.dump && [[ "$(grep -cE '^[a-z]+ [0-9]+$' backups/crm-before-go.counts)" == 6 ]] &&
    { [[ -z "$(ls -A files)" ]] || tar -tf backups/crm-before-go-files.tar | grep -q logo.png; }
}
starts_new_version() {
  [[ -z "$(ls db 2>/dev/null)" || (! -e volume && -e go-served) ]] || { copy_is_whole 2>/dev/null && { [[ -e go-served ]] || grep -qx checked backups/crm-before-go.counts; }; } ||
    fail "$* ran before the CRM was copied and the new service asked: $(tail backups/crm*)"
  [[ ! -e die ]] || { rm die && exit 9; }
}
start_crm() {
  [[ "$(state aura-crm-worker)$(state aura-crm-scheduler)" != *running* ]] || fail "the Go service started beside Relaticle's worker"
  go_starts
}
# As cmd/aura-crm does: on tables that go it ends at once unless told of the copy, and Docker starts it
# again and again. go-served says that it has dropped them.
go_starts() {
  if [[ ! -e go-served && -d db && -n "$(ls db)" ]] && ! grep -qx 'AURA_CRM_COPIED=1' .env; then
    echo "restarting go" >c-aura-crm
    return 0
  fi
  echo "running go" >c-aura-crm
  [[ ! -d db ]] || touch go-served
}
# The machine restarts: aura.service's `up -d` on the installed compose.yaml and the tag as fetched.
restart_machine() {
  go_starts
  sed -i 's/^exited relaticle/running relaticle/' c-aura-crm-worker c-aura-crm-scheduler
}
docker() {
  echo "docker $*" >>calls
  local name=''
  case "$*" in
    'compose config') printf 'name: lab\nservices: {}\n' ;;
    'compose config --services') printf '%s\n' postgres aura aura-crm caddy ;;
    'compose config --images') printf '%s\n' ghcr.io/chetto1983/aura:edge ghcr.io/chetto1983/aura-crm:edge ;;
    'compose pull aura-crm') [[ ! -e mended ]] || rm -f refuses ;;
    'compose --progress quiet run --rm --no-deps -T --pull missing aura-crm check')
      copy_is_whole || fail "the service was asked before the CRM was copied"
      [[ -e drop-failed ]] || ! grep -q AURA_CRM_COPIED .env || fail "the service was told of the copy before it said yes"
      [[ ! -e refuses ]] || { printf 'a line of compose\nthe CRM database is not the one this version knows: companies.name is missing\n' >&2 && return 1; }
      [[ ! -e half-answer ]] || { cat half-answer && return 0; }
      echo 'a line of compose' >&2
      cat goes 2>/dev/null || true
      echo checked
      ;;
    'compose pull '* | 'compose exec -T aura aura version' | 'exec aura curl '* | 'image prune --force' | 'volume prune '*) ;;
    'compose ps -q '* | 'compose ps -aq '*)
      name="$4"
      [[ "$(state "$name")" =~ ^(running|restarting)$ || ("$3" == -aq && -n "$(state "$name")") ]] || return 0
      echo "$name-id"
      ;;
    'compose up -d --no-deps --pull missing postgres') echo 'running other' >c-postgres ;;
    'compose up -d --pull missing aura') starts_new_version "$@" ;;
    'compose up -d --pull missing') starts_new_version "$@" && start_crm ;;
    'compose up -d --pull missing '*)
      starts_new_version "$@"
      [[ " $* " != *' aura-crm '* ]] || start_crm
      [[ " $* " == *' postgres aura caddy '* || " $* " == *' aura-crm '* ]] || fail "the stack came up without: $*"
      ;;
    'compose up --no-start --no-deps --pull missing aura-crm') starts_new_version "$@" && echo 'created go' >c-aura-crm ;;
    'compose up -d --no-deps --pull missing aura-crm') ;;
    'compose exec -T postgres sh -c '*)
      [[ "$(state postgres)" == running ]] || { echo 'service "postgres" is not running' >&2 && return 1; }
      in_container "${@:7}"
      ;;
    'run --rm --pull never --network none --volumes-from postgres-id -v lab_aura-crm-storage:/files:ro --entrypoint sh sha256:other -c '*)
      in_container "${@: -1}"
      ;;
    'inspect --format '*)
      name="${4%-id}"
      [[ -e "c-$name" ]] || { echo "Error: No such object: $4" >&2 && return 1; }
      case "$3" in
        '{{.Image}}') image_of "$name" ;;
        '{{.Config.Image}}') echo "ghcr.io/chetto1983/$name:edge" ;;
        '{{json .Config.Entrypoint}}') if [[ "$(kind "$name")" == go ]]; then echo '["/usr/local/bin/aura-crm"]'; else echo '["docker-php-serversideup-entrypoint"]'; fi ;;
        '{{.State.Status}}') state "$name" ;;
        '{{.State.Status}} {{.HostConfig.RestartPolicy.Name}}') echo "$(state "$name") unless-stopped" ;;
        '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}')
          if [[ -e go-sick && "$(kind "$name")" == go ]]; then echo unhealthy; else echo healthy; fi
          ;;
        *) fail "unexpected docker $*" ;;
      esac
      ;;
    'image inspect --format {{json .Config.Entrypoint}} ghcr.io/chetto1983/aura-crm:edge')
      if [[ -e old-tag ]]; then echo '["docker-php-serversideup-entrypoint"]'; else echo '["/usr/local/bin/aura-crm"]'; fi
      ;;
    'image inspect --format {{.Id}} '*) awk -v ref="$5" '($1 ":" $2) == ref { print $3; found = 1 } END { exit !found }' images ;;
    'image inspect --format '*) ;;
    'images --no-trunc --format {{.Repository}} {{.Tag}} {{.ID}}') cat images ;;
    'rmi '*)
      for name in aura-crm aura-crm-worker aura-crm-scheduler; do
        [[ ! -e "c-$name" || "$(image_of "$name")" != "$2" ]] || { echo "Error response from daemon: conflict: image is being used by container $name" >&2 && return 1; }
      done
      awk -v id="$2" '$3 != id' images >images.next && mv images.next images
      ;;
    'ps --format {{.Names}}') grep -l '^running' c-* | sed 's/^c-//' ;;
    'container inspect '*) [[ -e "c-$3" ]] ;;
    'stop '*) echo "exited $(kind "$2")" >"c-$2" ;;
    'rm -f '*) rm "c-$3" ;;
    'volume ls -q')
      [[ ! -e docker-mute ]] || { echo 'Cannot connect to the Docker daemon' >&2 && return 1; }
      printf '%s\n' other_aura-crm-storage lab_aura-postgres
      [[ ! -e volume ]] || echo lab_aura-crm-storage
      ;;
    'volume rm lab_aura-crm-storage')
      [[ ! -e c-aura-crm-worker && ! -e c-aura-crm-scheduler && ! -e volume-in-use ]] ||
        { echo 'Error response from daemon: remove lab_aura-crm-storage: volume is in use' >&2 && return 1; }
      rm volume
      ;;
    *) fail "unexpected docker $*" ;;
  esac
}
in_container() {
  local script="${1//\/backups/$MACHINE/backups}"
  shift
  PATH="$fixture/bin:$PATH" POSTGRES_USER=aura command sh -c "${script//\/files/$MACHINE/files}" "$@"
}

# machine <name>: Relaticle on, with rows in five tables of the six, a logo in its volume, two
# nightly dumps in the backup directory, and an update that came with a new payload.
machine() {
  export MACHINE="$fixture/$1"
  mkdir -p "$MACHINE"/{db,files,backups,deploy,update}
  cd "$MACHINE"
  export INSTALL_DIR="$MACHINE" AURA_IMAGE_UPDATE_LOCK="$MACHINE/lock" AURA_IMAGE_UPDATE_BIN="$MACHINE/updater"
  cp "$repo_root/deploy/aura-image-home.sh" "$repo_root/deploy/aura-health.sh" "$repo_root/deploy/aura-crm-cutover.sh" deploy/
  # Whether something is pending is aura_update_consent_test.sh's; a request is what applies it.
  {
    cat "$repo_root/deploy/aura-update-consent.sh"
    echo 'update_pending() { [[ -e pending ]]; }; image_built() { echo 0; }; retire_pim() { :; }; retire_searxng() { :; }'
  } >deploy/aura-update-consent.sh
  touch compose.yaml volume calls
  printf '%s\n' AURA_IMAGE=ghcr.io/chetto1983/aura:edge AURA_CRM_IMAGE=ghcr.io/chetto1983/aura-crm:edge AURA_CRM_PULL_POLICY=always >.env
  echo sum compose.yaml >payload_manifest.txt
  echo sha256:other >update/applied-image
  local name
  for name in aura postgres; do echo 'running other' >"c-$name"; done
  for name in aura-crm aura-crm-worker aura-crm-scheduler; do echo 'running relaticle' >"c-$name"; done
  echo 12 >db/companies && echo 30 >db/people && echo 7 >db/opportunities && echo 0 >db/tasks && echo 4 >db/users
  echo logo >files/logo.png
  echo nightly | tee backups/aura_crm-20261229T023000Z.dump >backups/postgres-20261229T023000Z.dump
  printf '%s\n' 'ghcr.io/chetto1983/aura edge sha256:other' 'ghcr.io/chetto1983/aura-crm edge sha256:go' \
    'ghcr.io/chetto1983/aura-crm <none> sha256:relaticle' >images
}
module_off() { for name in aura-crm aura-crm-worker aura-crm-scheduler; do echo 'exited relaticle' >"c-$name"; done; }
# As a cron tick: errexit has to hold inside it, which no `if` or `||` around it allows.
tick() {
  : >calls
  set +e
  (
    set -e
    main
  ) >out 2>&1
  status=$?
  set -e
}
apply() {
  touch pending
  printf 'id=%s\naction=apply\nuntil=0\nby=\n' "$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')" >update/request
  tick
  [[ "$status" != 0 ]] || rm pending
}
applies() { apply && [[ "$status" == 0 ]] || fail "$1: the update stopped: $(cat out)"; }
stops() { apply && [[ "$status" != 0 ]] || fail "$1: the update went on: $(cat out)"; }
idle_tick() { tick && [[ "$status" == 0 ]] || fail "$1: an idle tick failed: $(cat out)"; }
cockpit() { sed -n "s/^$1=//p" update/status; }
copy_files() { ls backups | grep -v '^postgres-\|^aura_crm-' | tr '\n' ' '; }
whole='crm-before-go-files.tar crm-before-go.counts crm-before-go.dump '
nightly_dumps_stay() { [[ "$(cat backups/aura_crm-20261229T023000Z.dump backups/postgres-20261229T023000Z.dump)" == $'nightly\nnightly' ]] || fail "$1: a nightly dump was touched"; }
expect_copy() { [[ "$(copy_files)" == "$2" ]] || fail "$1: the backup directory holds '$(copy_files)', want '$2': $(cat out)"; nightly_dumps_stay "$1"; }
relaticle_is_gone() {
  [[ ! -e c-aura-crm-worker && ! -e c-aura-crm-scheduler && ! -e volume ]] || fail "$1: left behind: $(ls c-* volume 2>/dev/null): $(cat out)"
  ! grep -q relaticle images || fail "$1: Relaticle's image stays: $(cat out)"
  grep -q 'aura-crm edge sha256:go' images || fail "$1: the Go service's image went too"
}
relaticle_is_whole() {
  [[ "$(cat c-aura-crm c-aura-crm-worker c-aura-crm-scheduler | sort -u)" == "$2 relaticle" && -e volume ]] && grep -q relaticle images ||
    fail "$1: Relaticle was touched: $(tail c-*)"
}
expect_cockpit() {
  [[ "$(cockpit state)" == "$2" ]] || fail "$1: the cockpit reads $(cockpit state), want $2"
  if [[ -z "$3" ]]; then [[ -z "$(cockpit error)" ]]; else [[ "$(cockpit error)" == *"$3"* ]]; fi ||
    fail "$1: the cockpit is told '$(cockpit error)', want '$3'"
}
dumps_taken() { grep -c '^pg_dump' calls || true; }
