#!/usr/bin/env bash
#
# Drives retire_pim (deploy/aura-update-consent.sh) against a docker stub that keeps the machine's
# state in files. The PIM left the stack on 2026-12-20. An apply removes its container, its images
# and then its data volume, named by the compose project aura runs in, each only when present: once
# on a machine that ran it, never on one that did not, and never again after. Whatever docker
# refuses is named, and the next apply removes it.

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

# The machine: container (the PIM's container), volume-<name>, images ("<repo> <tag> <id>"
# lines), project (aura's compose project; absent when aura has no container), in-use (docker
# refuses the volume), image-in-use (docker refuses every image).
# shellcheck disable=SC2329 # called by retire_pim
docker() {
  echo "docker $*" >>"$calls"
  case "$*" in
    'container inspect aura-pim-mcp') [[ -e container ]] ;;
    'rm -f aura-pim-mcp') rm container ;;
    'image ls --format {{.Repository}} {{.Tag}} {{.ID}}') cat images ;;
    'rmi '*)
      [[ ! -e image-in-use ]] || { echo "Error response from daemon: conflict: unable to remove repository reference \"$2\"" >&2 && return 1; }
      awk -v ref="$2" '($1 ":" $2) != ref && $3 != ref' images >images.next && mv images.next images
      ;;
    'compose ps -q aura') [[ ! -e project ]] || echo aura-id ;;
    'inspect --format {{index .Config.Labels "com.docker.compose.project"}} aura-id') cat project ;;
    'inspect --format {{index .Config.Labels "com.docker.compose.project"}} ')
      echo 'invalid container name or ID: value is empty' >&2 && return 1
      ;;
    'volume inspect '*) [[ -e "volume-$3" ]] ;;
    'volume rm '*)
      [[ ! -e in-use ]] || { echo "Error response from daemon: remove $3: volume is in use - [c0ffee]" >&2 && return 1; }
      rm "volume-$3"
      ;;
    *) fail "unexpected docker $*" ;;
  esac
}
removed() { sed -n 's/^docker \(rm -f\|rmi\|volume rm\) //p' "$calls" | tr '\n' ' '; }
# pim_case <project|-> <leftover>...: a machine whose aura runs in compose project <project> (- for
# no aura container), with the files the stub reads; retires the PIM once.
pim_case() {
  rm -f container volume-* in-use image-in-use project
  : >images
  [[ "$1" == - ]] || echo "$1" >project
  shift
  (($# == 0)) || touch "$@"
  retire_again
}
retire_again() {
  : >"$calls"
  retire_pim >out
}

pim_case aura container volume-aura_aura-pim-data
[[ "$(removed)" == 'aura-pim-mcp aura_aura-pim-data ' ]] || fail "a machine running the PIM removed: $(removed)"
[[ "$(cat out)" == $'pim: container aura-pim-mcp removed.\npim: volume aura_aura-pim-data removed.' ]] ||
  fail "the PIM's removal was logged as: $(cat out)"
retire_again
[[ -z "$(removed)" && ! -s out ]] || fail "a second apply removed $(removed) and said: $(cat out)"

pim_case aura
[[ -z "$(removed)" && ! -s out ]] || fail "a machine that never ran the PIM removed $(removed) and said: $(cat out)"

pim_case aura container
[[ "$(removed)" == 'aura-pim-mcp ' ]] || fail "a PIM without its volume removed: $(removed)"

pim_case aura volume-aura_aura-pim-data
[[ "$(removed)" == 'aura_aura-pim-data ' ]] || fail "a volume the PIM left without its container removed: $(removed)"

pim_case lab container volume-lab_aura-pim-data volume-aura_aura-pim-data
[[ "$(removed)" == 'aura-pim-mcp lab_aura-pim-data ' && -e volume-aura_aura-pim-data ]] ||
  fail "in compose project lab the apply removed: $(removed)"

pim_case aura volume-aura_aura-pim-data in-use
[[ "$(cat out)" == 'pim: volume aura_aura-pim-data kept: Error response from daemon: remove aura_aura-pim-data: volume is in use - [c0ffee]' ]] ||
  fail "a volume docker refused was logged as: $(cat out)"
[[ -e volume-aura_aura-pim-data ]] || fail "the stub lost a volume docker refused"
rm in-use && retire_again
[[ "$(removed)" == 'aura_aura-pim-data ' && ! -e volume-aura_aura-pim-data ]] ||
  fail "the next apply did not remove the volume docker had refused: $(removed)"

# With no aura container there is no project to name the volume by: none is touched, nothing is
# said on stderr, and the apply goes on.
pim_case - volume-aura_aura-pim-data
retire_pim >out 2>err || fail "retire_pim failed with no aura container"
[[ -z "$(removed)" && -e volume-aura_aura-pim-data && ! -s out && ! -s err ]] ||
  fail "with no aura container the apply removed $(removed), said $(cat out) and $(cat err)"
grep -q '^docker volume' "$calls" && fail "with no aura container a volume was looked up: $(cat "$calls")"

echo "ok: an apply removes the retired PIM's container and volume once, each only when present"

# The PIM's images go with it: every tag of a repository named aura-pim-mcp, wherever it was
# pulled from, and an untagged one by its id. Other images stay, a lookalike name included.
pim_case aura
cat >images <<'EOF'
ghcr.io/chetto1983/aura-pim-mcp b6d1db6c383f 1111aaaa
aura-pim-mcp local 2222bbbb
ghcr.io/chetto1983/aura-pim-mcp <none> 3333cccc
ghcr.io/chetto1983/not-aura-pim-mcp latest 4444dddd
ghcr.io/chetto1983/whatsapp-mcp latest 5555eeee
EOF
retire_again
[[ "$(removed)" == 'ghcr.io/chetto1983/aura-pim-mcp:b6d1db6c383f aura-pim-mcp:local 3333cccc ' ]] ||
  fail "the PIM's images removed were: $(removed)"
[[ "$(cat images)" == $'ghcr.io/chetto1983/not-aura-pim-mcp latest 4444dddd\nghcr.io/chetto1983/whatsapp-mcp latest 5555eeee' ]] ||
  fail "the images left were: $(cat images)"
retire_again
[[ -z "$(removed)" && ! -s out ]] || fail "a second apply removed $(removed) and said: $(cat out)"

# An image docker refuses (a container still uses it) is named and kept, and the apply goes on.
pim_case aura image-in-use
echo 'ghcr.io/chetto1983/aura-pim-mcp b6d1db6c383f 1111aaaa' >images
touch volume-aura_aura-pim-data
retire_again
[[ "$(cat out)" == $'pim: image ghcr.io/chetto1983/aura-pim-mcp:b6d1db6c383f kept: Error response from daemon: conflict: unable to remove repository reference "ghcr.io/chetto1983/aura-pim-mcp:b6d1db6c383f"\npim: volume aura_aura-pim-data removed.' ]] ||
  fail "an image docker refused was logged as: $(cat out)"
grep -q aura-pim-mcp images || fail "the stub lost an image docker refused"

echo "ok: the PIM's images leave with it, one docker refuses is named, and no other image is touched"
