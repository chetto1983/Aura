#!/usr/bin/env bash
#
# A machine that stops while the updater installs a payload. The updater itself is installed last, so
# from then on every tick is the older updater with some of this commit's files, and only its next
# install can mend that. The updater and the files are those of the last commit before the CRM's
# cutover, taken from git; docker is a stub, and the payload the image carries is the working tree.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
before=998c4076c
if ! git -C "$repo_root" cat-file -e "$before^{commit}" 2>/dev/null; then
  echo "git does not reach $before here (a shallow clone?): not run"
  [[ -z "${CI:-}" ]] || exit 1
  exit 77
fi
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

mkdir "$fixture"/{before,payload,systemd}
while read -r _ rel; do
  mkdir -p "$fixture/before/$(dirname "$rel")" "$fixture/payload/$(dirname "$rel")"
  git -C "$repo_root" show "$before:$rel" >"$fixture/before/$rel" 2>/dev/null || rm "$fixture/before/$rel"
  cp "$repo_root/$rel" "$fixture/payload/$rel"
done <"$repo_root/scripts/payload_manifest.txt"
# Of the working tree, whose manifest is written only once the files it lists are committed.
(cd "$fixture/payload" && find . -type f -printf '%P\n' | sort | xargs sha256sum >"$fixture/manifest" && mv "$fixture/manifest" payload_manifest.txt)
mapfile -t changed < <(cd "$fixture/payload" && while read -r _ rel; do cmp -s "$rel" "$fixture/before/$rel" || echo "$rel"; done <payload_manifest.txt)
[[ " ${changed[*]} " == *' deploy/aura-update-consent.sh '* ]] || fail "no library differs since $before: ${changed[*]}"

export AURA_DEFAULTS_FILE="$fixture/defaults" AURA_SYSTEMD_DIR="$fixture/systemd"
: >"$AURA_DEFAULTS_FILE"

# The older updater alone: this commit's would define for it what it does not have.
# shellcheck source=/dev/null
source "$fixture/before/deploy/aura-image-update.sh"
flock() { :; }
sleep() { :; }
systemctl() { :; }
# The first thing the older updater does with a new one; run for real it would reach the real docker.
exec() { (($# == 0)) || { echo "re-executed $1" && exit 0; }; }
# As the real one does, it knows only the services of the compose.yaml that is installed by then.
docker() {
  local svc
  case "$*" in
    'compose ps -q '* | 'compose ps -aq '* | 'compose pull '*)
      for svc in "${@:3}"; do
        [[ "$svc" == -* ]] || grep -qx "  $svc:" compose.yaml || { echo "no such service: $svc" >&2 && return 1; }
      done
      [[ "$*" != 'compose ps -q aura' ]] || echo aura-id
      ;;
    'create '*) [[ ! -e no-create ]] || { echo 'no space left on device' >&2 && return 1; }; echo payload-id ;;
    'cp payload-id:'*) cp -r "$fixture/payload/." "$3" ;;
    'rm -f payload-id') ;;
    'inspect --format {{.Image}} aura-id' | 'image inspect --format {{.Id}} '*/aura:edge) echo sha256:new ;;
    'image inspect --format {{.Created}} '*) echo 2026-12-30T10:00:00Z ;;
    'image inspect --format {{index .Config.Labels "org.opencontainers.image.revision"}} '*) echo 0123456789abcdef ;;
    'compose config --images') echo ghcr.io/chetto1983/aura:edge ;;
    'images --no-trunc --format {{.Repository}} {{.Tag}} {{.ID}}' | 'image prune --force') ;;
    *) echo "docker $*" >>unexpected ;;
  esac
}

# halfway <n>: the machine stopped after the first n files, and started again on the new aura image.
halfway() {
  export INSTALL_DIR="$fixture/halfway-$1$2" AURA_IMAGE_UPDATE_LOCK="$fixture/lock" AURA_IMAGE_UPDATE_BIN="$fixture/updater-$1$2"
  mkdir -p "$INSTALL_DIR/update"
  cp -r "$fixture/before/." "$INSTALL_DIR"
  cp "$fixture/before/deploy/aura-image-update.sh" "$AURA_IMAGE_UPDATE_BIN"
  cd "$INSTALL_DIR"
  local rel
  for rel in "${changed[@]:0:$1}"; do install -D "$fixture/payload/$rel" "$rel"; done
  echo AURA_IMAGE=ghcr.io/chetto1983/aura:edge >.env
  echo state=applying >update/status
  echo sha256:old >update/applied-image
}
tick() {
  set +e
  (
    set -e
    main
  ) >out 2>&1
  status=$?
  set -e
  [[ ! -e unexpected ]] || fail "the older updater also asked docker for: $(sort -u unexpected)"
}

for ((n = 0; n <= ${#changed[@]}; n++)); do
  (
    halfway "$n" ''
    tick
    [[ "$status" == 0 ]] && grep -qx "re-executed $AURA_IMAGE_UPDATE_BIN" out ||
      fail "stopped after $n files (${changed[*]:0:n}), the older updater did not hand over (exit $status): $(cat out)"
    cmp -s "$AURA_IMAGE_UPDATE_BIN" "$repo_root/deploy/aura-image-update.sh" || fail "stopped after $n files: the new updater was not installed"
    for rel in "${changed[@]}"; do cmp -s "$rel" "$fixture/payload/$rel" || fail "stopped after $n files: $rel was not installed"; done
    halfway "$n" -again
    touch no-create
    tick
    [[ "$status" != 0 && "$(sed -n 's/^state=//p' update/status)" == failed ]] ||
      fail "stopped after $n files, an install that fails again recorded: $(cat update/status out)"
  )
done
echo "ok: a machine that stopped after any of the ${#changed[@]} files of a payload installs the rest and the new updater"
