#!/usr/bin/env bash
#
# Drives deploy/aura-image-update.sh's image reclaim against a stubbed docker: an image a compose
# pin superseded is removed, on whatever registry and whether tagged or not, an image a pin still
# names is kept, and a removal docker refuses is reported, never fatal.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

calls="$fixture/calls.log"
# shellcheck source=/dev/null
source "$repo_root/deploy/aura-image-update.sh"
# A host whose .env pins no sandbox images.
INSTALL_DIR="$fixture/opt/aura"
mkdir -p "$INSTALL_DIR"

# A pin change leaves the previous image behind, and `docker image prune` never reclaims it, so
# every llama.cpp bump would leave hundreds of MB. Same-repository images that no compose pin
# names are removed; one a container still uses is refused by docker, kept and said so.
# The SearXNG pin moved from Docker Hub to ghcr.io (2026-10-07): the Docker Hub tags it
# supersedes are the same image under another registry and must go too.
# With the containerd image store a digest pin (repo:tag@sha256:...) is stored UNTAGGED, listed
# as repo <none>, and `docker rmi repo:<none>` is an invalid reference: such an image goes by its
# ID. Measured on the lab VM (2026-10-11): 8 superseded pins, about 6 GB, the disk at 99%.
local_images=(
  "ghcr.io/ggml-org/llama.cpp server-vulkan-b10951 sha256:llama-new"
  "ghcr.io/ggml-org/llama.cpp server-vulkan sha256:llama-old"
  "ghcr.io/ggml-org/llama.cpp server-cuda-b10884 sha256:llama-in-use"
  "ghcr.io/searxng/searxng 2026.10.4-d48c4b555 sha256:searx-new"
  "searxng/searxng 2026.9.13-d4ce87c23 sha256:searx-hub"
  "searxng/searxng 2026.7.26-b060c780d sha256:searx-old"
  "hwdsl2/whisper-server latest sha256:whisper"
  "ghcr.io/hwdsl2/other-whisper latest sha256:other-whisper"
  "grafana/grafana <none> sha256:grafana-new"
  "grafana/grafana <none> sha256:grafana-old"
  "ghcr.io/chetto1983/aura edge sha256:aura"
  "ghcr.io/chetto1983/aura-sandbox edge sha256:box"
  "<none> <none> sha256:dangling"
)
compose_images=(
  ghcr.io/ggml-org/llama.cpp:server-vulkan-b10951
  ghcr.io/searxng/searxng:2026.10.4-d48c4b555
  hwdsl2/whisper-server:latest@sha256:whisper
  grafana/grafana:13.2.3@sha256:grafana-new
  ghcr.io/chetto1983/aura:edge
)
local_image_id() {
  local repo tag id
  for line in "${local_images[@]}"; do
    read -r repo tag id <<<"$line"
    [[ "$repo:$tag" != "$1" ]] || { echo "$id"; return 0; }
  done
  return 1
}
docker() {
  echo "docker $*" >>"$calls"
  case "$1 ${2:-}" in
    "compose config") printf '%s\n' "${compose_images[@]}" ;;
    "image inspect")
      # With the containerd image store an image's Id is the digest a pin names.
      local ref="${*: -1}"
      case "$ref" in
        *@sha256:*) echo "sha256:${ref##*@sha256:}" ;;
        *) local_image_id "$ref" ;;
      esac
      ;;
    "images --no-trunc")
      local format="${*: -1}" line repo tag id out
      for line in "${local_images[@]}"; do
        read -r repo tag id <<<"$line"
        out="${format//'{{.Repository}}'/$repo}"
        out="${out//'{{.Tag}}'/$tag}"
        echo "${out//'{{.ID}}'/$id}"
      done
      ;;
    "rmi "*)
      [[ "$2" != *'<none>'* ]] || { echo "Error response from daemon: invalid reference format" >&2; return 1; }
      [[ "$2" != "ghcr.io/ggml-org/llama.cpp:server-cuda-b10884" ]] || {
        echo "Error response from daemon: conflict: image is being used by running container" >&2
        return 1
      }
      ;;
    "image prune") echo "Error response from daemon: a prune operation is already running" >&2; return 1 ;;
    *) fail "unexpected docker $*" ;;
  esac
}
: >"$calls"
remove_superseded_images >"$fixture/images.out" || fail "a refused removal or prune failed the tick"
removed="$(sed -n 's/^docker rmi //p' "$calls" | LC_ALL=C sort | tr '\n' ' ')"
[[ "$removed" == "ghcr.io/ggml-org/llama.cpp:server-cuda-b10884 ghcr.io/ggml-org/llama.cpp:server-vulkan searxng/searxng:2026.7.26-b060c780d searxng/searxng:2026.9.13-d4ce87c23 sha256:grafana-old " ]] ||
  fail "removal attempts were: $removed"
