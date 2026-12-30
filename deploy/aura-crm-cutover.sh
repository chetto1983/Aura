#!/usr/bin/env bash
#
# Sourced by deploy/aura-image-update.sh and scripts/install.sh: how a machine's team CRM moves,
# once, from Relaticle's three containers to the Go service on the same database
# (docs/superpowers/specs/2026-12-27-crm-go-design.md, section 10).
#
#   prepare_crm_cutover before anything of the new version starts, copies the database, the files
#                       of Relaticle's volume and the number of rows, then asks the new image
#                       whether it takes the database; without a good copy and a yes the update
#                       stops, and Relaticle goes on;
#   up_stack            brings the whole stack up, never the Go service beside Relaticle's worker;
#   finish_crm_cutover  on every tick: once the Go service answers, or is off with its module,
#                       removes what is left of Relaticle (its image goes with the superseded
#                       ones), then the copy, unless a table has fewer rows than were written down
#                       or one that went held rows a person may have written.
#
# What is left to do is read from the machine and never from a record of it: Relaticle's volume
# outlives its containers, and crm-before-go.counts, the last of the copy's files to be written,
# holds the rows counted then and the Go service's answer about the database. Delete this file, but for up_stack, once every appliance has updated past this
# release.

RELATICLE_HELPERS=(aura-crm-worker aura-crm-scheduler)
# No row of these is ever deleted: a record is marked, and neither CRM deletes a user on request.
CRM_TABLES=(companies people opportunities tasks notes users)
declare -A CRM_TABLE_WORDS=([companies]=aziende [people]=contatti [opportunities]=trattative
  [tasks]=attività [notes]=note [users]='persone del team')

# What the cockpit is told (deploy/aura-update-consent.sh), in the words of whoever reads it: why
# an apply that died did, and why the copy is still there.
APPLY_ERROR=''
CRM_NOTICE=''

# in_postgres <script> [argument...]: a shell in Postgres's container, where compose mounts the
# backup directory on /backups wherever the host keeps it.
in_postgres() { docker compose exec -T postgres sh -c "$1" sh "${@:2}" </dev/null; }

crm_sql() { # <database> <statement>
  # shellcheck disable=SC2016 # the container's shell expands them
  in_postgres 'exec psql -U "$POSTGRES_USER" -d "$1" -v ON_ERROR_STOP=1 -Atc "$2"' "$@"
}

# The name of Relaticle's volume, nothing on a machine without it; fails when docker does not answer.
relaticle_volume() {
  local project volumes
  project="$(docker compose config | sed -n 's/^name: //p')" && [[ -n "${project}" ]] || return 1
  volumes="$(docker volume ls -q)" || return 1
  grep -x "${project}_aura-crm-storage" <<<"${volumes}" || true
}

# One "<table> <rows>" line for each of CRM_TABLES; a table Relaticle never got to make has none.
# shellcheck disable=SC2016 # the container's shell expands them
CRM_COUNT_ROWS='
  sql() { psql -U "$POSTGRES_USER" -d aura_crm -v ON_ERROR_STOP=1 -Atc "$1"; }
  count_rows() {
    for table; do
      made=$(sql "SELECT to_regclass('\''public.$table'\'')") || return 1
      rows=0
      [ -z "$made" ] || rows=$(sql "SELECT count(*) FROM public.$table") || return 1
      echo "$table $rows"
    done
  }'

crm_counts() { in_postgres "${CRM_COUNT_ROWS}"$'\n''count_rows "$@"' "${CRM_TABLES[@]}"; }

# crm_copy_is_good <t|f: the Go service has been on this database>: the copy is whole, and of this
# night while Relaticle still writes. pg_restore --list passes a dump cut short; reading it all does
# not (measured 2026-12-30).
crm_copy_is_good() {
  # shellcheck disable=SC2016 # the container's shell expands them
  in_postgres 'cd /backups && [ -s crm-before-go.counts ] && pg_restore -f /dev/null crm-before-go.dump &&
    { [ "$1" = t ] || [ -n "$(find crm-before-go.counts -mmin -180)" ]; }' "$1" 2>/dev/null
}

