#!/usr/bin/env bash
#
# Points a channel's tag (release, edge or rehearsal) at the eight images of one run:
#
#   REGISTRY=ghcr.io/<owner> scripts/move_images.sh <tag of the run> <channel> <commit>
#
# An installation follows the channel's tag, so nothing moves until all eight images exist under
# the run's tag and were built from its commit, and aura, the one the updater acts on, moves last.
# They used to move one by one as each build finished, aura first. Measured 2026-09-27 on the lab
# VM: the run for 148707f was cancelled after its first build, the updater applied that aura, and
# the boxes still ran a sandbox image without agent-browser, so the browser recipe died at its
# handshake. A run that stops half way is ended by running it again.
set -euo pipefail

IMAGES=(aura-caddy aura-cloudflared aura-ingest aura-crm aura-sandbox aura-egress aura-arcadedb-mcp aura)

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tag="${1:?the tag of the run}" channel="${2:?the channel}" commit="${3:?the commit}"
case "$channel" in
  release | edge | rehearsal) ;;
  *)
    echo "move-images: no channel is called $channel" >&2
    exit 1
    ;;
esac

# The commits an image says it was built from: one, unless its platforms differ. `.Image` is one
# config, or one per platform for an image published for several.
# https://docs.docker.com/reference/cli/docker/buildx/imagetools/inspect/#format
commits_of() {
  docker buildx imagetools inspect "$1" --format '{{json .Image}}' |
    jq -r '[if has("config") then . else .[] end
      | .config.Labels["org.opencontainers.image.revision"] // "unknown"] | unique | join(" ")'
}

faults=0
for image in "${IMAGES[@]}"; do
  ref="$REGISTRY/$image:$tag"
  if ! built_from="$(commits_of "$ref")"; then
    echo "move-images: $ref cannot be read" >&2
    faults=1
  elif [[ "$built_from" != "$commit" ]]; then
    echo "move-images: $ref was built from $built_from, not from $commit" >&2
    faults=1
  fi
done
((faults == 0)) || exit 1

if [[ "$channel" == release ]]; then
  tags="$(mktemp)"
  trap 'rm -f "$tags"' EXIT
  git -C "$repo_root" ls-remote --tags --refs origin | sed 's|^.*refs/tags/||' >"$tags"
  status=0
  python3 "$repo_root/scripts/release_channel.py" --tag "$tag" --tags-from "$tags" || status=$?
  case "$status" in
    0) ;;
    3) exit 0 ;;
    *) exit 1 ;;
  esac
fi

# --prefer-index=false keeps each channel tag a copy of the run's tag, digest for digest.
for image in "${IMAGES[@]}"; do
  docker buildx imagetools create --prefer-index=false \
    --tag "$REGISTRY/$image:$channel" "$REGISTRY/$image:$tag"
done
