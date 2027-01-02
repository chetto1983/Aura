#!/usr/bin/env bash
set -euo pipefail

# Whether this version tag is the highest of the tags on GitHub right now, with the exit status of
# release_channel.py: 0 it is, 3 it is not, anything else a fault. The move of the `release` images
# and GitHub's "Latest" mark both ask here.
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tags="$(mktemp)"
trap 'rm -f "$tags"' EXIT
git ls-remote --tags --refs origin | sed 's|^.*refs/tags/||' >"$tags"
python3 scripts/release_channel.py --tag "$1" --tags-from "$tags"
