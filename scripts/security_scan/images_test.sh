#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
fixtures="$(mktemp -d)"
trap 'rm -rf -- "$fixtures"' EXIT

fail() { echo "security-scan images test: $*" >&2; exit 1; }

cat >"$fixtures/compose.yaml" <<'YAML'
services:
  aura:
    image: ${AURA_IMAGE:-aura:local}
    environment:
      SECRET: ${SECRET_TOKEN:?SECRET_TOKEN required in .env}
  aura-worker:
    image: ${AURA_IMAGE:-aura:local}
  caddy:
    image: ${AURA_CADDY_IMAGE:-aura-caddy:local}
  postgres:
    image: postgres:18.6-alpine3.24
  whatsapp:
    image: ${AURA_WHATSAPP_MCP_DEV_IMAGE:-ghcr.io/acme/whatsapp-mcp:latest}
  stt:
    image: ghcr.io/acme/aura-whisper-server:2026.10.21.1401
  grafana:
    profiles: [observability]
    image: grafana/grafana:13.2.4
  embed:
    image: ghcr.io/ggml-org/llama.cpp:server-cuda-v1.1.1@sha256:e401af28fa80f68225d6190cec7e7d4c2743bb14cbfa0ec201a36abf12a4a620
YAML
# The CPU overlay swaps the embed image: the hosts that select it run that one, so it is scanned too.
# Its required variable needs a placeholder as much as compose.yaml's do.
cat >"$fixtures/compose.cpu.yaml" <<'YAML'
services:
  embed:
    image: ghcr.io/ggml-org/llama.cpp:server-v1.1.1@sha256:274fd90110965ee3c3bf519894745d139eb537c2ea045225c86a9fec8601a21c
    environment:
      THREADS: ${EMBED_THREADS:?EMBED_THREADS required in .env}
YAML

out="$(bash "$here/images.sh" "$fixtures/compose.yaml" acme)"
want='[
  {"image":"ghcr.io/acme/aura-caddy:edge","kind":"own","name":"ghcr.io/acme/aura-caddy"},
  {"image":"ghcr.io/acme/aura-egress:edge","kind":"own","name":"ghcr.io/acme/aura-egress"},
  {"image":"ghcr.io/acme/aura-sandbox:edge","kind":"own","name":"ghcr.io/acme/aura-sandbox"},
  {"image":"ghcr.io/acme/aura-whisper-server:2026.10.21.1401","kind":"third-party","name":"ghcr.io/acme/aura-whisper-server"},
  {"image":"ghcr.io/acme/aura:edge","kind":"own","name":"ghcr.io/acme/aura"},
  {"image":"ghcr.io/acme/whatsapp-mcp:latest","kind":"own","name":"ghcr.io/acme/whatsapp-mcp"},
  {"image":"ghcr.io/ggml-org/llama.cpp:server-cuda-v1.1.1@sha256:e401af28fa80f68225d6190cec7e7d4c2743bb14cbfa0ec201a36abf12a4a620","kind":"third-party","name":"ghcr.io/ggml-org/llama.cpp:server-cuda"},
  {"image":"ghcr.io/ggml-org/llama.cpp:server-v1.1.1@sha256:274fd90110965ee3c3bf519894745d139eb537c2ea045225c86a9fec8601a21c","kind":"third-party","name":"ghcr.io/ggml-org/llama.cpp:server"},
  {"image":"grafana/grafana:13.2.4","kind":"third-party","name":"grafana/grafana"},
  {"image":"postgres:18.6-alpine3.24","kind":"third-party","name":"postgres"}
]'
[[ "$(jq -S . <<<"$out")" == "$(jq -S . <<<"$want")" ]] || fail "fixture list: got $out"

cat >"$fixtures/unmapped.yaml" <<'YAML'
services:
  newcomer:
    image: ${AURA_NEWCOMER_IMAGE:-aura-newcomer:local}
YAML
if err="$(bash "$here/images.sh" "$fixtures/unmapped.yaml" acme 2>&1)"; then
  fail "an image on a local default passed: $err"
fi
grep -q 'aura-newcomer:local' <<<"$err" || fail "the refusal does not name the image: $err"

# The real file: the 20 images the baseline scanned (docs/superpowers/verification/
# 2026-10-24-image-vulnerability-baseline.md), seven of them Aura's own builds at edge, plus the
# Gofer fork aura-gofer runs (2026-12-02), which Aura builds and so holds to the own-image gate,
# plus the team CRM, Relaticle with Aura's overlay, at edge (2026-12-05), plus autoheal, which
# restarts the labelled containers that hang (2026-12-07), plus the CPU and Vulkan llama.cpp
# images the overlays swap in (2026-12-09), less the PIM, which left the stack on 2026-12-20.
real="$(bash "$here/images.sh" "$repo_root/compose.yaml" chetto1983)"
[[ "$(jq length <<<"$real")" == 24 ]] || fail "compose.yaml gave $(jq length <<<"$real") images, want 24"
llama="$(jq -r '[.[] | select(.name | startswith("ghcr.io/ggml-org/llama.cpp")) | .name] | sort | join(" ")' <<<"$real")"
[[ "$llama" == "ghcr.io/ggml-org/llama.cpp:server ghcr.io/ggml-org/llama.cpp:server-cuda ghcr.io/ggml-org/llama.cpp:server-vulkan" ]] ||
  fail "the llama.cpp variants scanned are '$llama', want server, server-cuda and server-vulkan"
[[ "$(jq -r '[.[].name] | length == (unique | length)' <<<"$real")" == true ]] ||
  fail "two images share a name, so one would overwrite the other's code-scanning category"
edge="$(jq -r '[.[] | select(.image | endswith(":edge"))] | length' <<<"$real")"
[[ "$edge" == 8 ]] || fail "compose.yaml gave $edge edge images, want 8"
own="$(jq -r '[.[] | select(.kind == "own")] | length' <<<"$real")"
[[ "$own" == 10 ]] || fail "compose.yaml gave $own own images, want 10 (eight at edge, two forks)"

echo "security-scan images test: pass"
