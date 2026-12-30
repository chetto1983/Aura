#!/usr/bin/env bash
# The cockpit's side of deploy/aura-image-update.sh: what an appliance tick tells Aura about a
# pending update, and what it reads back before restarting anything. The updater sources this
# file from INSTALL_DIR/deploy, where the payload that carries both of them installs it; a tick that
# replaces this file re-executes the updater. The updater itself is installed last, so on a machine
# that stopped in between this file runs under an older one, and has to bring it to its next install:
# whatever that one may not have is given a value, or asked for with `declare -F`, before it is used.
#
# INSTALL_DIR/update is bind-mounted into aura (compose.yaml) and read by internal/hostupdate.
# One writer per file: this script writes status, Aura writes request (an admin's decision)
# and activity (whether anyone is using it). Every file is key=value lines read with sed and
# a regex per field, never sourced: this root script takes only digits, hex and an action word
# out of what a container wrote. applied-image is this script's own record of the aura image
# the stack was last brought up on; the payload travels inside that image.

# The systemd unit that wakes the updater the moment the cockpit writes a request.
REQUEST_PATH_UNIT=aura-update-request.path

# deploy/aura-crm-cutover.sh's, which an updater older than the CRM's cutover does not source.
: "${CRM_NOTICE:=}" "${APPLY_ERROR:=}"

update_dir() { printf '%s/update' "${INSTALL_DIR}"; }

kv_value() {
  [[ -f "$1" ]] || return 0
  sed -n "s/^$2=//p" "$1" | tail -n 1
}

# Echoes $1 when it matches the regex $2, otherwise the fallback $3.
valid_or() {
  if [[ "$1" =~ $2 ]]; then printf '%s' "$1"; else printf '%s' "$3"; fi
}

# The policy, overridable in /etc/default/aura (sourced by main before this file). UPDATE_AT is
# the host's local time at which a pending update applies with nobody asking.
UPDATE_AT="$(valid_or "${AURA_UPDATE_AT:-}" '^([01][0-9]|2[0-3]):[0-5][0-9]$' 03:00)"
# How long the night lasts from UPDATE_AT. A night that a run or a postponement takes up whole
# moves the install to the next one, so the restart never lands in the day.
NIGHT_SECONDS=10800
MAX_DEFER_SECONDS="$(valid_or "${AURA_UPDATE_MAX_DEFER_SECONDS:-}" '^[0-9]{1,9}$' 86400)"
ACTIVITY_STALE_SECONDS="$(valid_or "${AURA_UPDATE_ACTIVITY_STALE_SECONDS:-}" '^[0-9]{1,9}$' 180)"

# The path unit is part of the updater itself, so unlike every other surface it is enabled here
# on hosts that never installed it: without it an "update now" waits for the next timer tick.
ensure_update_channel() {
  install -d -m 0755 "$(update_dir)"
  [[ -f "deploy/${REQUEST_PATH_UNIT}" ]] || return 0
  [[ "$(file_sha256 "${SYSTEMD_DIR}/${REQUEST_PATH_UNIT}")" != "$(file_sha256 "deploy/${REQUEST_PATH_UNIT}")" ]] || return 0
  install -m 0644 "deploy/${REQUEST_PATH_UNIT}" "${SYSTEMD_DIR}/${REQUEST_PATH_UNIT}"
  systemctl daemon-reload
  systemctl enable --now "${REQUEST_PATH_UNIT}"
  echo "update: ${REQUEST_PATH_UNIT} enabled; the cockpit can ask for an update."
}