grep -q 'server-vulkan superseded' "$fixture/images.out" || fail "a removed image was not reported"
grep -q 'grafana/grafana sha256:grafana-old superseded' "$fixture/images.out" ||
  fail "a removed untagged image was not reported by repository and ID: $(cat "$fixture/images.out")"
! grep -q 'server-cuda-b10884 superseded' "$fixture/images.out" || fail "an image docker refused was reported as removed"
grep -q 'server-cuda-b10884 kept: .*being used by running container' "$fixture/images.out" ||
  fail "an image docker refused was not reported with docker's reason: $(cat "$fixture/images.out")"
echo "ok: images no pin names any more are removed, untagged ones by ID, and a refusal is reported"

# A moving tag leaves the build it named with neither repository nor tag, so no pin matches it. It
# goes with the superseded ones on every tick, not only after an apply: measured on the lab VM
# (2026-12-23), an update that waited for consent left 45 of them, and the full disk stopped Postgres.
[[ "$(tail -1 "$calls")" == "docker image prune --force" ]] ||
  fail "the builds a moving tag left behind were not pruned: $(tail -1 "$calls")"
echo "ok: the builds a moving tag left behind go with them"

# After the bridge moved a host, the ghcr copy of every image is superseded by its GitLab pin:
# the two homes are one repository to the cleanup. The box images live in .env, not compose,
# and are pinned the same way. A ghcr name on the same image ID as its pin (whisper keeps its
# digest) is skipped like any pinned image.
[[ "$(image_repository registry.gitlab.com/chetto1983/aura/aura-caddy:edge)" == "$(image_repository ghcr.io/chetto1983/aura-caddy:edge)" ]] ||
  fail "the two homes are two repositories: $(image_repository registry.gitlab.com/chetto1983/aura/aura-caddy:edge)"
[[ "$(image_repository registry.gitlab.com/chetto1983/aura/aura:edge)" == chetto1983/aura ]] ||
  fail "the GitLab aura is $(image_repository registry.gitlab.com/chetto1983/aura/aura:edge)"
(
  INSTALL_DIR="$fixture/bridge-images"
  mkdir -p "$INSTALL_DIR"
  printf '%s\n' AURA_SANDBOX_IMAGE=registry.gitlab.com/chetto1983/aura/aura-sandbox:edge \
    AURA_SANDBOX_EGRESS_IMAGE=registry.gitlab.com/chetto1983/aura/aura-egress:edge >"$INSTALL_DIR/.env"
  local_images=(
    "registry.gitlab.com/chetto1983/aura/aura-caddy edge sha256:caddy-new"
    "ghcr.io/chetto1983/aura-caddy edge sha256:caddy-old"
    "registry.gitlab.com/chetto1983/aura/aura-sandbox edge sha256:box-new"
    "ghcr.io/chetto1983/aura-sandbox edge sha256:box-old"
    "registry.gitlab.com/chetto1983/aura/aura-egress edge sha256:egress-new"
    "ghcr.io/chetto1983/aura-egress edge sha256:egress-old"
    "registry.gitlab.com/chetto1983/aura/aura-whisper-server <none> sha256:c6c6"
    "ghcr.io/chetto1983/aura-whisper-server <none> sha256:c6c6"
    "aura-sandbox lab-browser-sidecar-20261011-03 sha256:lab-box"
  )
  compose_images=(
    registry.gitlab.com/chetto1983/aura/aura-caddy:edge
    registry.gitlab.com/chetto1983/aura/aura-whisper-server:2026.10.08.1056@sha256:c6c6
  )
  : >"$calls"
  remove_superseded_images >"$fixture/bridge-images.out"
  removed="$(sed -n 's/^docker rmi //p' "$calls" | LC_ALL=C sort | tr '\n' ' ')"
  [[ "$removed" == "ghcr.io/chetto1983/aura-caddy:edge ghcr.io/chetto1983/aura-egress:edge ghcr.io/chetto1983/aura-sandbox:edge " ]] ||
    fail "after the bridge, removal attempts were: $removed"
)
echo "ok: after a move the ghcr copies are superseded by their GitLab pins, the box images too"
