#!/usr/bin/env bash
# Says which pinned version no watcher sees, or which watch row disagrees with its pin:
#
#   pins.sh .github/upstream-watch.tsv [repo root]
#
# Dependabot reads manifests, Dockerfile FROM lines, compose images and `uses:` lines. Every other
# version Aura pins (a tool a Dockerfile downloads or installs, a Craft app, a CLI the Makefile or a
# workflow installs) must be a row of the watch list, or it goes stale in silence: agent-browser sat
# on a September release until 2026-12-15, SearXNG from 2026-10-24 to 2026-11-29. Two checks, no
# network:
# - every row whose `files` is not - names a version found in each of those files: its `reviewed`
#   without a leading v, or the first 12 characters of a commit row's sha (a Go pseudo-version);
# - every version the patterns below find in the scanned files is that version of a row that lists
#   the file and whose name is on the same line: gridcraft and deckcraft are both 0.20.0, and a
#   gridcraft bump that missed its row must not pass as deckcraft's pin.
# The scanned files are every docker/*/Dockerfile, the Makefile, .gitlab-ci.yml and
# .github/workflows/*.yml. Each finding is one line on stdout, and the exit status is 1.
set -euo pipefail

watch=${1:?usage: pins.sh <watch.tsv> [repo root]}
root=${2:-.}
[[ -f $watch && -r $watch ]] || { echo "pins: cannot read $watch" >&2; exit 1; }

# bare VERSION: the version as a file spells it, without a leading v before a digit.
bare() { local v=$1; [[ $v =~ ^v[0-9] ]] && v=${v#v}; printf '%s' "$v"; }

declare -A claims=() # "file|version" -> the names of the rows pinning it, one per line
commits=()           # "file|sha12|name" of commit rows: a Go pseudo-version names its commit
findings=()
while IFS= read -r line || [[ -n $line ]]; do
  line=${line%$'\r'}
  [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
  IFS=$'\t' read -r -a cols <<<"$line"
  ((${#cols[@]} == 6)) || continue # upstreams.sh reports the malformed row
  name=${cols[0]} kind=${cols[2]} reviewed=${cols[4]} files=${cols[5]}
  [[ $files == - ]] && continue
  version=$(bare "$reviewed")
  [[ $kind == commit ]] && version=${reviewed:0:12}
  IFS=',' read -r -a list <<<"$files"
  for file in "${list[@]}"; do
    if [[ ! -f $root/$file ]]; then
      findings+=("$name: $file does not exist")
    elif ! grep -qF -- "$version" "$root/$file"; then
      findings+=("$name: $file does not pin $version, the reviewed version")
    fi
    claims["$file|$version"]+="$name"$'\n'
    [[ $kind == commit ]] && commits+=("$file|$version|$name")
  done
done <"$watch"

# The pins a line holds, one per line: a release download, an npm tarball, an npm, pnpm, pip or go
# install by version, a Craft app the box or the craft-web image builds, and an image a workflow
# runs by a full x.y.z tag. A Dockerfile FROM and a `uses:` line are Dependabot's; an image of
# ghcr.io/chetto1983 is Aura's own fork, watched through its parent's row.
pins_in() {
  grep -nE 'releases/download/|registry\.npmjs\.org/.*\.tgz|(npm|pnpm) (install|add|i) |pip install |go (install|run) |^[[:space:]]*craft [a-z]+ [0-9]|build\.sh [a-z]+ v[0-9]|[a-z0-9./-]+:[0-9]+\.[0-9]+\.[0-9]+' "$1" |
    grep -vE '^[0-9]+:[[:space:]]*(FROM|- uses:|uses:)' | grep -v 'ghcr\.io/chetto1983/' |
    while IFS= read -r hit; do
      local n=${hit%%:*} text=${hit#*:}
      {
        grep -oE 'releases/download/[^/"]+' <<<"$text" | sed 's|.*/||' || true
        grep -oE -- '-[0-9][0-9A-Za-z.]*\.tgz' <<<"$text" | sed -E 's/^-//; s/\.tgz$//' || true
        if [[ $text =~ (npm|pnpm)\ (install|add|i)\  ]]; then grep -oE '[a-z0-9]@[0-9][0-9A-Za-z.-]*' <<<"$text" | sed 's/^.@//' || true; fi
        if [[ $text =~ pip\ install\  ]]; then grep -oE '[a-z0-9]==[0-9][0-9A-Za-z.]*' <<<"$text" | sed 's/^.==//' || true; fi
        if [[ $text =~ go\ (install|run)\  ]]; then grep -oE '@v[0-9][0-9A-Za-z.+-]*' <<<"$text" | sed 's/^@//' || true; fi
        sed -nE 's/^[[:space:]]*craft [a-z]+ ([0-9][^ ]*).*/\1/p' <<<"$text"
        grep -oE 'build\.sh [a-z]+ v[0-9][^ ]*' <<<"$text" | awk '{print $3}' || true
        if [[ $text != *releases/download/* && $text != *registry.npmjs.org* ]]; then
          grep -oE '(^|[[:space:]=])[a-z][a-z0-9./-]*:[0-9]+\.[0-9]+\.[0-9]+' <<<"$text" | sed -E 's/.*:([0-9.]+)$/\1/' || true
        fi
      } | while IFS= read -r version; do [[ -n $version ]] && printf '%s\t%s\t%s\n' "$n" "$version" "$text"; done
    done
}

shopt -s nullglob
for path in "$root"/docker/*/Dockerfile "$root/Makefile" "$root/.gitlab-ci.yml" "$root"/.github/workflows/*.yml; do
  [[ -f $path ]] || continue
  file=${path#"$root"/}
  while IFS=$'\t' read -r n version text; do
    [[ $version == *'$'* ]] && continue # a shell variable, not a pin: its value is a pin elsewhere
    found=$(bare "$version")
    claimed=""
    while IFS= read -r name; do
      [[ -n $name && $text == *"$name"* ]] && { claimed=1; break; }
    done <<<"${claims["$file|$found"]:-}"
    for key in "${commits[@]}"; do
      IFS='|' read -r kfile sha name <<<"$key"
      [[ $kfile == "$file" && $found == *"$sha"* && $text == *"$name"* ]] && { claimed=1; break; }
    done
    [[ -n $claimed ]] || findings+=("$file:$n: $version is pinned, and no row of $(basename "$watch") watches it")
  done < <(pins_in "$path" | awk -F'\t' '!seen[$1 FS $2]++')
done

((${#findings[@]})) || exit 0
printf '%s\n' "${findings[@]}"
exit 1
