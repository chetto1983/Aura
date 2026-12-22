#!/usr/bin/env bash
#
# Drives retire_searxng (deploy/aura-update-consent.sh) against a docker stub that keeps the
# machine's state in files. SearXNG left the stack on 2026-12-22, 4get answering web_search. An
# apply removes its container and its images, each only when present, and never fails an update.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

calls="$fixture/calls.log"

# shellcheck source=deploy/aura-update-consent.sh
source "$repo_root/deploy/aura-update-consent.sh"
cd "$fixture"

# The machine: container (SearXNG's), images ("<repo> <tag> <id>" lines), refuse (docker refuses
# every removal).
# shellcheck disable=SC2329 # called by retire_searxng
docker() {
  echo "docker $*" >>"$calls"
  case "$*" in
    'container inspect aura-searxng') [[ -e container ]] ;;
    'image ls --format {{.Repository}} {{.Tag}} {{.ID}}') cat images ;;
    'rm -f aura-searxng' | 'rmi '*)
      [[ ! -e refuse ]] || { echo "Error response from daemon: conflict" >&2 && return 1; }
      if [[ "$1" == rm ]]; then rm container; return; fi
      awk -v ref="$2" '($1 ":" $2) != ref && $3 != ref' images >images.next && mv images.next images
      ;;
    *) fail "unexpected docker $*" ;;
  esac
}
removed() { sed -n 's/^docker \(rm -f\|rmi\) //p' "$calls" | tr '\n' ' '; }
retire_again() {
  : >"$calls"
  retire_searxng >out || fail "retire_searxng failed"
}

# A machine that ran it, through both registries it was pulled from; other images stay, a
# lookalike name included.
touch container
cat >images <<'EOF'
ghcr.io/searxng/searxng <none> 1111aaaa
searxng/searxng 2026.9.13-d4ce87c23 2222bbbb
ghcr.io/someone/not-searxng latest 3333cccc
luuul/4get 1.0.69 4444dddd
EOF
retire_again
[[ "$(removed)" == 'aura-searxng 1111aaaa searxng/searxng:2026.9.13-d4ce87c23 ' ]] ||
  fail "a machine running SearXNG removed: $(removed)"
[[ "$(cat out)" == $'searxng: container aura-searxng removed.\nsearxng: image 1111aaaa removed.\nsearxng: image searxng/searxng:2026.9.13-d4ce87c23 removed.' ]] ||
  fail "the removal was logged as: $(cat out)"
[[ "$(cat images)" == $'ghcr.io/someone/not-searxng latest 3333cccc\nluuul/4get 1.0.69 4444dddd' ]] ||
  fail "the images left were: $(cat images)"

# The next apply, and a machine that never ran it.
retire_again
[[ -z "$(removed)" && ! -s out ]] || fail "a second apply removed $(removed) and said: $(cat out)"

# What docker refuses is named and left to the next apply, and the update goes on.
touch container refuse
echo 'ghcr.io/searxng/searxng latest 1111aaaa' >images
retire_again
[[ "$(cat out)" == $'searxng: container aura-searxng kept: Error response from daemon: conflict\nsearxng: image ghcr.io/searxng/searxng:latest kept: Error response from daemon: conflict' ]] ||
  fail "a refused removal was logged as: $(cat out)"
rm refuse && retire_again
[[ "$(removed)" == 'aura-searxng ghcr.io/searxng/searxng:latest ' && ! -s images ]] ||
  fail "the next apply did not remove what docker had refused: $(removed)"

echo "ok: an apply removes the retired SearXNG's container and images, each only when present"
