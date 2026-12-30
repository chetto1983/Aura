#!/usr/bin/env bash
#
# Drives the updater's whole tick (deploy/aura-image-update.sh with deploy/aura-crm-cutover.sh)
# over the CRM's move from Relaticle to the Go service, against a docker stub that keeps the
# machine in files. The shell the updater runs inside the Postgres container is run for real, on
# stand-ins for Postgres's own tools. Whatever starts a container of the new version while
# Relaticle's volume is there fails the test unless a whole copy is on the disk, and so does a
# Relaticle worker still running when the Go service starts.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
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

(
  machine on
  applies "the CRM on"
  [[ "$(cat c-aura-crm)" == 'running go' ]] || fail "the Go service does not run: $(cat c-aura-crm)"
  relaticle_is_gone "the CRM on"
  expect_copy "healthy and the counts hold" ''
  expect_cockpit "the CRM on" current ''
  idle_tick "after the cutover"
  [[ "$(dumps_taken)" == 0 ]] || fail "a tick after the cutover copied again"
  applies "the next update"
  [[ "$(dumps_taken)" == 0 && "$(cat c-aura-crm)" == 'running go' ]] || fail "the update after the cutover copied again: $(cat calls)"
  expect_cockpit "the next update" current ''
)
echo "ok: the CRM is copied, swapped, checked, and Relaticle and the copy leave in the same tick"

# A copy that fails stops the update before anything starts, however it fails.
for how in disk-full cut-short sql-fails sql-mute files-unreadable; do
  (
    machine "copy-$how"
    touch "$how"
    stops "$how"
    ! grep -q '^docker compose up' calls || fail "$how: something started: $(grep 'compose up' calls)"
    relaticle_is_whole "$how" running
    [[ "$(copy_files)" != *dump* && "$(copy_files)" != *partial* && "$(copy_files)" != *counts* ]] || fail "$how: a half copy stays: $(copy_files)"
    nightly_dumps_stay "$how"
    expect_cockpit "$how" failed "non è riuscita la copia dei suoi dati che si fa prima. Continua a funzionare come prima"
    ! grep -q AURA_CRM_COPIED .env || fail "$how: the Go service was told of a copy that is not there"
    idle_tick "$how, in the day"
    relaticle_is_whole "$how, in the day" running
    expect_cockpit "$how, in the day" pending "non è riuscita la copia"
  )
done
(
  machine docker-mute
  touch docker-mute
  stops "docker does not answer"
  ! grep -q '^docker compose up' calls || fail "with no answer from docker something started"
  relaticle_is_whole "docker does not answer" running
)
(
  machine second-night
  touch disk-full
  stops "the first night"
  rm disk-full
  applies "the second night"
  relaticle_is_gone "the second night"
  expect_copy "the second night" ''
)
echo "ok: a copy that fails stops the update, leaves no half of itself, and the cockpit says why"

# The service would not start on this database: Relaticle goes on, whole, until a night brings an
# image that takes it. That image is fetched by the tick itself, before the question.
(
  machine refused-database
  touch refuses
  stops "a database the service refuses"
  ! grep -q '^docker compose up\|^docker stop\|^docker rm -f\|^docker volume rm' calls || fail "after a refusal the tick ran: $(cat calls)"
  relaticle_is_whole "a database the service refuses" running
  expect_copy "a database the service refuses" "$whole"
  expect_cockpit "a database the service refuses" failed 'il nuovo non può usare i dati di questa installazione'
  [[ "$(cockpit error)" == *'Motivo: the CRM database is not the one this version knows: companies.name is missing. Continua a funzionare come prima, e si riprova la prossima notte.' ]] ||
    fail "the reason the cockpit shows is: $(cockpit error)"
  idle_tick "the day after a refusal"
  relaticle_is_whole "the day after a refusal" running
  expect_copy "the day after a refusal" "$whole"
  expect_cockpit "the day after a refusal" pending 'companies.name is missing'
  stops "the same image, the next night"
  relaticle_is_whole "the same image, the next night" running
  touch mended
  applies "a mended image"
  relaticle_is_gone "a mended image"
  expect_copy "a mended image" ''
  expect_cockpit "a mended image" current ''
)
# The fetch of the night failed, so the tag is on Relaticle's image: the data has nothing to do with it.
(
  machine old-tag
  touch old-tag
  stops "the new image is not here"
  ! grep -q 'aura-crm check' calls || fail "Relaticle's image was asked about the database"
  relaticle_is_whole "the new image is not here" running
  expect_cockpit "the new image is not here" failed 'il nuovo non è ancora scaricato. Continua a funzionare come prima'
)
# An image that takes the word for nothing, or whose answer is cut short, has not said yes.
for answer in '' 'goes favorites 1'; do
  (
    machine "no-answer-${#answer}"
    echo "$answer" >half-answer
    stops "an image that answers '$answer'"
    relaticle_is_whole "an image that answers '$answer'" running
  )
