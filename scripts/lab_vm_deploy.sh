#!/usr/bin/env bash
# Puts the committed HEAD on the lab VM without a push, so a plan's task gets its VM E2E in
# minutes instead of waiting for CI and the edge image; the push happens once, when every task
# of the plan is done (operator, 2026-12-16).
#
#   bash scripts/lab_vm_deploy.sh aura|ingest|all [service...]   (run in WSL; not executable)
#
# service... are compose services the commit adds or changes: each is brought up from the
# commit's compose.yaml, which every lab deploy uses in place of the installed one.
# aura    rebuilds cmd/aura, runs the migrations with it (aura-migrate), restarts aura.
# ingest  rebuilds cmd/aura-ingest-supervisor and copies services/ingest, restarts aura-ingest.
#
# Each image is a child of the image the VM runs, with only those files replaced, so the
# Python dependencies and the rest of the payload stay the VM's. The cockpit inside the aura
# binary is the committed internal/webui/dist: a warning says when web/src is newer.
# A file deleted from services/ingest stays in the image; rebuild from the edge image for that.
# The VM's updater replaces these images with the next edge image it pulls.
#
# The VM's address and login come from ~/.config/aura/lab-vm.env (AURA_LAB_VM_HOST,
# AURA_LAB_VM_USER, AURA_LAB_VM_PASSWORD), never from this repository.
set -euo pipefail

target=${1:-}
case "$target" in aura | ingest | all) ;; *) echo "usage: $0 aura|ingest|all [service...]" >&2; exit 2 ;; esac
shift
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
build=$HOME/aura-lab-build
rm -rf "$build" && mkdir -p "$build/src" "$build/out"
git -C "$repo" archive "$rev" | tar -x -C "$build/src"
(
  cd "$build/src"
  export CGO_ENABLED=0 GOOS=linux
  if [ "$target" != ingest ]; then
    go build -trimpath -ldflags "-s -w -X main.commit=$rev" -o "$build/out/aura" ./cmd/aura
  fi
  if [ "$target" != aura ]; then
    go build -trimpath -o "$build/out/aura-ingest-supervisor" ./cmd/aura-ingest-supervisor
    cp -r services/ingest "$build/out/ingest"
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
S() { printf '%s\n' "$PW" | sudo -S -p '' "$@"; }
overlay=/opt/aura/lab/compose.lab.yaml
stack=/opt/aura/lab/compose.yaml
compose() {
  S docker compose -p aura --project-directory /opt/aura -f "$stack" \
    -f /opt/aura/compose.cpu.yaml -f "$overlay" "$@"
}
# The image a lab child is built FROM: the one this lab image was built from, else the running one.
lab_base() {
  local base
  base=$(S docker inspect -f '{{index .Config.Labels "aura.lab.base"}}' "$(S docker inspect -f '{{.Config.Image}}' "$1")" 2>/dev/null || true)
  [ -n "$base" ] || base=$(S docker inspect -f '{{.Image}}' "$1")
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
aura_image=$(S docker inspect -f '{{.Config.Image}}' aura)
ingest_image=$(S docker inspect -f '{{.Config.Image}}' aura-ingest)
echo "running: aura=$aura_image aura-ingest=$ingest_image"
if [ "$TARGET" != ingest ]; then
  aura_image=$(child aura aura 'COPY --chmod=0755 aura /usr/local/bin/aura')
fi
if [ "$TARGET" != aura ]; then
  ingest_image=$(child aura-ingest aura-ingest \
    "COPY --chmod=0755 aura-ingest-supervisor /usr/local/bin/aura-ingest-supervisor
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
  for _ in $(seq 1 80); do
    health=$(S docker inspect -f '{{.State.Health.Status}}' aura 2>/dev/null || echo none)
    [ "$health" = healthy ] && break
    sleep 5
  done
  echo "aura health=$health image=$aura_image"
fi
if [ "$TARGET" != aura ]; then
  compose up -d --no-deps --pull never aura-ingest 2>&1 | tail -1
  sleep 10
  echo "aura-ingest state=$(S docker inspect -f '{{.State.Status}}' aura-ingest) image=$ingest_image"
fi
# Every run leaves an image and its build cache behind: by 2026-12-18 they had filled the VM's
# disk to 97%. A lab image no container uses goes after an hour, so a session that has just
# built one keeps it; the build cache goes after a day (operator, 2026-12-18).
S docker image prune -a -f --filter label=aura.lab.base --filter until=1h | tail -1
S docker builder prune -f --filter until=24h | tail -1
rm -rf "$DIR"
REMOTE
} | sshpass -e ssh "${ssh_opts[@]}" "$login" "bash -s"
