#!/usr/bin/env bash
# Puts the committed HEAD on the lab VM without a push, so a plan's task gets its VM E2E in
# minutes instead of waiting for CI and the edge image; the push happens once, when every task
# of the plan is done (operator, 2026-12-16).
#
#   bash scripts/lab_vm_deploy.sh aura|ingest|all [service...]   (run in WSL; not executable)
#   bash scripts/lab_vm_deploy.sh memory|memory-back|crm|crm-back
#
# service... are compose services the commit adds or changes: each is brought up from the
# commit's compose.yaml, which every lab deploy uses in place of the installed one.
# aura    rebuilds cmd/aura, runs the migrations with it (aura-migrate), restarts aura.
# ingest  rebuilds the ingest's three Go programs and copies services/ingest, restarts aura-ingest.
# memory  rebuilds cmd/arcadedb-mcp and restarts the memory's sidecar alone. The swap is kept in
#         /opt/aura/lab/compose.memory.yaml, which every later lab deploy reads.
# memory-back  removes that file and brings the published sidecar back up.
# crm     rebuilds cmd/aura-crm and restarts the CRM alone, then aura, which reads a server's tools
#         when it mounts it. The swap is kept in /opt/aura/lab/compose.crm.yaml.
# crm-back     removes that file, brings the published CRM back up and restarts aura.
#
# memory, crm and the two ways back leave the images of aura and aura-ingest and the lab's
# compose.yaml to the session that put them there; compose.yaml is copied only when the lab has none.
#
# Each image but the CRM's is a child of the image the VM runs, with only those files replaced, so
# the Python dependencies and the rest of the payload stay the VM's. The cockpit inside the aura
# binary is the committed internal/webui/dist: a warning says when web/src is newer.
# A file deleted from services/ingest stays in the image; rebuild from the edge image for that.
# The VM's updater replaces these images with the next edge image it pulls.
#
# The VM's address and login come from ~/.config/aura/lab-vm.env (AURA_LAB_VM_HOST,
# AURA_LAB_VM_USER, AURA_LAB_VM_PASSWORD), never from this repository.
set -euo pipefail

target=${1:-}
usage() { echo "usage: $0 aura|ingest|all [service...] | memory|memory-back|crm|crm-back" >&2; exit 2; }
case "$target" in
aura | ingest | all) shift ;;
memory | memory-back | crm | crm-back) [ $# -eq 1 ] || usage; shift ;;
*) usage ;;
esac
services=$*

config=${AURA_LAB_VM_CONFIG:-$HOME/.config/aura/lab-vm.env}
# shellcheck disable=SC1090
[ -f "$config" ] && . "$config"
: "${AURA_LAB_VM_HOST:?set it in $config}" "${AURA_LAB_VM_USER:?set it in $config}" "${AURA_LAB_VM_PASSWORD:?set it in $config}"
export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH"

repo=$(git -C "$(dirname "$0")/.." rev-parse --show-toplevel)
rev=$(git -C "$repo" rev-parse HEAD)
short=${rev:0:9}
dist_rev=$(git -C "$repo" log -1 --format=%H -- internal/webui/dist)
if ! git -C "$repo" diff --quiet "$dist_rev" "$rev" -- web/src; then
  echo "warning: web/src changed after internal/webui/dist was built; this cockpit is older" >&2
fi

# A WSL-native copy of the commit: the shared checkout may hold other sessions' edits.
# One folder per run: two sessions deploying at once must not empty each other's.
build=$(mktemp -d "$HOME/aura-lab-build.XXXXXX")
trap 'rm -rf "$build"' EXIT
mkdir -p "$build/src" "$build/out"
git -C "$repo" archive "$rev" | tar -x -C "$build/src"
(
  cd "$build/src"
  export CGO_ENABLED=0 GOOS=linux
  if [ "$target" = aura ] || [ "$target" = all ]; then
    go build -trimpath -ldflags "-s -w -X main.commit=$rev" -o "$build/out/aura" ./cmd/aura
  fi
  if [ "$target" = ingest ] || [ "$target" = all ]; then
    for name in aura-filecard aura-media-index aura-ingest-supervisor; do
      go build -trimpath -ldflags "-s -w" -o "$build/out/ingest-bin/$name" "./cmd/$name"
    done
    cp -r services/ingest "$build/out/ingest"
  fi
  if [ "$target" = memory ]; then
    go build -trimpath -ldflags "-s -w" -o "$build/out/arcadedb-mcp" ./cmd/arcadedb-mcp
  fi
  if [ "$target" = crm ]; then
    go build -trimpath -ldflags "-s -w" -o "$build/out/aura-crm" ./cmd/aura-crm
    # The image's last stage, with the binary taken from beside it instead of from the first one.
    sed -n '/^FROM alpine/,$p' docker/aura-crm/Dockerfile | sed 's|--from=build \(.*\) /out/|\1 |' >"$build/out/Dockerfile.crm"
    # The lab's compose.yaml may be older than the CRM's rewrite in Go, whose settings and
    # volume !override and !reset drop.
    cat >"$build/out/compose.crm.yaml" <<OVERLAY
services:
  aura-crm:
    image: aura-crm-go:lab-$short
    pull_policy: never
    environment: !override
      AURA_CRM_DB_URL: postgres://aura_crm@postgres:5432/aura_crm?sslmode=disable
      AURA_CRM_DB_PASSWORD: \${AURA_CRM_DB_PASSWORD:-}
      AURA_CRM_ISSUER: http://127.0.0.1:9080
      AURA_CRM_JWKS_URL: http://aura:9080/oauth/jwks
      AURA_CRM_AUDIENCES: http://aura-crm:8080/mcp,http://127.0.0.1:8098/mcp
      AURA_CRM_BASE_URL: http://aura-crm:8080
      # Whoever deploys here has a dump of the lab's database.
      AURA_CRM_COPIED: "1"
      AURA_CRM_APP_KEY: \${AURA_CRM_APP_KEY:-}
      AWS_ENDPOINT: http://garage:3900
      AWS_DEFAULT_REGION: \${AURA_OBJECTSTORE_REGION:-garage}
      AWS_BUCKET: \${AURA_CRM_OBJECTSTORE_BUCKET:-aura-crm}
      AWS_ACCESS_KEY_ID: \${AURA_CRM_OBJECTSTORE_ACCESS_KEY:-}
      AWS_SECRET_ACCESS_KEY: \${AURA_CRM_OBJECTSTORE_SECRET_KEY:-}
      AURA_CRM_TIMEZONE: Europe/Rome
    volumes: !reset []
    healthcheck:
      test: ["CMD", "wget", "--spider", "-q", "-T", "3", "http://127.0.0.1:8080/health"]
OVERLAY
  fi
)