# What the last tick recorded, re-validated with the regexes the cockpit parses it with
# (internal/hostupdate/status.go).
load_status() {
  local file epoch='^[0-9]{1,12}$' hex='^[0-9a-f]{0,64}$'
  file="$(update_dir)/status"
  PREV_STATE="$(kv_value "${file}" state)"
  RUNNING_REV="$(valid_or "$(kv_value "${file}" running_rev)" "${hex}" '')"
  AVAILABLE_REV="$(valid_or "$(kv_value "${file}" available_rev)" "${hex}" '')"
  AVAILABLE_BUILT="$(valid_or "$(kv_value "${file}" available_built)" "${epoch}" 0)"
  PENDING_SINCE="$(valid_or "$(kv_value "${file}" pending_since)" "${epoch}" 0)"
  APPLY_AT="$(valid_or "$(kv_value "${file}" apply_at)" "${epoch}" 0)"
  DEADLINE="$(valid_or "$(kv_value "${file}" deadline)" "${epoch}" 0)"
  DEFERRED_UNTIL="$(valid_or "$(kv_value "${file}" deferred_until)" "${epoch}" 0)"
  DEFERRED_BY="$(valid_or "$(kv_value "${file}" deferred_by)" '^[0-9a-f-]{0,36}$' '')"
  HANDLED_REQUEST="$(valid_or "$(kv_value "${file}" handled_request)" "${hex}" '')"
  FAILED_IMAGE="$(kv_value "${file}" failed_image)"
  UPDATE_ERROR="$(kv_value "${file}" error)"
  # A notice is said anew by every tick, for as long as there is a reason; an apply's error stays.
  [[ "${UPDATE_ERROR}" != "$(kv_value "${file}" notice)" ]] || UPDATE_ERROR=''
}

record_status() {
  local dir tmp
  dir="$(update_dir)"
  [[ "$1" != current ]] || FAILED_IMAGE=''
  install -d -m 0755 "${dir}"
  tmp="$(mktemp "${dir}/.status.XXXXXX")"
  printf '%s\n' "state=$1" "running_rev=${RUNNING_REV}" "available_rev=${AVAILABLE_REV}" \
    "available_built=${AVAILABLE_BUILT}" "pending_since=${PENDING_SINCE}" "apply_at=${APPLY_AT}" "deadline=${DEADLINE}" \
    "deferred_until=${DEFERRED_UNTIL}" "deferred_by=${DEFERRED_BY}" \
    "handled_request=${HANDLED_REQUEST}" "error=${UPDATE_ERROR//$'\n'/ }" "notice=${CRM_NOTICE}" "failed_image=${FAILED_IMAGE}" "checked_at=$(date +%s)" >"${tmp}"
  chmod 0644 "${tmp}"
  mv -f "${tmp}" "${dir}/status"
}

# Sets REQ_* from the cockpit's latest request; fails when there is none or it is malformed.
read_request() {
  local file
  file="$(update_dir)/request"
  [[ -f "${file}" ]] || return 1
  REQ_ID="$(kv_value "${file}" id)"
  REQ_ACTION="$(kv_value "${file}" action)"
  REQ_UNTIL="$(kv_value "${file}" until)"
  REQ_BY="$(kv_value "${file}" by)"
  if [[ ! "${REQ_ID}" =~ ^[0-9a-f]{16,64}$ || ! "${REQ_ACTION}" =~ ^(apply|defer)$ ||
    ! "${REQ_UNTIL}" =~ ^[0-9]{1,12}$ || ! "${REQ_BY}" =~ ^[0-9a-f-]{0,36}$ ]]; then
    echo "update: a malformed request was ignored." >&2
    return 1
  fi
}