copy_crm_files() { # <volume>
  local postgres image
  postgres="$(docker compose ps -q postgres)" && image="$(docker inspect --format '{{.Image}}' "${postgres}")" || return 1
  # shellcheck disable=SC2016 # the container's shell expands them
  docker run --rm --pull never --network none --volumes-from "${postgres}" -v "$1:/files:ro" --entrypoint sh "${image}" -c '
    set -eu
    umask 077
    [ -n "$(find /files -type f | head -n 1)" ] || exit 0
    cd /backups
    trap "rm -f crm-before-go-files.tar.partial" EXIT
    tar -cf crm-before-go-files.tar.partial -C /files .
    tar -xOf crm-before-go-files.tar.partial >/dev/null
    sync
    mv crm-before-go-files.tar.partial crm-before-go-files.tar'
}

copy_crm_database() {
  # The rows are counted first: the dump, a moment later, can only hold more.
  # shellcheck disable=SC2016 # the container's shell expands them
  in_postgres "${CRM_COUNT_ROWS}"'
    set -eu
    umask 077
    cd /backups
    trap "rm -f crm-before-go.counts.partial crm-before-go.dump.partial" EXIT
    count_rows "$@" >crm-before-go.counts.partial
    pg_dump -U "$POSTGRES_USER" -d aura_crm -Fc -f crm-before-go.dump.partial
    pg_restore -f /dev/null crm-before-go.dump.partial
    sync
    rm -f crm-before-go.counts
    mv crm-before-go.dump.partial crm-before-go.dump
    mv crm-before-go.counts.partial crm-before-go.counts' "${CRM_TABLES[@]}"
}

# The service's own check of the tables, in a container of the new image that only reads
# (`aura-crm check`), and its answer beside the copy. The tick has just fetched that image, so one
# mended since a refusal is the one asked the night after.
ask_go_about_the_database() {
  local answer lines
  if answer="$(docker compose --progress quiet run --rm --no-deps -T --pull missing aura-crm check 2>&1 </dev/null)" &&
    lines="$(grep -xE 'goes [a-z0-9_]+ [0-9]+|checked' <<<"${answer}")" && [[ "${lines##*$'\n'}" == checked ]]; then
    # shellcheck disable=SC2016 # the container's shell expands it
    in_postgres 'set -eu; cd /backups; umask 077
      trap "rm -f crm-before-go.counts.partial" EXIT
      { grep -vE "^(goes |checked)" crm-before-go.counts; printf "%s\n" "$1"; } >crm-before-go.counts.partial
      sync
      mv crm-before-go.counts.partial crm-before-go.counts' "${lines}" || return 1
    echo "crm: the new service takes the database."
    return 0
  fi
  echo "crm: the new service refuses the database: ${answer}" >&2
  APPLY_ERROR="Il CRM non è stato aggiornato: il nuovo non può usare i dati di questa installazione. Continua a funzionare come prima, e si riprova la prossima notte. Motivo: ${answer##*$'\n'}"
  return 1
}

# Ends the update, before it has started anything, when the CRM cannot be moved.
prepare_crm_cutover() {
  local volume databases served
  APPLY_ERROR='Il CRM non è stato aggiornato: non è riuscita la copia dei suoi dati che si fa prima. Continua a funzionare come prima, e si riprova la prossima notte.'
  volume="$(relaticle_volume)" || exit 1
  if [[ -n "${volume}" ]]; then
    service_is_healthy postgres || {
      docker compose up -d --no-deps --pull missing postgres
      wait_healthy postgres
    }
    databases="$(crm_sql postgres "SELECT count(*) FROM pg_database WHERE datname = 'aura_crm'")" || exit 1
    if [[ "${databases}" != 0 ]]; then
      served="$(crm_sql aura_crm "SELECT to_regclass('public.aura_crm_migrations') IS NOT NULL")" || exit 1
      [[ "${databases}${served}" =~ ^1[tf]$ ]] || { echo "crm: Postgres does not say what the CRM's database holds." >&2 && exit 1; }
      if crm_copy_is_good "${served}"; then
        echo "crm: the copy taken before the change is good; kept."
      else
        copy_crm_files "${volume}" || exit 1
        copy_crm_database || exit 1
        echo "crm: copied to crm-before-go.dump in the backup directory, and read back whole."
      fi
      # Once the service has run, the tables it would tell of have gone: a copy without its answer is
      # never deleted.
      [[ "${served}" == t ]] || ask_go_about_the_database || exit 1
    fi
  fi
  APPLY_ERROR=''
}

# Compose no longer names them, so an `up` leaves them running, on the tables the Go service writes.
stop_relaticle_helpers() {
  local running name
  running="$(docker ps --format '{{.Names}}')" || exit 1
  for name in "${RELATICLE_HELPERS[@]}"; do
    grep -qx "${name}" <<<"${running}" || continue
    docker stop "${name}" >/dev/null || exit 1
    echo "crm: ${name} stopped."
  done
}

