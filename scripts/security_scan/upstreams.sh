#!/usr/bin/env bash
# Says which upstream moved past its last review (security-scan.yml, spec
# 2026-11-30-sidecar-update-tracking):
#
#   upstreams.sh .github/upstream-watch.tsv
#
# Dependabot cannot see these: a llama.cpp move waits on an embedding measurement Dependabot cannot
# run (it ignores the image), a fork's parent is not a dependency of anything, and a tool a
# Dockerfile, the Makefile or a workflow installs by version is in no manifest Dependabot reads.
# Each row is `name repo kind ref reviewed files declined`, tab-separated:
# - kind `commit` compares the head of branch `ref` with the reviewed sha;
# - kind `release` compares releases/latest (which skips prereleases) with the reviewed tag;
# - kind `npm` compares the registry's `latest` dist-tag of package `repo`;
# - kind `pypi` compares PyPI's latest release of package `repo`;
# - kind `go` compares the module proxy's @latest of module `repo`;
# - kind `golang` compares the newest Go release (go.dev/dl) with the reviewed `1.N.P`;
# - kind `pinned` is never looked up: the pin follows something else, which the comment above the
#   row names (pins.sh still requires it to be in its files).
# `files` (comma-separated, or -) is where the pin lives; pins.sh checks it against them. A row
# that moved, or that could not be looked up, is one Markdown table row on stdout, and the exit
# status is 1: a lookup that failed is never read as "nothing moved". A commit acknowledges a move
# by bumping `reviewed` and, for a row with files, the pin in them: pins.sh holds the two together.
# A move reviewed and not taken (a release held for a measurement, a major not adopted yet) is
# acknowledged by writing it in `declined` (- when none), with the reason in a comment above the
# row: the row stays quiet while upstream stays there, and turns red again when it moves past.
set -euo pipefail

watch=${1:?usage: upstreams.sh <watch.tsv>}
[[ -f $watch && -r $watch ]] || { echo "upstreams: cannot read $watch" >&2; exit 1; }
stderr="$(mktemp)"
trap 'rm -f -- "$stderr"' EXIT

# fetch URL JQ: the field JQ of the JSON at URL. </dev/null: gh and curl read stdin, which is the
# watch list here, and the first lookup swallowed every later row (2026-11-30).
fetch() { curl -fsSL --retry 3 --retry-delay 2 "$1" </dev/null 2>"$stderr" | jq -r "$2" 2>>"$stderr"; }

rows=()
line_no=0
while IFS= read -r line || [[ -n $line ]]; do
  line_no=$((line_no + 1))
  line=${line%$'\r'}
  [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
  IFS=$'\t' read -r -a cols <<<"$line"
  name=${cols[0]}
  if ((${#cols[@]} != 7)); then
    rows+=("| $name | ERROR | line $line_no: want 7 tab-separated columns, got ${#cols[@]} | |")
    continue
  fi
  repo=${cols[1]} kind=${cols[2]} ref=${cols[3]} reviewed=${cols[4]} declined=${cols[6]}
  case $kind in
    commit)
      if [[ ! $reviewed =~ ^[0-9a-f]{40}$ ]]; then
        rows+=("| $name | ERROR | line $line_no: a commit row is reviewed at a full 40-hex sha, not $reviewed | |")
        continue
      fi
      ok=0; now="$(gh api "repos/$repo/commits/$ref" --jq .sha </dev/null 2>"$stderr")" && ok=1
      link="https://github.com/$repo/compare/$reviewed...{now}" ;;
    release)
      ok=0; now="$(gh api "repos/$repo/releases/latest" --jq .tag_name </dev/null 2>"$stderr")" && ok=1
      link="https://github.com/$repo/compare/$reviewed...{now}" ;;
    npm)
      ok=0; now="$(fetch "https://registry.npmjs.org/$repo/latest" .version)" && ok=1
      link="https://www.npmjs.com/package/$repo?activeTab=versions" ;;
    pypi)
      ok=0; now="$(fetch "https://pypi.org/pypi/$repo/json" .info.version)" && ok=1
      link="https://pypi.org/project/$repo/#history" ;;
    go)
      ok=0; now="$(fetch "https://proxy.golang.org/$repo/@latest" .Version)" && ok=1
      link="https://pkg.go.dev/$repo?tab=versions" ;;
    golang)
      ok=0; now="$(fetch 'https://go.dev/dl/?mode=json' '.[0].version')" && ok=1
      now=${now#go}
      link="https://go.dev/doc/devel/release" ;;
    pinned) continue ;;
    *)
      rows+=("| $name | ERROR | line $line_no: kind $kind is not commit, release, npm, pypi, go, golang or pinned | |")
      continue
      ;;
  esac
  if ((!ok)); then
    rows+=("| $name | ERROR | $(head -n 1 "$stderr" || true) | |")
    continue
  fi
  if [[ -z $now || $now == null ]]; then
    rows+=("| $name | ERROR | the $kind lookup of $repo answered nothing | |")
    continue
  fi
  [[ $now == "$reviewed" ]] && continue
  shown=$reviewed
  if [[ $declined != - ]]; then
    [[ $now == "$declined" ]] && continue
    shown="$reviewed, declined $declined"
  fi
  rows+=("| $name | $shown | $now | ${link//\{now\}/$now} |")
done <"$watch"

((${#rows[@]})) || exit 0
echo "| upstream | reviewed | now | what moved |"
echo "|---|---|---|---|"
printf '%s\n' "${rows[@]}"
exit 1
