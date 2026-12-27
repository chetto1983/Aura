#!/usr/bin/env bash
# Converge an edge appliance on what master published — ported from wpt-iot's
# wpt-image-update.sh. Every tick downloads what is new and tells the cockpit about it through
# INSTALL_DIR/update (deploy/aura-update-consent.sh); the restart that applies it waits for an
# admin's "update now", or for the night (AURA_UPDATE_AT) with no tool call or job running and
# no deferral holding it; the deadline only ends a deferral. Applying is, in order:
#   1. pulls aura and installs the payload that image carries (compose files, this script, its
#      units, sidecar config) wherever it differs from the host, so a pin or config change made
#      in the repo reaches every machine; a new updater re-executes itself before going on;
#   2. replaces aura and waits for its /readyz, the bootstrap gate (aura runs its migrations
#      before it reports ready; its Docker health is liveness only), and, when the payload
#      changed, re-applies the whole stack exactly as aura.service does at boot, which is how a
#      changed pin lands on Postgres, ArcadeDB or a model sidecar, then restarts every service
#      that mounts a changed payload file, which is how a changed garage.toml or Caddyfile
#      reaches its service;
#   3. refreshes the repo-built sidecars on their moving tags and the per-user sandbox boxes,
#      then restarts aura once if it holds a removed box or an MCP sidecar replaced under it.
# Third-party images never ride a moving tag here: they change when compose.yaml's pin does.
#
# The .env keys that put a host on the edge channel's moving tags are written by
# scripts/install_env.sh (ensure_edge_channel_env); an MCP left at its compose pin is a no-op here.
#
# /etc/default/aura may override when an update applies and how long the cockpit can hold it:
#   AURA_UPDATE_AT=03:00                    the host's local time it applies at on its own
#   AURA_UPDATE_MAX_DEFER_SECONDS=86400     deadline, counted from the first pending build
#   AURA_UPDATE_ACTIVITY_STALE_SECONDS=180  an activity report older than this means Aura is down

set -Eeuo pipefail

# Where docker/aura/Dockerfile's payload stage puts the files and their manifest.
PAYLOAD_IMAGE_DIR=/usr/share/aura/payload
# The manifest of the payload the running stack was last brought up with, under INSTALL_DIR.
APPLIED_MANIFEST=payload_manifest.applied
# The payload paths installed since then, one per line, under INSTALL_DIR: the services that
# mount them are restarted once the stack is re-applied (restart_payload_readers).
PENDING_PAYLOAD=payload_changes.pending
# Each MCP sidecar's image before an apply replaced any, under INSTALL_DIR; a dead tick keeps it.
MCP_RECORD=mcp_sidecars.recorded
# Keys an earlier installer wrote into .env that no compose file reads any more. The image
# pins, the embedding model and the in-stack tracing endpoint moved into compose.yaml and its
# overlays on 2026-09-14, where .env cannot outrank them and freeze a host on an old value.
# AURA_WHATSAPP_MCP_IMAGE went when that sidecar moved to a compose pin (2026-11-30), and every
# AURA_PIM_* key with the PIM sidecar (2026-12-20; retire_pim removes its container and data).
# ARCADEDB_OPTS_MEMORY went with ArcadeDB's JVM: the native image sizes its heap from mem_limit.
RETIRED_ENV_KEYS=(POSTGRES_IMAGE AURA_EMBED_IMAGE AURA_EMBED_MODEL_PATH AURA_EMBED_MODEL_URL AURA_EMBED_DIMENSIONS AURA_OTEL_ENDPOINT
  AURA_PIM_EXTERNAL_BASE_URL AURA_PIM_MCP_IMAGE AURA_PIM_MCP_PORT AURA_PIM_MCP_DEV_IMAGE AURA_PIM_MCP_PULL_POLICY
  AURA_PIM_MCP_TRUSTED_ISSUERS AURA_PIM_MCP_OAUTH_RESOURCE AURA_WHATSAPP_MCP_IMAGE ARCADEDB_OPTS_MEMORY)
