#!/usr/bin/env bash
#
# Drives scripts/move_images.sh against a stubbed docker and git: a channel tag moves only when
# all eight images exist under the run's tag and were built from the run's commit, `release` only
# for the highest version, and aura always last.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
fail() {
  echo "FAIL: $*" >&2
  exit 1
}

calls="$fixture/calls.log"
commit=0123456789abcdef0123456789abcdef01234567
other=ffffffffffffffffffffffffffffffffffffffff
mkdir "$fixture/bin"
cat >"$fixture/bin/docker" <<'STUB'
#!/usr/bin/env bash
echo "docker $*" >>"$CALLS"
image="$4"
config() { printf '{"config":{"Labels":{"org.opencontainers.image.revision":"%s"}}}' "$1"; }
case "$*" in
  'buildx imagetools inspect '*)
    [[ "$image" != *"/${MISSING:-none}:"* ]] || { echo "ERROR: $image: not found" >&2; exit 1; }
    revision="$COMMIT"
    [[ "$image" != *"/${STALE:-none}:"* ]] || revision="$OTHER"
    # cloudflared is published for two platforms, and inspect then prints one config for each.
    case "$image" in
      *"/${UNLABELLED:-none}:"*) echo '{"config":{}}' ;;
      */aura-cloudflared:*) echo "{\"linux/amd64\":$(config "$COMMIT"),\"linux/arm64\":$(config "$revision")}" ;;
      *) config "$revision" ;;
    esac
    ;;
  'buildx imagetools create '*) [[ "$*" != *"/${FAIL_MOVE:-none}:"* ]] ;;
  *) echo "unexpected docker $*" >&2; exit 64 ;;
esac
STUB
cat >"$fixture/bin/git" <<'STUB'
#!/usr/bin/env bash
echo "git $*" >>"$CALLS"
[[ "$*" == 'ls-remote --tags --refs origin' ]] || { echo "unexpected git $*" >&2; exit 64; }
[[ -z "${REMOTE_DOWN:-}" ]] || exit 128
for tag in $REMOTE_TAGS; do printf '%s\trefs/tags/%s\n' "$COMMIT" "$tag"; done
STUB
chmod +x "$fixture/bin/docker" "$fixture/bin/git"
export PATH="$fixture/bin:$PATH" CALLS="$calls" COMMIT="$commit" OTHER="$other"
export REGISTRY=registry.example/aura REMOTE_TAGS="v1.2.0 v1.3.0 installer-v9.9.9"

move() {
  : >"$calls"
  bash "$repo_root/scripts/move_images.sh" "$@" >"$fixture/out" 2>&1
}
moved() { sed -n 's/^docker buildx imagetools create .*--tag \([^ ]*\) .*/\1/p' "$calls"; }
# <why> <move's arguments>
refused() {
  local why="$1"
  shift
  if move "$@"; then fail "moved although $why"; fi
  [[ -z "$(moved)" ]] || fail "$why, and yet moved: $(moved | tr '\n' ' ')"
}

eight="aura aura-arcadedb-mcp aura-caddy aura-cloudflared aura-crm aura-egress aura-ingest aura-sandbox"
for case in "release v1.3.0" "rehearsal rehearsal-$commit" "edge master-$commit"; do
  read -r channel tag <<<"$case"
  move "$tag" "$channel" "$commit" || fail "$channel did not move: $(cat "$fixture/out")"
  [[ "$(moved | sed 's|.*/||; s|:.*||' | sort | tr '\n' ' ')" == "$eight " ]] || fail "$channel moved [$(moved | tr '\n' ' ')]"
  [[ "$(moved | tail -1)" == "registry.example/aura/aura:$channel" ]] || fail "aura did not move last on $channel"
  ! grep -qv ":$channel\$" <<<"$(moved)" || fail "$channel moved another tag"
  grep -qx "docker buildx imagetools create --prefer-index=false --tag registry.example/aura/aura-crm:$channel registry.example/aura/aura-crm:$tag" "$calls" ||
    fail "$channel is not a copy of $tag: $(grep aura-crm "$calls")"
  last_look="$(grep -n ' inspect ' "$calls" | tail -1 | cut -d: -f1)"
  first_move="$(grep -n ' create ' "$calls" | head -1 | cut -d: -f1)"
  ((last_look < first_move)) || fail "$channel moved an image before looking at all eight"
done
echo "ok: release, rehearsal and edge each move the same eight images, aura last, after looking at all of them"

for image in $eight; do
  MISSING="$image" refused "$image is missing" v1.3.0 release "$commit"
  grep -q "/$image:v1.3.0" "$fixture/out" || fail "the refusal does not name $image: $(cat "$fixture/out")"
  STALE="$image" refused "$image is of another commit" v1.3.0 release "$commit"
  UNLABELLED="$image" refused "$image names no commit" v1.3.0 release "$commit"
done
refused "the run is of another commit" v1.3.0 release "$other"
echo "ok: one image missing, of another commit or naming none moves nothing"

if FAIL_MOVE=aura-sandbox move v1.3.0 release "$commit"; then fail "a failed move passed"; fi
[[ "$(moved)" != *"/aura:"* ]] || fail "aura moved after another image failed to"
move v1.3.0 release "$commit" || fail "a re-run after a failed move did not finish: $(cat "$fixture/out")"
[[ "$(moved | wc -l)" == 8 ]] || fail "the re-run moved $(moved | wc -l) images"
echo "ok: a move that fails half way leaves aura alone, and a re-run ends it"

for case in "v1.3.0-rc1 v1.3.0-rc1" "v1.3.1 v1.4.0" "v1.9.0 v1.10.0"; do
  read -r tag tags <<<"$case"
  REMOTE_TAGS="$tag $tags" move "$tag" release "$commit" || fail "$tag turned the release red: $(cat "$fixture/out")"
  [[ -z "$(moved)" ]] || fail "$tag moved release while the tags are $tags"
  [[ "$tag" == "$tags" ]] || grep -q "^::warning::$tag is below $tags" "$fixture/out" || fail "$tag was held back in silence"
done
REMOTE_TAGS="" refused "the tag is gone" v1.3.0 release "$commit"
REMOTE_DOWN=1 refused "the tags cannot be read" v1.3.0 release "$commit"
REMOTE_TAGS="v1.3" refused "the tag is malformed" v1.3 release "$commit"
echo "ok: only the highest stable version moves release; a fault moves nothing"

refused "the channel is unknown" v1.3.0 latest "$commit"
refused "the tag is shell text" "v1.3.0;\$(touch $fixture/pwned)" release "$commit"
[[ ! -e "$fixture/pwned" ]] || fail "a tag name ran as shell"
echo "ok: an unknown channel and a tag with shell characters are refused"