done
echo "ok: a database the service refuses replaces nothing, says why, and the next image is asked again"

(
  machine dies-before-swap
  touch die
  stops "killed between copy and swap"
  expect_copy "killed between copy and swap" "$whole"
  idle_tick "waiting after the kill"
  expect_copy "waiting after the kill" "$whole"
  touch disk-full
  applies "the tick after the kill"
  [[ "$(dumps_taken)" == 0 ]] || fail "a good copy was taken again: $(cat calls)"
  relaticle_is_gone "the tick after the kill"
)
# Relaticle worked all day on last night's copy: what it wrote since is copied too.
(
  machine old-copy
  touch die
  stops "last night"
  touch -d '1 day ago' backups/crm-before-go.*
  echo 13 >db/companies
  touch go-sick
  stops "tonight"
  grep -q '^DUMP of 13 ' backups/crm-before-go.dump && grep -qx 'companies 13' backups/crm-before-go.counts ||
    fail "the day's records are not in the copy: $(cat backups/crm-before-go.*)"
  # From here on only the Go service writes: its rows must never replace Relaticle's copy.
  touch -d '9 days ago' backups/crm-before-go.*
  echo 14 >db/companies
  stops "the Go service still down, nine days on"
  [[ "$(dumps_taken)" == 0 ]] || fail "the copy was taken again after the Go service had served"
  grep -q '^DUMP of 13 ' backups/crm-before-go.dump || fail "the copy from before the change was lost"
)
(
  machine half-copy
  echo 'DUMP of ' >backups/crm-before-go.dump
  printf '%s 0\n' companies people opportunities tasks notes users >backups/crm-before-go.counts
  touch go-sick
  stops "a dump cut short under the good name"
  copy_is_whole || fail "a dump cut short was taken for a good one"
)
echo "ok: a good copy of this night is kept, an older or a broken one is taken again, and never once Go has served"