# Services refreshed after aura: the repo-built ones on the edge channel's moving tags, and the
# two forks (whatsapp, aura-gofer) on compose.yaml's release pins. The CRM's worker and
# scheduler follow aura-crm, which migrates its database when it starts.
SIDECARS=(arcadedb-mcp whatsapp aura-gofer aura-crm aura-crm-worker aura-crm-scheduler caddy aura-ingest aura-cloudflared)
# The ones aura mounts as MCP servers, internal/mcp/manager/catalog.go's HTTP recipes.
MCP_SIDECARS=(arcadedb-mcp whatsapp aura-gofer aura-crm)
# The systemd units the payload ships and a host may have installed.
UNITS=(aura.service aura-image-update.service aura-image-update.timer)
# Every registry path the repo-built images have been published under, and the one they live
# under now. IMAGE_HOME_LIB moves a host's .env from any other home to IMAGE_HOME, one key at a
# time, so the constant that sends hosts to the GitLab bridge also brings them back
# (docs/superpowers/specs/2026-10-13-gitlab-image-bridge-design.md).
IMAGE_HOMES=(ghcr.io/chetto1983 registry.gitlab.com/chetto1983/aura)
IMAGE_HOME=ghcr.io/chetto1983
# Sourced by main from INSTALL_DIR; replacing any counts as a new updater (see sync_payload).
CONSENT_LIB=deploy/aura-update-consent.sh
IMAGE_HOME_LIB=deploy/aura-image-home.sh
HEALTH_LIB=deploy/aura-health.sh

container_image_id() {
  local container_id
  container_id="$(docker compose ps -q "$1")"
  if [[ -z "${container_id}" ]]; then
    printf 'missing'
    return
  fi
  docker inspect --format '{{.Image}}' "${container_id}"
}

# aura's Docker health says only that it is alive; an apply goes on once it is ready as well.
wait_aura() {
  wait_healthy aura
  wait_aura_ready "${HEALTH_TIMEOUT_SECONDS}" || exit 1
}

env_value() {
  [[ -f "${INSTALL_DIR}/.env" ]] || return 0
  sed -n "s/^$1=//p" "${INSTALL_DIR}/.env" | tail -n 1 | tr -d "\"'"
}

file_sha256() {
  [[ -f "$1" ]] || return 0
  sha256sum "$1" | cut -d' ' -f1
}

# install.sh makes the same split: every script is executable, everything else is config the
# sidecars read as their own non-root users, so it has to be world-readable.
install_payload_file() {
  local mode=0644
  [[ "$2" == *.sh ]] && mode=0755
  install -D -m "${mode}" "$1" "$2"
}