# Quiet is no tool call or job in flight, which a restart would cut off. A report older than
# ACTIVITY_STALE_SECONDS means Aura is down or predates this channel, and the update may be
# what brings it back. A report that cannot be read counts as busy.
aura_is_quiet() {
  local file now written live
  file="$(update_dir)/activity"
  now="$(date +%s)"
  written="$(valid_or "$(kv_value "${file}" written_at)" '^[0-9]{1,12}$' 0)"
  ((now - 10#${written} <= ACTIVITY_STALE_SECONDS)) || return 0
  live="$(valid_or "$(kv_value "${file}" live_runs)" '^[0-9]{1,6}$' 1)"
  ((10#${live} == 0))
}

# The first UPDATE_AT strictly after epoch $1, in the host's local time. The date is stepped
# with no time beside it: GNU date reads "03:00 +1 day" as the zone offset +1.
next_apply_at() {
  local day at
  day="$(date -d "@$1" +%F)"
  at="$(date -d "${day} ${UPDATE_AT}" +%s)"
  if ((at <= $1)); then
    day="$(date -d "${day} +1 day" +%F)"
    at="$(date -d "${day} ${UPDATE_AT}" +%s)"
  fi
  echo "${at}"
}

image_revision() {
  docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$1" 2>/dev/null |
    tr -cd '0-9a-f' | cut -c1-64
}

image_built() {
  local created
  created="$(docker image inspect --format '{{.Created}}' "$1" 2>/dev/null)" && [[ -n "${created}" ]] &&
    date -u -d "${created}" +%s 2>/dev/null || echo 0
}

# Nanoseconds since the epoch of timestamp $2 (Created, State.StartedAt) of service $1's
# container: nothing when it does not run here, a failure when docker reports no time. Parsed,
# never compared as text: docker writes RFC3339Nano (daemon/inspect.go), which drops trailing
# zeros, so "13:00:42Z" sorts after "13:00:42.1Z". Kept here beside image_built, the other
# docker time this pair parses, because the updater has no room left under its 600-line cap.
container_time() {
  local cid stamp
  cid="$(docker compose ps -q "$1")"
  [[ -n "${cid}" ]] || return 0
  stamp="$(docker inspect --format "{{.$2}}" "${cid}")"
  date -u -d "${stamp:?docker reported no $2 for $1}" +%s%N
}

# A running service whose tag now names other content than its container runs.
service_behind() {
  local cid
  cid="$(docker compose ps -q "$1")"
  [[ -n "${cid}" ]] || return 1
  runs_superseded_image "${cid}" "$(docker inspect --format '{{.Config.Image}}' "${cid}")"
}

# The PIM left the stack on 2026-12-20, Gofer serving its mail, calendar and contacts. An apply
# removes its container, its images, then its data volume, each only when present, so a machine
# that never ran it and every later apply change nothing. The volume carries the compose
# project's prefix, read from aura's container label; with no aura container no volume is named.
# docker refusing any of them is logged and left to the next apply: a leftover PIM must never
# fail an update. Here, like container_time, for the updater's cap. Delete it once every
# appliance has updated past this release.
retire_pim() {
  local volume
  retired_service pim aura-pim-mcp aura-pim-mcp
  volume="$(docker inspect --format '{{index .Config.Labels "com.docker.compose.project"}}' \
    "$(docker compose ps -q aura)" 2>/dev/null)_aura-pim-data" || return 0
  docker volume inspect "${volume}" >/dev/null 2>&1 || return 0
  retired_remove pim volume "${volume}" volume rm "${volume}"
}

# SearXNG left the stack on 2026-12-22, 4get answering web_search. It kept no volume. Its files
# under INSTALL_DIR/searxng stay, read by nothing. SEARXNG_SECRET stays in .env on purpose, so it is
# not in RETIRED_ENV_KEYS: every compose.yaml before that day fails without it. Delete it with retire_pim.
retire_searxng() { retired_service searxng aura-searxng searxng/searxng; }

# retired_service <what> <container> <repository> removes a retired service's container, then
# its images: every tag of the repository, whichever registry it was pulled from, and an
# untagged one by its id.
retired_service() {
  local what="$1" container="$2" repository="$3" line repo tag id ref
  local -a images
  if docker container inspect "${container}" >/dev/null 2>&1; then
    retired_remove "${what}" container "${container}" rm -f "${container}"
  fi
  mapfile -t images < <(docker image ls --format '{{.Repository}} {{.Tag}} {{.ID}}')
  for line in "${images[@]}"; do
    read -r repo tag id <<<"${line}"
    [[ "${repo}" == "${repository}" || "${repo}" == */"${repository}" ]] || continue
    ref="${repo}:${tag}"
    [[ "${tag}" != '<none>' ]] || ref="${id}"
    retired_remove "${what}" image "${ref}" rmi "${ref}"
  done
}

# retired_remove <what> <kind> <name> <docker args...> runs one removal and logs it, never failing.
retired_remove() {
  local what="$1" kind="$2" name="$3" err
  shift 3
  if err="$(docker "$@" 2>&1 >/dev/null)"; then
    echo "${what}: ${kind} ${name} removed."
  else
    echo "${what}: ${kind} ${name} kept: ${err##*$'\n'}"
  fi
}

# Writes MCP_RECORD, the image each MCP sidecar runs, unless a usable one exists (a dead tick
# keeps it for the next). It is written whole or not at all: a tick killed mid-write leaves a
# stray temp file, never a record missing sidecars that a later apply would read as complete.
# One that is not usable -- a sidecar missing, or a last line cut short, as an earlier updater
# could leave it -- is replaced by a record naming no image, so every sidecar replaced since
# counts as moved: at worst one needless restart, never a skipped one.
record_mcp_sidecars() {
  local svc image tmp known=1
  if [[ -f "${MCP_RECORD}" ]]; then
    [[ -z "$(tail -c1 "${MCP_RECORD}")" && "$(awk 'NF == 2 { printf "%s ", $1 }' "${MCP_RECORD}")" == "${MCP_SIDECARS[*]} " ]] &&
      return 0
    known=0
  fi
  rm -f "${MCP_RECORD}".??????
  tmp="$(mktemp "${MCP_RECORD}.XXXXXX")"
  for svc in "${MCP_SIDECARS[@]}"; do
    image=unknown
    ((known == 0)) || image="$(container_image_id "${svc}")"
    echo "${svc} ${image}"
  done >"${tmp}"
  mv -f "${tmp}" "${MCP_RECORD}"
}

applied_image() { cat "$(update_dir)/applied-image" 2>/dev/null || true; }

# Anything downloaded that the stack does not run yet: an aura image other than the one last
# applied, an image key whose home copy has arrived, a payload installed but never brought up,
# a sidecar's moving tag, a sandbox box.
update_pending() {
  local svc
  [[ "$(image_id "$(env_value AURA_IMAGE)")" == "$(applied_image)" ]] || return 0
  [[ -z "$(movable_image_keys)" ]] || return 0
  if [[ -f payload_manifest.txt ]] && ! cmp -s payload_manifest.txt "${APPLIED_MANIFEST}"; then
    return 0
  fi
  for svc in "${SIDECARS[@]}"; do
    ! service_behind "${svc}" || return 0
  done
  [[ -n "$(stale_boxes)" ]]
}

# Records what this tick found; succeeds when the update is to be applied now. The night and
# the deadline count from the FIRST pending build, or an edge channel publishing every hour
# would hold every machine back forever.
decide_update() {
  local now tag running reason=''
  now="$(date +%s)"
  load_status
  tag="$(image_id "$(env_value AURA_IMAGE)" || true)"
  running="$(container_image_id aura)"
  RUNNING_REV="$(image_revision "${running}")"
  if ! update_pending; then
    ! read_request 2>/dev/null || HANDLED_REQUEST="${REQ_ID}"
    AVAILABLE_REV='' AVAILABLE_BUILT=0 PENDING_SINCE=0 APPLY_AT=0 DEADLINE=0 DEFERRED_UNTIL=0 DEFERRED_BY='' UPDATE_ERROR="${CRM_NOTICE}"
    record_status current
    return 1
  fi
  case "${PREV_STATE}" in
    pending | failed | applying) ((PENDING_SINCE > 0)) || PENDING_SINCE="${now}" ;;
    *) PENDING_SINCE="${now}" APPLY_AT=0 DEFERRED_UNTIL=0 DEFERRED_BY='' ;;
  esac
  [[ -z "${CRM_NOTICE}" ]] || UPDATE_ERROR="${CRM_NOTICE}"
  ((APPLY_AT > 0)) || APPLY_AT="$(next_apply_at "${PENDING_SINCE}")"
  DEADLINE=$((PENDING_SINCE + MAX_DEFER_SECONDS))
  AVAILABLE_REV="$(image_revision "${tag}")"
  AVAILABLE_BUILT="$(image_built "${tag}")"
  if read_request && [[ "${REQ_ID}" != "${HANDLED_REQUEST}" ]]; then
    HANDLED_REQUEST="${REQ_ID}"
    case "${REQ_ACTION}" in
      apply) reason="an admin asked for it" ;;
      defer)
        DEFERRED_UNTIL=$((10#${REQ_UNTIL} < DEADLINE ? 10#${REQ_UNTIL} : DEADLINE))
        DEFERRED_BY="${REQ_BY}"
        echo "update: deferred until $(date -u -d "@${DEFERRED_UNTIL}" +%FT%TZ)."
        ;;
    esac
  fi
  # Consent means nothing once aura already runs the new image: a reboot's `compose up -d`
  # pulled it under the old payload, and the two must not live apart past this tick. Unless the
  # apply has failed on that image: every tick would cover the cockpit to fail again, so the
  # retry is the night's, with its postponement and its running jobs.
  if [[ -z "${reason}" && -n "${tag}" && "${running}" == "${tag}" && "${tag}" != "$(applied_image)" &&
    "${tag}" != "${FAILED_IMAGE}" ]]; then
    reason="aura already runs it (the host restarted)"
  fi
  if [[ -z "${reason}" ]] && ((now >= APPLY_AT + NIGHT_SECONDS)); then
    APPLY_AT="$(next_apply_at "${now}")"
  fi
  if [[ -z "${reason}" ]] && ((now >= APPLY_AT)) && { ((DEFERRED_UNTIL <= now)) || ((now >= DEADLINE)); } && aura_is_quiet; then
    reason="it is past ${UPDATE_AT}, and nothing is running"
  fi
  record_status pending
  if [[ -z "${reason}" ]]; then
    echo "update: ${AVAILABLE_REV:0:9} waits for an admin, or for $(date -d "@${APPLY_AT}" '+%F %H:%M %Z') with nothing running."
    return 1
  fi
  echo "update: applying ${AVAILABLE_REV:0:9}: ${reason}."
}

# A failed apply leaves the cockpit an error to show, and is retried the next night: past
# UPDATE_AT every tick would otherwise retry it, all through the day. An admin can retry now.
on_apply_exit() {
  (($1 != 0)) || return 0
  if declare -F finish_crm_cutover >/dev/null; then
    finish_crm_cutover
    [[ -z "${APPLY_ERROR}" ]] || APPLY_ERROR+=" $(crm_meanwhile)"
  fi
  UPDATE_ERROR="${APPLY_ERROR:-${CRM_NOTICE:-the update stopped with exit code $1; see journalctl -u aura-image-update}}"
  APPLY_AT="$(next_apply_at "$(date +%s)")"
  FAILED_IMAGE="$(image_id "$(env_value AURA_IMAGE)" || true)"
  record_status failed || true
}

# systemd folds a path trigger into a tick already running, so a request written during this
# tick started no tick of its own (measured on the lab VM, 2026-09-24): look once more.
rerun_if_asked_meanwhile() {
  read_request 2>/dev/null || return 0
  [[ "${REQ_ID}" != "$(kv_value "$(update_dir)/status" handled_request)" ]] || return 0
  ((${AURA_UPDATE_RERUNS:-0} < 3)) || return 0
  echo "update: a request arrived during this tick; running again."
  exec env -u AURA_IMAGE_UPDATE_REEXEC AURA_UPDATE_RERUNS=$((${AURA_UPDATE_RERUNS:-0} + 1)) "${UPDATER_BIN}"
}