# The whole stack, as aura.service brings it up at boot, but for a module that is off: `up` starts
# what somebody stopped, and Aura would stop it again only a minute later.
up_stack() {
  local -a services=()
  stop_relaticle_helpers
  if stopped_on_purpose aura-crm; then
    mapfile -t services < <(docker compose config --services | grep -vx aura-crm)
    ((${#services[@]} > 0)) || { echo "crm: compose names no service" >&2 && exit 1; }
  fi
  docker compose up -d --pull missing "${services[@]}"
}

# crm_rows_missing <rows before> <rows now>: each table with fewer rows now, or that one of the two
# lists does not give, in the cockpit's words; nothing when none is.
crm_rows_missing() {
  local table before now missing=''
  for table in "${CRM_TABLES[@]}"; do
    before="$(sed -n "s/^${table} //p" <<<"$1")" now="$(sed -n "s/^${table} //p" <<<"$2")"
    [[ "${before}" =~ ^[0-9]+$ && "${now}" =~ ^[0-9]+$ ]] && ((10#${now} >= 10#${before})) && continue
    missing+="${missing:+; }${CRM_TABLE_WORDS[${table}]}: ${now:-?}, prima ${before:-?}"
  done
  printf '%s' "${missing}"
}

# Never ends a tick: whatever cannot be done or read now is left to the next. Errexit may be off
# where this runs, so each step says itself what follows from its failure.
finish_crm_cutover() {
  local volume before now missing gone name
  local kept='La copia fatta prima del cambio è stata conservata: è crm-before-go.dump, nella cartella dei backup.'
  CRM_NOTICE=''
  volume="$(relaticle_volume)" || return 0
  # A copy deleted by hand, or by a tick that died, takes what stood beside it.
  before="$(in_postgres 'cd /backups && if [ -e crm-before-go.dump ]; then cat crm-before-go.counts
    else rm -f crm-before-go-files.tar crm-before-go.counts; fi' 2>/dev/null)" || return 0
  [[ -n "${volume}${before}" ]] || return 0
  [[ "$(docker inspect --format '{{json .Config.Entrypoint}}' aura-crm 2>/dev/null)" == '["/usr/local/bin/aura-crm"]' ]] || return 0
  if ! service_is_healthy aura-crm && ! stopped_on_purpose aura-crm; then
    [[ -z "${before}" ]] ||
      CRM_NOTICE="Il nuovo CRM non risponde. ${kept}"
    return 0
  fi

  if [[ -n "${volume}" ]]; then
    crm_copy_is_good t || { echo "crm: Relaticle stays until its data is copied." && return 0; }
    for name in "${RELATICLE_HELPERS[@]}"; do
      ! docker container inspect "${name}" >/dev/null 2>&1 || retired_remove crm container "${name}" rm -f "${name}"
    done
    retired_remove crm volume "${volume}" volume rm "${volume}"
    [[ "$(relaticle_volume || echo unknown)" == '' ]] || return 0
  fi

  # With the module off nobody has tried the service on this data yet.
  service_is_healthy aura-crm && now="$(crm_counts)" || return 0
  missing="$(crm_rows_missing "${before}" "${now}")"
  gone="$(sed -n 's/^goes \([a-z0-9_]*\) \([0-9]*\)$/\1: \2/p' <<<"${before}" | paste -sd, | sed 's/,/, /g')"
  if [[ -n "${missing}" ]]; then
    CRM_NOTICE="Nel nuovo CRM ci sono meno dati di prima del cambio (${missing}). ${kept}"
  elif [[ -n "${gone}" ]]; then
    CRM_NOTICE="Il vecchio CRM aveva dei dati che il nuovo non usa (${gone}). ${kept}"
  elif ! grep -qx checked <<<"${before}"; then
    CRM_NOTICE='Non si sa se il vecchio CRM aveva dei dati che il nuovo non usa. Una copia è stata conservata: è crm-before-go.dump, nella cartella dei backup, accanto a quelle di ogni notte.'
  fi
  if [[ -n "${CRM_NOTICE}" ]]; then
    echo "crm: the copy is kept: ${missing:-${gone:-the new service was never asked about the database}}."
    return 0
  fi
  if in_postgres 'cd /backups && rm -f crm-before-go.dump && rm -f crm-before-go-files.tar crm-before-go.counts'; then
    echo "crm: the Go service holds every row; the copy taken before the change is deleted."
  fi
}