# Installs the payload the aura image carries wherever the host differs from it, keeps its
# manifest at INSTALL_DIR/payload_manifest.txt, and sets UPDATER_CHANGED when the installed
# updater was replaced. Returns non-zero, having changed nothing, when the image carries no
# payload or the extracted payload does not match its manifest: an image and a compose file
# from two different commits must never meet. The manifest proves the copy is whole, not who
# made it — the trust root is the registry tag this script already pulls and runs.
#
# Changing a file also drops APPLIED_MANIFEST, the record of the payload the running stack was
# last brought up with; main re-applies the stack until that record matches again. Deciding
# on that state rather than on "this tick changed something" is what keeps a tick that dies
# between installing and applying from leaving the stack behind forever. For the same reason
# the changed paths are appended to PENDING_PAYLOAD, which only a finished apply clears.
sync_payload() {
  local image="$1" work container rel sum stamp backup unit
  local -a changed=()
  UPDATER_CHANGED=0
  if [[ -z "${image}" ]]; then
    echo "payload: no AURA_IMAGE in .env; sync skipped."
    return 0
  fi

  work="$(mktemp -d)"
  container="$(docker create "${image}")" || {
    rm -rf "${work}"
    echo "payload: cannot create a container from ${image}" >&2
    return 1
  }
  if ! docker cp "${container}:${PAYLOAD_IMAGE_DIR}/." "${work}" >/dev/null; then
    docker rm -f "${container}" >/dev/null || true
    rm -rf "${work}"
    echo "payload: ${image} carries no payload at ${PAYLOAD_IMAGE_DIR}; nothing applied." >&2
    return 1
  fi
  docker rm -f "${container}" >/dev/null || true
  if [[ ! -f "${work}/payload_manifest.txt" ]] ||
    ! (cd "${work}" && sha256sum --check --quiet --strict payload_manifest.txt >&2); then
    rm -rf "${work}"
    echo "payload: the payload in ${image} does not match its manifest; nothing applied." >&2
    return 1
  fi

  while read -r sum rel; do
    [[ "$(file_sha256 "${INSTALL_DIR}/${rel}")" == "${sum}" ]] || changed+=("${rel}")
  done <"${work}/payload_manifest.txt"
  # This tick already sourced the old libraries; only a fresh process reads the new.
  for rel in "${CONSENT_LIB}" "${IMAGE_HOME_LIB}" "${HEALTH_LIB}"; do
    [[ " ${changed[*]} " != *" ${rel} "* ]] || UPDATER_CHANGED=1
  done

  if ((${#changed[@]} > 0)); then
    stamp="$(date -u +%Y%m%dT%H%M%SZ)"
    backup="${INSTALL_DIR}/backups/payload-${stamp}"
    for rel in "${changed[@]}"; do
      if [[ -f "${INSTALL_DIR}/${rel}" ]]; then
        install -D -m 0600 "${INSTALL_DIR}/${rel}" "${backup}/${rel}"
      fi
      install_payload_file "${work}/${rel}" "${INSTALL_DIR}/${rel}"
      echo "payload: ${rel} updated."
    done
    printf '%s\n' "${changed[@]}" >>"${INSTALL_DIR}/${PENDING_PAYLOAD}"
    rm -f "${INSTALL_DIR}/${APPLIED_MANIFEST}"
    # Only the payload this change replaced is kept: the edge channel updates many times a
    # day, and the older copies are recoverable from git anyway. A change that only added
    # files replaced nothing, wrote no backup, and leaves the previous one where it is.
    if [[ -d "${backup}" ]]; then
      find "${INSTALL_DIR}/backups" -mindepth 1 -maxdepth 1 -type d -name 'payload-*' ! -path "${backup}" \
        -exec rm -rf {} +
    fi
  fi
  if ! cmp -s "${work}/payload_manifest.txt" "${INSTALL_DIR}/payload_manifest.txt"; then
    install -m 0644 "${work}/payload_manifest.txt" "${INSTALL_DIR}/payload_manifest.txt"
  fi

  # The copies systemd actually runs are compared against the payload itself, not against
  # their /opt/aura siblings, so a host whose payload was once copied by hand still converges.
  # Only what this host already installed is replaced: syncing never enables a new surface.
  if [[ -f "${UPDATER_BIN}" && "$(file_sha256 "${UPDATER_BIN}")" != "$(file_sha256 "${work}/deploy/aura-image-update.sh")" ]]; then
    install -m 0755 "${work}/deploy/aura-image-update.sh" "${UPDATER_BIN}"
    echo "payload: ${UPDATER_BIN} updated."
    UPDATER_CHANGED=1
  fi
  local units_changed=0
  for unit in "${UNITS[@]}"; do
    [[ -f "${SYSTEMD_DIR}/${unit}" && -f "${work}/deploy/${unit}" ]] || continue
    [[ "$(file_sha256 "${SYSTEMD_DIR}/${unit}")" != "$(file_sha256 "${work}/deploy/${unit}")" ]] || continue
    install -m 0644 "${work}/deploy/${unit}" "${SYSTEMD_DIR}/${unit}"
    echo "payload: ${SYSTEMD_DIR}/${unit} updated."
    units_changed=1
  done
  ((units_changed == 0)) || systemctl daemon-reload

  rm -rf "${work}"
}

# A unit's [Install] section takes effect only through enable, and the updater that copied a new
# unit may be an older one that never re-enabled it -- the re-executed updater then finds the file
# already current. So an enabled unit missing a link its WantedBy= names is re-enabled, whoever
# replaced it; a disabled one, such as a frozen host's timer, stays disabled.
relink_enabled_units() {
  local unit target
  for unit in "${UNITS[@]}"; do
    [[ -f "${SYSTEMD_DIR}/${unit}" && "$(systemctl is-enabled "${unit}" 2>/dev/null)" == enabled ]] || continue
    for target in $(sed -n 's/^WantedBy=//p' "${SYSTEMD_DIR}/${unit}"); do
      [[ -e "${SYSTEMD_DIR}/${target}.wants/${unit}" ]] && continue
      systemctl reenable "${unit}"
      echo "units: ${unit} re-enabled for ${target}."
      break
    done
  done
}

# Left in .env a retired key reads like a setting an operator can change, and changes nothing.
# The lines are deleted in place (GNU sed keeps the file's 0600 mode and owner) and only the key
# names are logged: .env holds the secrets, so it is neither printed nor copied to a backup.
retire_env_keys() {
  local env_file="${INSTALL_DIR}/.env" pattern found
  [[ -f "${env_file}" ]] || return 0
  pattern="^($(IFS='|' && echo "${RETIRED_ENV_KEYS[*]}"))="
  found="$(grep -oE "${pattern}" "${env_file}" | tr -d '=' | sort -u | tr '\n' ' ')" || return 0
  sed -i -E "/${pattern}/d" "${env_file}"
  echo "env: retired ${found% } removed from .env."
}

# The moving tags of the repo-built sidecars that came after an appliance's install: the installer
# writes them (scripts/install_env.sh, ensure_edge_channel_env), and without one compose falls back
# to the service's :local default, an image no appliance has and none may pull. An explicit pin, or
# a host off the edge channel, is left as it is.
ensure_edge_sidecar_env() {
  [[ "$(env_value AURA_IMAGE)" == *:edge ]] || return 0
  local pair key value
  for pair in "AURA_CLOUDFLARED_IMAGE=${IMAGE_HOME}/aura-cloudflared:edge" AURA_CLOUDFLARED_PULL_POLICY=always \
    "AURA_SANDBOX_EGRESS_IMAGE=${IMAGE_HOME}/aura-egress:edge" \
    "AURA_CRM_IMAGE=${IMAGE_HOME}/aura-crm:edge" AURA_CRM_PULL_POLICY=always; do
    key="${pair%%=*}" value="${pair#*=}"
    [[ -z "$(env_value "$key")" ]] || continue
    # GNU sed preserves .env's mode/owner; no backup or log may copy its secret values.
    sed -i "/^${key}=/d" "${INSTALL_DIR}/.env"
    printf '%s=%s\n' "$key" "$value" >>"${INSTALL_DIR}/.env"
    echo "env: initialized ${key}."
  done
}

# [registry/]path[:tag][@digest] -> path. The registry host (a first component with a
# dot, a port or "localhost") and Docker Hub's implicit library/ are dropped, so a pin
# that moved registry -- searxng/searxng to ghcr.io/searxng/searxng on 2026-10-07 --
# still supersedes the image it replaced. The image homes are folded into the first one
# first, for the same reason: a key moved to IMAGE_HOME still supersedes the image it
# replaced, although the GitLab home has one path component more than ghcr.
image_repository() {
  local ref="${1%%@*}" first home
  [[ "${ref##*/}" != *:* ]] || ref="${ref%:*}"
  for home in "${IMAGE_HOMES[@]}"; do
    [[ "${ref}" != "${home}/"* ]] || ref="${IMAGE_HOMES[0]}/${ref#"${home}"/}"
  done
  first="${ref%%/*}"
  if [[ "${ref}" == */* && ( "${first}" == *.* || "${first}" == *:* || "${first}" == localhost ) ]]; then
    ref="${ref#*/}"
  fi
  printf '%s' "${ref#library/}"
}

# A changed pin leaves the previous image behind, and `docker image prune` reclaims neither a
# tagged one nor, with the containerd image store, an untagged one that still carries a digest,
# so every llama.cpp or Grafana bump would leave hundreds of MB on the disk. An image is removed
# when compose still uses its repository, on whatever registry, but no pin names it any more.
# A digest pin (repo:tag@sha256:...) is stored untagged, listed as repo <none>, and
# `docker rmi repo:<none>` is an invalid reference, so an untagged image goes by its ID.
# Measured on the lab VM (2026-10-11): 8 superseded pins, about 6 GB, the disk at 99%, every
# removal refused in silence. The box images are not compose services: their pins come from .env.
# Docker refuses to remove an image a container still uses, and logs why, so this also runs when
# a tick starts: a failed apply never reaches the end-of-apply reclaim, and on 2026-12-01 the next
# pulls filled the lab VM's disk. The prune takes the builds a moving tag left behind: an update
# waiting for consent gathered 45 and the full disk stopped Postgres (lab VM, 2026-12-23).
remove_superseded_images() {
  local ref repo tag id target label err
  local -A pinned_repos=() pinned_ids=()
  while read -r ref; do
    [[ -n "${ref}" ]] || continue
    pinned_repos["$(image_repository "${ref}")"]=1
    id="$(docker image inspect --format '{{.Id}}' "${ref}" 2>/dev/null)" && pinned_ids["${id}"]=1
  done < <(docker compose config --images; env_value AURA_SANDBOX_IMAGE; env_value AURA_SANDBOX_EGRESS_IMAGE)
  while read -r repo tag id; do
    [[ -n "${pinned_repos[$(image_repository "${repo}:${tag}")]:-}" && -z "${pinned_ids[${id}]:-}" ]] || continue
    target="${repo}:${tag}" label="${repo}:${tag}"
    [[ "${tag}" != '<none>' ]] || target="${id}" label="${repo} ${id}"
    if err="$(docker rmi "${target}" 2>&1 >/dev/null)"; then
      echo "images: ${label} superseded by its pin; removed."
    else
      echo "images: ${label} kept: ${err##*$'\n'}"
    fi
  done < <(docker images --no-trunc --format '{{.Repository}} {{.Tag}} {{.ID}}')
  docker image prune --force >/dev/null || echo "images: the untagged builds stay until the next check."
}

# aura.service stops with `compose down`, which removes the containers and orphans every volume
# an image declares without a compose name: the next start creates a fresh one, so the old copy
# is unreachable. Measured on the lab VM (2026-09-30): four 1.6 GB whisper model caches and 34
# smaller ones. The label filter keeps this to anonymous volumes even on an engine whose bare
# `volume prune` still removes named ones -- such as the per-user box workspaces a sandbox
# refresh detaches on purpose, which aura reattaches on that identity's next tool call.
remove_orphan_volumes() {
  docker volume prune --force --filter label=com.docker.volume.anonymous
}

# A service reads a bind-mounted payload file when it starts. `compose up` recreates it only when
# its image or compose configuration changed, and install gives the file a new inode the running
# container never sees (measured 2026-10-09). So every running service that mounts a payload path
# changed since the stack was last applied is restarted; one-shot services that have exited are
# left alone. Without a record of those paths -- an updater older than PENDING_PAYLOAD installed
# them -- every payload path counts as changed.
restart_payload_readers() {
  local svc sources src rel path
  local -a paths=() ids=() services=()
  local -A restart=()
  if [[ -f "${PENDING_PAYLOAD}" ]]; then
    mapfile -t paths < <(sort -u "${PENDING_PAYLOAD}")
  else
    mapfile -t paths < <(awk '{ print $2 }' payload_manifest.txt)
  fi
  mapfile -t ids < <(docker compose ps -q)
  ((${#paths[@]} > 0 && ${#ids[@]} > 0)) || return 0
  while read -r svc sources; do
    for src in ${sources}; do
      for rel in "${paths[@]}"; do
        path="${INSTALL_DIR}/${rel}"
        if [[ "${path}" == "${src}" || "${path}" == "${src}/"* ]]; then
          restart["${svc}"]=1
        fi
      done
    done
  done < <(docker inspect --format \
    '{{index .Config.Labels "com.docker.compose.service"}}{{range .Mounts}}{{if eq .Type "bind"}} {{.Source}}{{end}}{{end}}' \
    "${ids[@]}")
  ((${#restart[@]} > 0)) || return 0
  mapfile -t services < <(printf '%s\n' "${!restart[@]}" | sort)
  docker compose restart --no-deps "${services[@]}"
  for svc in "${services[@]}"; do
    wait_healthy "${svc}"
  done
  echo "payload: restarted ${services[*]}, which mount a changed payload file."
}

# MCP sidecars ride the same timer. A service whose container does not exist is
# skipped on purpose: `up -d` must never START a surface the operator has not
# enabled, only refresh one that is already running.
update_sidecar() {
  local svc="$1" svc_before svc_after
  if [[ -z "$(docker compose ps -q "${svc}")" ]]; then
    echo "${svc}: not running here; skipped."
    return 0
  fi
  svc_before="$(container_image_id "${svc}")"
  # Tolerate an unpullable pin (a :local image, or a registry blip): the timer
  # must keep refreshing everything else and retry on its next tick.
  pull_retrying docker compose pull "${svc}" || {
    echo "${svc}: pull failed (local-only pin or registry unreachable); skipped."
    return 0
  }
  docker compose up -d --no-deps --pull missing "${svc}"
  wait_healthy "${svc}"
  svc_after="$(container_image_id "${svc}")"
  echo "${svc}: ${svc_before} -> ${svc_after}"
}

# Download only: a pulled tag leaves the running container on its old image until the apply.
pull_sidecar() {
  [[ -n "$(docker compose ps -q "$1")" ]] || return 0
  pull_retrying docker compose pull "$1" >/dev/null 2>&1 || echo "$1: pull failed (local-only pin or registry unreachable); skipped."
}

# GHCR stalls one request now and then: on the lab VM, 2026-10-10, five pulls ended in
# "timeout awaiting response headers" while the requests around them took 0.3 s. One more try
# keeps the image from waiting for the next tick, and keeps a pull main cannot skip from
# failing the whole tick.
pull_retrying() {
  "$@" && return 0
  sleep 10
  "$@"
}

image_id() {
  docker image inspect --format '{{.Id}}' "$1" 2>/dev/null
}

# Succeeds when container $1 runs other content than its tag $2 names now. On a multi-platform
# image store that is the platform manifest, which compose compares too: a republish of the same
# content moves the tag's index digest and keeps the manifest (compose#13636). Comparing indexes
# left whatsapp-mcp behind for good on the lab VM, 2026-10-14, and every idle tick re-applied
# the update for a container compose rightly kept. Elsewhere the image ID is the content digest.
runs_superseded_image() {
  local manifest='' platform=''
  read -r manifest platform < <(docker inspect --format \
    '{{with .ImageManifestDescriptor}}{{.Digest}}{{with .Platform}} {{.OS}}/{{.Architecture}}{{with .Variant}}/{{.}}{{end}}{{end}}{{end}}' \
    "$1" 2>/dev/null) || true
  if [[ -n "${platform}" ]]; then
    [[ "${manifest}" != "$(docker image inspect --platform "${platform}" --format '{{.Id}}' "$2" 2>/dev/null)" ]]
  else
    [[ "$(docker inspect --format '{{.Image}}' "$1" 2>/dev/null)" != "$(image_id "$2")" ]]
  fi
}

# Per-user boxes are aura's own containers, not compose services, and aura pulls a box image
# only when it is missing locally (DockerBackend.ensureImage): a tag already present is never
# refreshed, and an existing box restarts on its old image forever. So both tags are pulled
# here, and a box left on a superseded image is removed together with its egress sidecar --
# the volumes stay -- for aura to recreate on that identity's next tool call. The pair goes
# together because egress joins the box's network by container ID, and aura is restarted
# afterwards because its idle reaper still holds the removed containers' IDs.
pull_sandbox_images() {
  local box_image egress_image
  box_image="$(env_value AURA_SANDBOX_IMAGE)"
  egress_image="$(env_value AURA_SANDBOX_EGRESS_IMAGE)"
  [[ -n "${box_image}" && -n "${egress_image}" ]] || return 0
  if ! pull_retrying docker pull -q "${box_image}" >/dev/null || ! pull_retrying docker pull -q "${egress_image}" >/dev/null; then
    echo "sandbox: pull failed (local-only pin or registry unreachable); skipped."
  fi
}

# Prints every box whose container, or whose egress sidecar, runs content its tag no longer
# names: known while checking, so the cockpit can say so before anything is removed.
stale_boxes() {
  local box_image egress_image name egress
  box_image="$(env_value AURA_SANDBOX_IMAGE)"
  egress_image="$(env_value AURA_SANDBOX_EGRESS_IMAGE)"
  [[ -n "${box_image}" && -n "${egress_image}" ]] || return 0
  image_id "${box_image}" >/dev/null && image_id "${egress_image}" >/dev/null || return 0
  while read -r name; do
    [[ "${name}" == aura-box-* ]] || continue
    egress="aura-egress-${name#aura-box-}"
    if runs_superseded_image "${name}" "${box_image}" ||
      { docker inspect --format '{{.Id}}' "${egress}" >/dev/null 2>&1 &&
        runs_superseded_image "${egress}" "${egress_image}"; }; then
      echo "${name}"
    fi
  done < <(docker ps -a --filter name=aura-box- --format '{{.Names}}')
}

# aura mounts its MCP sidecars as it starts and cannot unregister a tool (D-104): one replaced by
# another image while it runs stays dead to it until aura restarts (lab VM, 2026-11-25: the PIM
# moved after aura, which kept 1 of its 29 tools). A sidecar counts when its image differs from
# MCP_RECORD, taken before the apply replaced any, and it was created after aura started: a boot
# creates every sidecar after aura (depends_on) but replaces none. One restart serves the boxes.
refresh_boxes_and_mounts() {
  local name svc image now created started='' removed=0
  local -a newer=()
  while read -r svc image <&3; do
    now="$(container_image_id "${svc}")"
    [[ "${image}" != missing && "${now}" != missing && "${now}" != "${image}" ]] || continue
    created="$(container_time "${svc}" Created)"
    [[ -n "${started}" ]] || started="$(container_time aura State.StartedAt)"
    ((created <= started)) || newer+=("${svc}")
  done 3<"${MCP_RECORD}"
  [[ -n "$(env_value AURA_SANDBOX_IMAGE)" && -n "$(env_value AURA_SANDBOX_EGRESS_IMAGE)" ]] ||
    echo "sandbox: no images pinned in .env; skipped."
  while read -r name; do
    [[ -n "${name}" ]] || continue
    docker rm -f "aura-egress-${name#aura-box-}" >/dev/null 2>&1 || true
    docker rm -f "${name}" >/dev/null
    echo "sandbox: ${name} ran a superseded image; removed for aura to recreate."
    removed=$((removed + 1))
  done < <(stale_boxes)
  ((${#newer[@]} == 0)) || echo "aura: restarting it to remount ${newer[*]}, replaced after it started."
  if ((removed > 0 || ${#newer[@]} > 0)); then
    docker compose restart aura
    wait_aura
  fi
  rm -f "${MCP_RECORD}"
}

apply_update() {
  local before after svc
  record_status applying
  trap 'on_apply_exit $?' EXIT
  before="$(container_image_id aura)"

  # The payload is installed BEFORE aura is replaced, so the new binary starts under the
  # compose file of its own commit. Keys move first, so the payload comes from the aura image
  # that will run. Re-executing hands the rest of this tick to the updater that payload
  # shipped; exec releases this process's lock as the new one takes it again.
  move_image_registry
  sync_payload "$(env_value AURA_IMAGE)"
  if [[ "${UPDATER_CHANGED}" == 1 && -z "${AURA_IMAGE_UPDATE_REEXEC:-}" ]]; then
    echo "payload: the updater changed; re-executing it."
    AURA_IMAGE_UPDATE_REEXEC=1 exec "${UPDATER_BIN}"
  fi
  relink_enabled_units
  retire_env_keys
  ensure_edge_sidecar_env

  # A pre-existing .env used to omit these keys forever, silently retaining dev.
  bash scripts/appliance_posture.sh .env

  record_mcp_sidecars

  # The tick already pulled every moving tag. `--pull missing` overrides the services'
  # `pull_policy: always`, so the apply never asks the registry again for an image it holds:
  # on 2026-10-10 a tick died inside `up` on whatsapp-mcp's second pull of the same tag.
  # aura reports ready only once its memory MCP is mounted, and that sidecar starts after aura:
  # on a stack that is down, aura alone never turned ready (lab VM, 2026-10-14), so the whole
  # stack comes up with it, as aura.service brings it up at boot.
  if [[ -n "$(docker compose ps -q arcadedb-mcp)" ]]; then
    docker compose up -d --pull missing aura
  else
    docker compose up -d --pull missing
  fi
  wait_aura

  after="$(container_image_id aura)"
  echo "aura: ${before} -> ${after}"
  # Provenance is checkable, not asserted: the edge image stamps VCS_REF, so the
  # running commit is read from the binary rather than trusted from the tag.
  docker compose exec -T aura aura version || true

  # A changed payload can move any service — a pin, a mount, a flag — so the whole stack is
  # brought to it the way aura.service brings it up at boot: enabled profiles only, and a
  # service is recreated only when its image or configuration differs.
  if [[ -f payload_manifest.txt ]] && ! cmp -s payload_manifest.txt "${APPLIED_MANIFEST}"; then
    docker compose up -d --pull missing
    wait_aura
    restart_payload_readers
    rm -f "${PENDING_PAYLOAD}"
    cp payload_manifest.txt "${APPLIED_MANIFEST}"
    echo "payload: the stack was brought up on the installed payload."
  fi

  # On a machine pinned to :local these skip via pull tolerance.
  for svc in "${SIDECARS[@]}"; do
    update_sidecar "${svc}"
  done

  refresh_boxes_and_mounts
  retire_pim
  retire_searxng

  # The images this apply superseded and orphaned volumes, once the stack runs on the new pins.
  remove_superseded_images
  remove_orphan_volumes
  image_id "$(env_value AURA_IMAGE)" >"$(update_dir)/applied-image" || true
  RUNNING_REV="$(image_revision "$(container_image_id aura)")"
  AVAILABLE_REV='' AVAILABLE_BUILT=0 PENDING_SINCE=0 APPLY_AT=0 DEADLINE=0 DEFERRED_UNTIL=0 DEFERRED_BY='' UPDATE_ERROR=''
  record_status current
  trap - EXIT
  echo "Aura image update completed; the appliance is healthy."
}

main() {
  local defaults="${AURA_DEFAULTS_FILE:-/etc/default/aura}"
  # shellcheck source=/dev/null
  [[ ! -f "${defaults}" ]] || source "${defaults}"
  INSTALL_DIR="${INSTALL_DIR:-/opt/aura}"
  LOCK_FILE="${AURA_IMAGE_UPDATE_LOCK:-/run/lock/aura-image-update.lock}"
  HEALTH_TIMEOUT_SECONDS="${AURA_IMAGE_UPDATE_HEALTH_TIMEOUT:-600}"
  UPDATER_BIN="${AURA_IMAGE_UPDATE_BIN:-/usr/local/sbin/aura-image-update.sh}"
  SYSTEMD_DIR="${AURA_SYSTEMD_DIR:-/etc/systemd/system}"

  exec 9>"${LOCK_FILE}"
  if ! flock -n 9; then
    echo "Another Aura image update is already running; skipping."
    exit 0
  fi

  cd "${INSTALL_DIR}"
  [[ -f compose.yaml ]] || {
    echo "Missing ${INSTALL_DIR}/compose.yaml" >&2
    exit 1
  }
  # shellcheck source=deploy/aura-update-consent.sh
  source "${CONSENT_LIB}"
  # shellcheck source=deploy/aura-image-home.sh
  source "${IMAGE_HOME_LIB}"
  # shellcheck source=deploy/aura-health.sh
  source "${HEALTH_LIB}"
  ensure_update_channel

  # Downloading changes nothing that runs, so it happens on every tick and "update now" only
  # waits for the restart. aura, aura-migrate and garage-bootstrap share ${AURA_IMAGE}: the
  # migrator must run the binary it migrates for.
  local svc
  remove_superseded_images
  pull_retrying docker compose pull aura aura-migrate garage-bootstrap
  for svc in "${SIDECARS[@]}"; do
    pull_sidecar "${svc}"
  done
  pull_sandbox_images
  fetch_image_homes

  # An updater that re-executed itself mid-apply carries on: the decision was already made.
  if [[ -n "${AURA_IMAGE_UPDATE_REEXEC:-}" ]]; then
    load_status
  elif ! decide_update; then
    rerun_if_asked_meanwhile
    return 0
  fi
  apply_update
  rerun_if_asked_meanwhile
}

# Sourcing defines the functions and stops, so scripts/aura_image_update_test.sh can drive
# them one at a time; executing the file runs a tick.
[[ "${BASH_SOURCE[0]}" != "$0" ]] || main "$@"