# There is nothing to copy, and Relaticle leaves all the same, for good and without a word.
for bare in absent empty; do
  (
    machine "database-$bare"
    if [[ "$bare" == absent ]]; then rm -r db; else rm db/*; fi
    applies "database $bare"
    [[ "$(dumps_taken)" == 0 ]] || fail "with the database $bare something was dumped"
    relaticle_is_gone "database $bare"
    expect_copy "database $bare" ''
    # What the Go service has made since is no reason for a copy.
    mkdir -p db && echo 1 >db/users && touch go-served
    applies "the update after, database $bare"
    [[ "$(dumps_taken)" == 0 ]] || fail "the update after dumped the new CRM, database $bare"
    expect_cockpit "the update after, database $bare" current ''
  )
done
(
  machine never-had-it
  rm -r c-aura-crm c-aura-crm-worker c-aura-crm-scheduler volume db
  sed -i /relaticle/d images
  applies "an installation without Relaticle"
  ! grep -q '^pg_dump\|^docker stop\|^docker rm\|^docker volume rm' calls || fail "without Relaticle the tick ran: $(cat calls)"
  expect_cockpit "without Relaticle" current ''
  ! grep -q AURA_CRM_COPIED .env || fail "an installation without Relaticle was told of a copy"
)
# Its volume was removed by hand: the tables are still there, and so is what the first start drops.
(
  machine volume-gone
  rm -r volume files c-aura-crm-worker c-aura-crm-scheduler
  mkdir files
  applies "old tables without the volume"
  [[ "$(dumps_taken)" == 1 && "$(cat c-aura-crm)" == 'running go' ]] || fail "old tables without the volume: $(cat calls out)"
  expect_copy "old tables without the volume" ''
)
# Switched off before Relaticle's first start had made its tables: there are no rows to count.
(
  machine no-tables
  rm db/people db/opportunities db/tasks db/users
  applies "a database without its tables"
  relaticle_is_gone "a database without its tables"
)
(
  machine postgres-down
  echo 'exited other' >c-postgres
  applies "a stack that is down"
  relaticle_is_gone "a stack that is down"
)
echo "ok: with no database, no Relaticle, no tables or Postgres down, the update goes on"

(
  machine off
  module_off
  applies "the module off"
  [[ "$(cat c-aura-crm)" == 'created go' ]] || fail "with the module off its container is: $(cat c-aura-crm)"
  relaticle_is_gone "the module off"
  expect_copy "the module off" "$whole"
  expect_cockpit "the module off" current ''
  applies "a second update with the module off"
  [[ "$(cat c-aura-crm)" == 'created go' && "$(dumps_taken)" == 0 ]] || fail "a second update with the module off: $(cat c-aura-crm calls)"
  idle_tick "still off"
  expect_copy "still off" "$whole"
  echo 'running go' >c-aura-crm && touch go-served
  idle_tick "switched on"
  expect_copy "switched on" ''
)
echo "ok: with the module off nothing starts, Relaticle leaves, and the copy waits until the service has run"

(
  machine fewer-rows
  start_crm() { echo 'running go' >c-aura-crm && touch go-served && echo 29 >db/people; }
  applies "a person fewer"
  expect_copy "a person fewer" "$whole"
  relaticle_is_gone "a person fewer"
  expect_cockpit "a person fewer" current 'contatti: 29, prima 30'
  idle_tick "a person fewer, later"
  expect_copy "a person fewer, later" "$whole"
  expect_cockpit "a person fewer, later" current 'La copia'
  # The same tick finds the next build: its notice is not the one that has just ended.
  echo 31 >db/people && touch pending
  idle_tick "the rows are back"
  expect_copy "the rows are back" ''
  expect_cockpit "the rows are back" pending ''
)
(
  machine rows-that-go
  printf 'goes ai_summaries 2\ngoes favorites 1\n' >goes
  applies "rows in tables that go"
  relaticle_is_gone "rows in tables that go"
  expect_copy "rows in tables that go" "$whole"
  expect_cockpit "rows in tables that go" current 'dei dati che il nuovo non usa (ai_summaries: 2, favorites: 1)'
  rm goes
  idle_tick "rows in tables that go, later"
  expect_copy "rows in tables that go, later" "$whole"
  expect_cockpit "rows in tables that go, later" current 'crm-before-go.dump, nella cartella dei backup'
  rm backups/crm-before-go.dump
  idle_tick "an administrator deleted the copy"
  expect_copy "an administrator deleted the copy" ''
  expect_cockpit "an administrator deleted the copy" current ''
)
# Killed between the copy and the question, and then a boot brought the Go service up.
(
  machine never-asked
  touch refuses
  stops "a refusal"
  echo 'running go' >c-aura-crm && touch go-served
  applies "the update after that boot"
  expect_copy "a copy nobody asked about" "$whole"
  expect_cockpit "a copy nobody asked about" current 'Non si sa se'
)
(
  machine counts-lost
  touch die
  stops "killed after the copy"
  ! grep -q AURA_CRM_COPIED .env || fail "Relaticle writes on, and the Go service may still start on last night's copy"
  sed -i /users/d backups/crm-before-go.counts
  copy_is_whole() { :; }
  applies "a count missing from the list"
  expect_copy "a count missing from the list" "$whole"
  expect_cockpit "a count missing from the list" current 'La copia'
)
(
  machine rows-unreadable
  touch die
  stops "killed after the copy"
  echo 'running go' >c-aura-crm && touch go-served sql-fails
  idle_tick "Postgres refuses the counting"
  expect_copy "Postgres refuses the counting" "$whole"
)
(
  machine never-healthy
  touch go-sick
  stops "the Go service never answers"
  expect_copy "the Go service never answers" "$whole"
  [[ -e volume && "$(state aura-crm-worker)" == exited ]] || fail "Relaticle's containers went although the Go service never answered"
  expect_cockpit "the Go service never answers" failed 'non risponde'
  idle_tick "still sick"
  expect_copy "still sick" "$whole"
  expect_cockpit "still sick" pending 'non risponde'
  rm go-sick
  idle_tick "it answers"
  expect_copy "it answers" ''
  expect_cockpit "it answers" pending ''
  [[ ! -e volume && ! -e c-aura-crm-worker ]] || fail "Relaticle stays although the Go service answers"
)
echo "ok: rows that went missing or a service that never answers keep the copy, and the cockpit says why"

(
  machine refused
  touch volume-in-use
  applies "docker refuses the volume"
  grep -q 'crm: volume lab_aura-crm-storage kept: ' out || fail "the refusal was not logged: $(cat out)"
  expect_cockpit "docker refuses the volume" current ''
  expect_copy "docker refuses the volume" "$whole"
  rm volume-in-use
  idle_tick "docker lets the volume go"
  relaticle_is_gone "docker lets the volume go"
  expect_copy "docker lets the volume go" ''
)
# A host that restarted between the install and the copy: aura.service brought the Go service up.
(
  machine booted-onto-go
  echo 'running go' >c-aura-crm && touch go-served pending
  idle_tick "no copy yet"
  [[ -e volume && -e c-aura-crm-worker ]] || fail "Relaticle went with no copy of its data: $(cat out)"
  applies "the update after that boot"
  [[ "$(dumps_taken)" == 1 ]] || fail "the CRM was not copied before Relaticle went"
  relaticle_is_gone "the update after that boot"
  # By then the service has dropped the tables it does not use: nobody can say what was in them.
  expect_copy "the update after that boot" "$whole"
  expect_cockpit "the update after that boot" current 'Non si sa se'
)
echo "ok: a refused removal is tried again at the next tick, and nothing goes without a copy"

# Nothing has failed, and the machine restarts while the update is at work: aura.service starts the Go
# service before the copy.
(
  machine restarts-before-the-copy
  touch restart-now
  cat >>deploy/aura-crm-cutover.sh <<'SEEN'
eval "real_$(declare -f move_crm_to_go)"
move_crm_to_go() {
  [[ "$(cat c-aura-crm)" == 'restarting go' && ! -e go-served ]] || fail "before the copy the Go service was: $(cat c-aura-crm)"
  touch seen-waiting
  real_move_crm_to_go "$@"
}
SEEN
  applies "a restart between the payload and the copy"
  [[ -e seen-waiting && "$(dumps_taken)" == 1 ]] || fail "the CRM was not copied after the restart: $(cat calls)"
  [[ "$(cat c-aura-crm)" == 'running go' ]] || fail "after the update the Go service is: $(cat c-aura-crm)"
  relaticle_is_gone "a restart between the payload and the copy"
  expect_copy "a restart between the payload and the copy" ''
  expect_cockpit "a restart between the payload and the copy" current ''
)
# After a refusal or a failed copy it cannot go on as before: Relaticle's container is no longer there.
for why in refuses disk-full; do
  (
    machine "restarts-after-$why"
    touch "$why"
    stops "$why"
    expect_cockpit "$why" failed 'Continua a funzionare come prima'
    restart_machine
    idle_tick "$why, then restarted"
    expect_cockpit "$why, then restarted" pending 'Il CRM è fermo. I suoi dati non sono stati toccati'
    [[ "$(cockpit error)" != *'come prima'* && ! -e go-served && -e volume && -e c-aura-crm-worker ]] ||
      fail "$why, then restarted: $(cockpit error); $(ls)"
    stops "$why again, with the CRM stopped"
    expect_cockpit "$why again, with the CRM stopped" failed "serve l'assistenza di Aura"
    [[ "$(cockpit error)" == 'Il CRM non è stato aggiornato: '* && "$(cockpit error)" != *'come prima'* ]] || fail "$why again: $(cockpit error)"
    rm -f "$why"
    applies "mended after $why and a restart"
    relaticle_is_gone "mended after $why and a restart"
    expect_copy "mended after $why and a restart" ''
    expect_cockpit "mended after $why and a restart" current ''
  )
done
# The drop itself failed: the service has made its list of migrations and serves nothing.
(
  machine drop-failed
  go_starts() { echo 'restarting go' >c-aura-crm && touch drop-failed; }
  stops "the drop fails"
  expect_copy "the drop fails" "$whole"
  expect_cockpit "the drop fails" failed 'Il nuovo CRM non risponde'
  # Relaticle has not written since, so its copy is not taken again, however old.
  touch -d '1 day ago' backups/crm-before-go.*
  echo 14 >db/companies
  touch refuses
  stops "the night after a drop that failed"
  [[ "$(dumps_taken)" == 0 ]] && grep -q '^DUMP of 12 ' backups/crm-before-go.dump || fail "the copy was taken again after the Go service had the key"
  expect_cockpit "the night after a drop that failed" failed 'Motivo: the CRM database is not the one'
)
# An old dump restored on a new installation: nothing of the change is around it but the tables.
(
  machine restored-dump
  rm -r volume files c-aura-crm-worker c-aura-crm-scheduler
  mkdir files
  sed -i /relaticle/d images
  go_starts
  [[ "$(cat c-aura-crm)" == 'restarting go' ]] || fail "on the restored tables the Go service is: $(cat c-aura-crm)"
  idle_tick "old tables restored"
  expect_cockpit "old tables restored" current 'Il CRM è fermo'
  applies "the update after the restore"
  [[ "$(dumps_taken)" == 1 && "$(cat c-aura-crm)" == 'running go' ]] || fail "the update after the restore: $(cat calls)"
  expect_copy "the update after the restore" ''
  expect_cockpit "the update after the restore" current ''
  # A new installation whose service is down for another reason has nothing old to speak of.
  echo 'restarting go' >c-aura-crm && sed -i /COPIED/d .env
  idle_tick "a service down for another reason"
  expect_cockpit "a service down for another reason" current ''
)
(
  machine env-full
  echo AURA_CRM_COPIED=1 >>.env
  touch env-full
  idle_tick "a disk with no room for .env"
  grep -q 'crm: AURA_CRM_COPIED stays in .env for now' out || fail "nothing was logged: $(cat out)"
  rm env-full
  idle_tick "a disk with room again"
  ! grep -q AURA_CRM_COPIED .env || fail "the key was not taken back once there was room"
)
echo "ok: a machine that restarts at any moment drops nothing before the copy, and the cockpit says when the CRM is stopped"
