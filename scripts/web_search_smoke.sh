#!/usr/bin/env bash
# Phase 7 (Slice 5) D-43 live web_search smoke against the running 4get stack.
#
# This script ACTUALLY RUNS `aura web tool web_search` against the in-network
# 4get container (reached via FOURGET_URL) and
# asserts a ranked result list comes back. It is the operator/CI surface for SC#1.
#
# It is fail-loud (CLAUDE.md NO-SKIP-AS-GREEN): when FOURGET_URL is unset it exits
# non-zero under $CI (a CI job that cannot reach the backend is misconfigured,
# never a silent pass) and prints a clear hint for a local developer.
#
# Invoke (stack up, FOURGET_URL exported):  bash scripts/web_search_smoke.sh
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

if [[ -z "${FOURGET_URL:-}" ]]; then
  if [[ -n "${CI:-}" ]]; then
    echo "FAIL: FOURGET_URL unset under \$CI — the web_search smoke must run live (no-skip-as-green)" >&2
    exit 1
  fi
  echo "SKIP: FOURGET_URL unset — bring the 4get stack up and export FOURGET_URL to run this smoke" >&2
  exit 0
fi

BIN="$(mktemp -d)/aura"
go build -o "$BIN" ./cmd/aura

echo "==> aura web doctor"
"$BIN" web doctor

echo "==> D-43: aura web tool web_search (site:wikipedia.org)"
OUT="$("$BIN" web tool web_search '{"query":"site:wikipedia.org metasearch engine","max_results":3}' 2>&1)"
printf '%s\n' "$OUT"

# The CLI prints "N result(s):" then a numbered list. A live search must return
# at least one ranked result (an empty list or a blocked/unavailable line fails).
if printf '%s\n' "$OUT" | grep -Eq 'blocked/unavailable'; then
  echo "FAIL: web_search returned an unavailable/blocked result against the live stack" >&2
  exit 1
fi
COUNT="$(printf '%s\n' "$OUT" | sed -n 's/^\([0-9][0-9]*\) result(s):.*/\1/p')"
if [[ -z "$COUNT" || "$COUNT" -lt 1 ]]; then
  echo "FAIL: web_search returned zero ranked results" >&2
  exit 1
fi

echo "==> web_search_smoke: PASS (${COUNT} ranked result(s))"
