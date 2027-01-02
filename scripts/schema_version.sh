#!/usr/bin/env bash
set -euo pipefail

# The number of the last database migration, which the aura image carries as the label
# dev.aura.schema: an installation compares two images with it before it takes one. Without its
# leading zeros, because bash reads 0208 as an octal number.
cd "$(dirname "${BASH_SOURCE[0]}")/../internal/db/migrations"
printf '%s\n' [0-9]*_*.up.sql | sed -nE 's/^0*([0-9]+)_.*/\1/p' | sort -n | tail -1 | grep .