cp "$build/src/compose.yaml" "$build/out/compose.yaml"

export SSHPASS=$AURA_LAB_VM_PASSWORD
ssh_opts=(-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
remote_dir=/tmp/aura-lab-$short
login=$AURA_LAB_VM_USER@$AURA_LAB_VM_HOST
sshpass -e ssh "${ssh_opts[@]}" "$login" "rm -rf $remote_dir && mkdir -p $remote_dir"
sshpass -e scp -q -r "${ssh_opts[@]}" "$build/out/." "$login:$remote_dir/"

# The password travels on stdin with the script, never in a command line.
{
  printf 'PW=%q\nTARGET=%q\nREV=%q\nSHORT=%q\nDIR=%q\nSERVICES=%q\n' \
    "$AURA_LAB_VM_PASSWORD" "$target" "$rev" "$short" "$remote_dir" "$services"
  cat <<'REMOTE'
set -euo pipefail
# Without it a failure inside $(child ...) goes on, and the tag of an image never built comes out.
shopt -s inherit_errexit
S() { printf '%s\n' "$PW" | sudo -S -p '' "$@"; }
overlay=/opt/aura/lab/compose.lab.yaml
stack=/opt/aura/lab/compose.yaml
memory_overlay=/opt/aura/lab/compose.memory.yaml
crm_overlay=/opt/aura/lab/compose.crm.yaml
# A listing that fails stops the run: read as "absent", it would drop another session's file.
lab_has() { # file name
  local files
  files=$(S ls /opt/aura/lab) || exit 1
  grep -qxF "$1" <<<"$files"
}
# Each overlay names only the services its target swapped, so a session deploying aura keeps
# the sidecar another one put there.
compose() {
  local files=(-f "$stack" -f /opt/aura/compose.cpu.yaml) name
  for name in lab memory crm; do
    if lab_has "compose.$name.yaml"; then files+=(-f "/opt/aura/lab/compose.$name.yaml"); fi
  done
  S docker compose -p aura --project-directory /opt/aura "${files[@]}" "$@"
}
# The image a lab child is built FROM: the one this lab image was built from, else the running one.
lab_base() {
  local base
  base=$(S docker inspect -f '{{index .Config.Labels "aura.lab.base"}}' "$(S docker inspect -f '{{.Config.Image}}' "$1")" 2>/dev/null || true)
  # Gone too when the prune below took it: a base that is a lab image itself carries the label.
  if [ -z "$base" ] || ! S docker image inspect "$base" >/dev/null 2>&1; then
    base=$(S docker inspect -f '{{.Image}}' "$1")
  fi
  echo "$base"
}
child() { # container, repository, Dockerfile body -> prints the new tag
  local base tag=$2:lab-$SHORT
  base=$(lab_base "$1")
  S docker tag "$base" "$2:lab-base"
  printf 'FROM %s:lab-base\n%s\nLABEL aura.lab.base=%s org.opencontainers.image.revision=%s\n' \
    "$2" "$3" "$base" "$REV" > "$DIR/Dockerfile.$1"
  S docker build -q -f "$DIR/Dockerfile.$1" -t "$tag" "$DIR" >/dev/null
  echo "$tag"
}
wait_healthy() { # container
  local health
  for _ in $(seq 1 80); do
    health=$(S docker inspect -f '{{.State.Health.Status}}' "$1" 2>/dev/null || echo none)
    [ "$health" = healthy ] && break
    sleep 5
  done
  echo "$1 health=$health image=$(S docker inspect -f '{{.Config.Image}}' "$1")"
  [ "$health" = healthy ]
}
deploy_memory() {
  local image
  S mkdir -p /opt/aura/lab
  lab_has compose.yaml || S cp "$DIR/compose.yaml" "$stack"
  if [ "$TARGET" = memory ]; then
    image=$(child aura-arcadedb-mcp aura-arcadedb-mcp \
      'COPY --chmod=0755 arcadedb-mcp /usr/local/bin/arcadedb-mcp')
    printf 'services:\n  arcadedb-mcp:\n    image: %s\n' "$image" > "$DIR/compose.memory.yaml"
    S cp "$DIR/compose.memory.yaml" "$memory_overlay"
    compose up -d --no-deps --pull never arcadedb-mcp 2>&1 | tail -1
  else
    S rm -f "$memory_overlay"
    compose up -d --no-deps --pull missing arcadedb-mcp 2>&1 | tail -1
  fi
  wait_healthy aura-arcadedb-mcp || { S docker logs --tail 20 aura-arcadedb-mcp; exit 1; }
}
deploy_crm() {
  S mkdir -p /opt/aura/lab
  lab_has compose.yaml || S cp "$DIR/compose.yaml" "$stack"
  if [ "$TARGET" = crm ]; then
    S docker build -q -f "$DIR/Dockerfile.crm" -t "aura-crm-go:lab-$SHORT" \
      --label aura.lab.base=alpine --label "org.opencontainers.image.revision=$REV" "$DIR" >/dev/null
    # Read by Compose before it takes its place: every later lab deploy reads it too.
    S docker compose -p aura --project-directory /opt/aura -f "$stack" -f /opt/aura/compose.cpu.yaml \
      -f "$DIR/compose.crm.yaml" config -q
    S cp "$DIR/compose.crm.yaml" "$crm_overlay"
    compose up -d --no-deps --pull never aura-crm 2>&1 | tail -1
  else
    S rm -f "$crm_overlay"
    compose up -d --no-deps --pull missing aura-crm 2>&1 | tail -1
  fi
  wait_healthy aura-crm || { S docker logs --tail 20 aura-crm; exit 1; }
  # Restarted and not brought up: its image belongs to the session that put it there.
  S docker restart aura >/dev/null
  wait_healthy aura
}
deploy_aura_and_ingest() {
  aura_image=$(S docker inspect -f '{{.Config.Image}}' aura)
  ingest_image=$(S docker inspect -f '{{.Config.Image}}' aura-ingest)
  echo "running: aura=$aura_image aura-ingest=$ingest_image"
  if [ "$TARGET" != ingest ]; then
    aura_image=$(child aura aura 'COPY --chmod=0755 aura /usr/local/bin/aura')
  fi
  if [ "$TARGET" != aura ]; then
    ingest_image=$(child aura-ingest aura-ingest \
      "COPY --chmod=0755 ingest-bin/ /usr/local/bin/
COPY ingest /app/ingest")
  fi
  printf 'services:\n  aura:\n    image: %s\n  aura-migrate:\n    image: %s\n  aura-ingest:\n    image: %s\n' \
    "$aura_image" "$aura_image" "$ingest_image" > "$DIR/compose.lab.yaml"
  S mkdir -p /opt/aura/lab
  S cp "$DIR/compose.lab.yaml" "$overlay"
  S cp "$DIR/compose.yaml" "$stack"
  for service in $SERVICES; do
    compose up -d --no-deps --pull missing "$service" 2>&1 | tail -1
  done

  if [ "$TARGET" != ingest ]; then
    compose up -d --no-deps --pull never aura-migrate >/dev/null 2>&1
    code=$(S docker wait aura-migrate)
    echo "aura-migrate exit=$code"
    [ "$code" = 0 ] || { S docker logs --tail 20 aura-migrate; exit 1; }
    compose up -d --no-deps --pull never aura 2>&1 | tail -1
    wait_healthy aura || true
  fi
  if [ "$TARGET" != aura ]; then
    compose up -d --no-deps --pull never aura-ingest 2>&1 | tail -1
    sleep 10
    echo "aura-ingest state=$(S docker inspect -f '{{.State.Status}}' aura-ingest) image=$ingest_image"
  fi
}
case "$TARGET" in
memory | memory-back) deploy_memory ;;
crm | crm-back) deploy_crm ;;
*) deploy_aura_and_ingest ;;
esac
# Every run leaves an image and its build cache behind: by 2026-12-18 they had filled the VM's
# disk to 97%. A lab image no container uses goes after an hour, so a session that has just
# built one keeps it. The build cache goes at once: it holds copies of binaries that change at every
# deploy, and had grown to 8.7 GB in a day by 2026-12-30.
S docker image prune -a -f --filter label=aura.lab.base --filter until=1h | tail -1
S docker builder prune -af | tail -1
rm -rf "$DIR"
REMOTE
} | sshpass -e ssh "${ssh_opts[@]}" "$login" "bash -s"
