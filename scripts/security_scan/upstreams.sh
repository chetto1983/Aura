#!/usr/bin/env bash
# Says which upstream moved past its last review (security-scan.yml, spec
# 2026-11-30-sidecar-update-tracking):
#
#   upstreams.sh .github/upstream-watch.tsv
#
# Dependabot cannot see these: a llama.cpp move waits on an embedding measurement Dependabot cannot
# run (it ignores the image), and a fork's parent is not a dependency of anything. Each row is
# `name repo kind ref reviewed`, tab-separated:
# kind `commit` compares the head of branch `ref` with the reviewed sha, kind `release` compares
# releases/latest (which skips prereleases) with the reviewed tag. A row that moved, or that could
# not be looked up, is one Markdown table row on stdout, and the exit status is 1: a lookup that
# failed is never read as "nothing moved". Bumping `reviewed` in a commit acknowledges a move.
set -euo pipefail

watch=${1:?usage: upstreams.sh <watch.tsv>}
[[ -f $watch && -r $watch ]] || { echo "upstreams: cannot read $watch" >&2; exit 1; }
stderr="$(mktemp)"
trap 'rm -f -- "$stderr"' EXIT

rows=()
line_no=0
while IFS= read -r line || [[ -n $line ]]; do
  line_no=$((line_no + 1))
  line=${line%$'\r'}
  [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
  IFS=$'\t' read -r -a cols <<<"$line"
  name=${cols[0]}
  if ((${#cols[@]} != 5)); then
    rows+=("| $name | ERROR | line $line_no: want 5 tab-separated columns, got ${#cols[@]} | |")
    continue
  fi
  repo=${cols[1]} kind=${cols[2]} ref=${cols[3]} reviewed=${cols[4]}
  case $kind in
    commit) path="repos/$repo/commits/$ref" field=.sha ;;
    release) path="repos/$repo/releases/latest" field=.tag_name ;;
    *)
      rows+=("| $name | ERROR | line $line_no: kind $kind is neither commit nor release | |")
      continue
      ;;
  esac
  if [[ $kind == commit && ! $reviewed =~ ^[0-9a-f]{40}$ ]]; then
    rows+=("| $name | ERROR | line $line_no: a commit row is reviewed at a full 40-hex sha, not $reviewed | |")
    continue
  fi
  # </dev/null: gh reads stdin, which is the watch list here, and swallowed every later row.
  if ! now="$(gh api "$path" --jq "$field" </dev/null 2>"$stderr")"; then
    rows+=("| $name | ERROR | $(head -n 1 "$stderr" || true) | |")
    continue
  fi
  if [[ -z $now || $now == null ]]; then
    rows+=("| $name | ERROR | gh api $path answered no $field | |")
    continue
  fi
  [[ $now == "$reviewed" ]] && continue
  rows+=("| $name | $reviewed | $now | https://github.com/$repo/compare/$reviewed...$now |")
done <"$watch"

((${#rows[@]})) || exit 0
echo "| upstream | reviewed | now | what moved |"
echo "|---|---|---|---|"
printf '%s\n' "${rows[@]}"
exit 1
