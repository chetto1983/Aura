#!/usr/bin/env bash
# Environment and model provisioning, and the update record, shared by the installer entry point.

env_value() {
  key="$1"
  awk -F= -v k="$key" '$1 == k { sub(/^[^=]*=/, ""); print; exit }' .env
}

# ensure_embed_model puts the embedding GGUF where the sidecar expects it.
#
# The sidecar is started with a LOCAL `-m <path>`, not `--hf-repo`, because it has no
# egress: a first boot that tries to reach HuggingFace fails with "Could not establish
# connection" and restart-loops. That made the model a manual prerequisite an operator had
# no way to discover — the install left a path pointing at a file that had to appear by
# magic. This function is that missing step.
#
# It also fixes something the manual copy hid for months. The appliance was running
# unsloth's `embeddinggemma-300M-Q8_0.gguf` (328,577,056 bytes, 314 tensors), which OMITS
# EmbeddingGemma's two sentence-transformers dense projections. Without them llama.cpp
# returns the raw backbone output: still 768-wide, still no error, just not the model's
# embeddings. `convert_hf_to_gguf.py` drops them unless `--sentence-transformers-dense-modules`
# is passed, and Google's own maintainer confirms the projections are part of the model
# (huggingface.co/google/embeddinggemma-300m/discussions/22). ggml-org's build carries them
# — 316 tensors including dense_2/dense_3 — so that is the build fetched here, and
# fetch_embedding_model.sh checks for exactly those two tensors, the property that was
# actually wrong. It also checks the file hashes to AURA_EMBED_FINGERPRINT: since 2026-10-27
# the model is fetched at AURA_EMBED_REVISION rather than main, and refused unless it is the
# exact artifact the pair names.
#
# Both are the release's, never .env's: compose.yaml's `-m` carries the same path, and a
# copy of either in .env froze each machine on the model it was installed with.
EMBED_MODEL_URL="https://huggingface.co/ggml-org/embeddinggemma-300M-GGUF/resolve/main/embeddinggemma-300M-Q8_0.gguf"
EMBED_MODEL_PATH="/root/.cache/llama.cpp/embeddinggemma-300M-Q8_0.gguf"

# One HEAD, three answers: the size the fetch checks against, plus the two provenance
# values compose demands. `-L` prints the headers of EVERY hop and the CDN's final hop
# carries its own `etag:` that is NOT the artifact digest, so every reader below takes
# the FIRST match and stops.
embed_model_headers() {
  curl -fsIL "$EMBED_MODEL_URL" 2>/dev/null
}

# Reads one header from stdin. `strip` is a character class dropped from the value,
# which is how the quotes come off an ETag and stray CR off a header line.
embed_header_value() {
  awk -v want="$1" -v strip="$2" '
    BEGIN { IGNORECASE = 1; want = tolower(want) ":" }
    tolower($1) == want { gsub(strip, "", $2); print $2; exit }
  '
}

# Compose on a sidecar that may sit behind a profile: the decision sidecar's is not enabled in
# COMPOSE_PROFILES until its files are placed, so its calls name it. The embedding path
# passes no profile and its docker calls stay what they were.
sidecar_compose() {
  profile="$1"
  shift
  if [ -n "$profile" ]; then
    docker compose --profile "$profile" "$@"
  else
    docker compose "$@"
  fi
}

# Sets sidecar_cid to the container of a service, creating it when it does not exist yet: the
# volume is filled through a container that is created and not started.
sidecar_container_id() {
  service="$1"
  profile="${2:-}"
  create_error="$(sidecar_compose "$profile" create "$service" 2>&1 >/dev/null)" || true
  sidecar_cid="$(sidecar_compose "$profile" ps -aq "$service" 2>/dev/null | head -1)"
  if [ -z "$sidecar_cid" ]; then
    echo "FAIL: could not materialise the ${service} container to place the model${create_error:+: ${create_error}}" >&2
    exit 1
  fi
}

# Places ONE file in the volume of the container sidecar_cid names, unless the file there
# already hashes to the sha256 given. `fetch_fn` is a function that fetches the file into the
# temp path it is handed; a replaced file sets sidecar_replaced for restart_sidecar_if_replaced.
# `stale_note` ends "<label> on disk (sha256 …) is not <stale_note>".
place_in_sidecar_volume() {
  volume_path="$1"
  want_sha="$2"
  label="$3"
  stale_note="$4"
  fetch_fn="$5"
  have_sha="$(docker run --rm --volumes-from "$sidecar_cid" alpine \
    sh -c "sha256sum '$volume_path' 2>/dev/null | cut -d' ' -f1" 2>/dev/null | tr -d '\r')"

  if [ "$have_sha" = "$want_sha" ]; then
    echo "${label} already present (sha256 ${want_sha})"
    return 0
  fi
  if [ -n "$have_sha" ]; then
    echo "${label} on disk (sha256 ${have_sha}) is not ${stale_note}"
  fi

  tmp_file="$(mktemp -t aura-sidecar-file.XXXXXX)"
  trap 'rm -f "$tmp_file"' EXIT
  "$fetch_fn" "$tmp_file"
  docker cp "$tmp_file" "${sidecar_cid}:${volume_path}" || {
    echo "FAIL: could not place the ${label} into the sidecar volume" >&2
    exit 1
  }
  rm -f "$tmp_file"
  trap - EXIT
  sidecar_replaced=1
  echo "${label} installed at ${volume_path}"
}

# llama-server loads its GGUF at start, and the `compose up -d` that follows leaves a
# container whose config did not change alone, so a running sidecar would keep serving the
# model this replaced. A sidecar only created is started on the new file by that up.
restart_sidecar_if_replaced() {
  service="$1"
  profile="${2:-}"
  if [ -z "${sidecar_replaced:-}" ]; then
    return 0
  fi
  sidecar_replaced=
  if [ -n "$(sidecar_compose "$profile" ps -q --status running "$service" 2>/dev/null)" ]; then
    sidecar_compose "$profile" restart "$service" >/dev/null
  fi
}

fetch_embed_model() {
  scripts/fetch_embedding_model.sh "$1" "$model_url" "$fingerprint"
}

ensure_embed_model() {
  model_path="$EMBED_MODEL_PATH"
  # The artifact .env names, not whatever main serves today. ensure_embed_provenance froze
  # AURA_EMBED_REVISION and AURA_EMBED_FINGERPRINT at the first install, so fetching main
  # after an upstream rebuild placed a file the pair no longer described, and nothing noticed.
  revision="$(env_value AURA_EMBED_REVISION)"
  fingerprint="$(env_value AURA_EMBED_FINGERPRINT | tr '[:upper:]' '[:lower:]')"
  if [ -z "$revision" ] || [ -z "$fingerprint" ]; then
    echo "FAIL: AURA_EMBED_REVISION and AURA_EMBED_FINGERPRINT must name the model to place" >&2
    exit 1
  fi
  model_url="${EMBED_MODEL_URL/\/resolve\/main\//\/resolve\/${revision}\/}"

  sidecar_container_id aura-llama-embed
  place_in_sidecar_volume "$model_path" "$fingerprint" "embedding model" \
    "AURA_EMBED_FINGERPRINT — refetching revision ${revision}" fetch_embed_model
  restart_sidecar_if_replaced aura-llama-embed
}

# For a model pinned file by file: read_pin reads $fetch_script's pin for $artifact_name.
read_pin() {
  pin="$("$fetch_script" --artifact "$artifact_name" --show)"
  artifact_file="$(printf '%s\n' "$pin" | awk '$1 == "file" { print $2 }')"
  artifact_sha="$(printf '%s\n' "$pin" | awk '$1 == "sha256" { print $2 }')"
  artifact_url="$(printf '%s\n' "$pin" | awk '$1 == "url" { print $2 }')"
}

fetch_pinned_artifact() {
  "$fetch_script" --artifact "$artifact_name" "$1"
}

# ensure_stt_model places aura-stt's default model in its volume, in the hub-cache layout it reads.
# Fetching it itself, the sidecar refused a TLS-inspecting proxy and restart-looped (2026-12-25);
# the host's curl trusts what the host trusts, and a cached snapshot loads with the hub unreachable.
STT_MODEL_DIR="/var/lib/whisper/models--mobiuslabsgmbh--faster-whisper-large-v3-turbo"

ensure_stt_model() {
  case "$(env_value STT_MODEL)" in
    "" | large-v3-turbo) ;;
    *) echo "STT_MODEL is the operator's own: aura-stt downloads it itself on its first start"; return 0 ;;
  esac

  sidecar_container_id aura-stt
  fetch_script=scripts/fetch_stt_model.sh
  commit=""
  for artifact_name in model config preprocessor tokenizer vocabulary; do
    read_pin
    if [ -z "$commit" ]; then
      commit="$(basename "$(dirname "$artifact_url")")"
      docker run --rm --volumes-from "$sidecar_cid" alpine sh -c \
        "mkdir -p '${STT_MODEL_DIR}/snapshots/${commit}' '${STT_MODEL_DIR}/refs' && printf %s '${commit}' > '${STT_MODEL_DIR}/refs/main'" || {
        echo "FAIL: could not prepare the speech-to-text model directory in the aura-stt volume" >&2
        exit 1
      }
    fi
    place_in_sidecar_volume "${STT_MODEL_DIR}/snapshots/${commit}/${artifact_file}" "$artifact_sha" \
      "speech-to-text ${artifact_file}" "its pin — refetching" fetch_pinned_artifact
  done
  restart_sidecar_if_replaced aura-stt
}

# ensure_decide_model installs the optional local decision sidecar, and only when the operator
# asked for it with AURA_DECIDE_LOCAL=1. It places Liquid AI's d1-3B GGUF and its LICENSE in
# the aura-llama-decide volume (fetch_decide_model.sh pins both), enables the localdecide
# profile and writes the address aura reads: no address, no local route (spec decision 13).
# Every compose call names the profile, because it is enabled in .env only at the end.
DECIDE_VOLUME_DIR="/root/.cache/llama.cpp"

ensure_decide_model() {
  if [ "${AURA_DECIDE_LOCAL:-}" != "1" ]; then
    return 0
  fi

  sidecar_container_id aura-llama-decide localdecide
  fetch_script=scripts/fetch_decide_model.sh
  for artifact_name in model license; do
    read_pin
    place_in_sidecar_volume "${DECIDE_VOLUME_DIR}/${artifact_file}" "$artifact_sha" "$artifact_file" \
      "its pin — refetching" fetch_pinned_artifact
    if [ "$artifact_name" = license ]; then license_url="$artifact_url"; fi
  done
  restart_sidecar_if_replaced aura-llama-decide localdecide

  profiles="$(env_value COMPOSE_PROFILES)"
  case ",${profiles}," in
    *,localdecide,*) ;;
    ,,) set_env_value COMPOSE_PROFILES localdecide ;;
    *) set_env_value COMPOSE_PROFILES "${profiles},localdecide" ;;
  esac
  set_env_value AURA_DECIDE_BASE_URL http://aura-llama-decide:8085

  echo "The local decision model is Liquid AI's d1-3B under the LFM Open License 1.0: commercial use is licensed only below USD 10M annual revenue. Its LICENSE is in the aura-llama-decide volume and at ${license_url/\/resolve\//\/blob\/}."
}

set_env_value() {
  key="$1"
  value="$2"
  # parse_install_config is not the only caller: any future one that hands a multi-line
  # value here would otherwise get two .env lines back with no complaint at all.
  case "$value" in
    *$'\n'*|*$'\r'*)
      echo "FAIL: set_env_value $key: value contains a line break, refusing to write it to .env" >&2
      exit 2
      ;;
  esac
  tmp="$(mktemp)"
  awk -F= -v k="$key" -v v="$value" '
    BEGIN { done = 0 }
    $1 == k && done == 0 { print k "=" v; done = 1; next }
    { print }
    END { if (done == 0) print k "=" v }
  ' .env > "$tmp"
  cat "$tmp" > .env
  rm -f "$tmp"
}

ensure_env_default() {
  key="$1"
  value="$2"
  if [ -n "$(env_value "$key")" ]; then
    return
  fi
  set_env_value "$key" "$value"
}

ensure_generated_env_secret() {
  key="$1"
  bytes="$2"
  prefix="${3:-}"
  if [ -n "$(env_value "$key")" ]; then
    return
  fi
  command -v openssl >/dev/null 2>&1 || {
    echo "FAIL: openssl is required to generate ${key}." >&2
    exit 1
  }
  set_env_value "$key" "${prefix}$(openssl rand -hex "$bytes")"
}

ensure_objectstore_env_secrets() {
  ensure_generated_env_secret AURA_OBJECTSTORE_ACCESS_KEY 12 GK
  ensure_generated_env_secret AURA_OBJECTSTORE_SECRET_KEY 32
  ensure_generated_env_secret GARAGE_RPC_SECRET 32
  # Phase 36 D-08: bearer token for the internal-only Garage Admin API v2 (:3903).
  ensure_generated_env_secret AURA_GARAGE_ADMIN_TOKEN 32
}

# AURA_EMBED_REVISION/AURA_EMBED_FINGERPRINT are not secrets to invent: they name the
# exact artifact this install serves, and a pair that does not match it defeats the whole
# point — the mismatch that is supposed to stop vectors from two different models being
# compared. HuggingFace answers both in the HEAD already made for the size: X-Repo-Commit
# is the revision, and for an LFS object X-Linked-ETag IS the file's SHA-256. Derive them.
ensure_embed_provenance() {
  if [ -n "$(env_value AURA_EMBED_REVISION)" ] && [ -n "$(env_value AURA_EMBED_FINGERPRINT)" ]; then
    return
  fi
  headers="$(embed_model_headers)"
  revision="$(printf '%s\n' "$headers" | embed_header_value x-repo-commit '[^0-9a-fA-F]')"
  fingerprint="$(printf '%s\n' "$headers" | embed_header_value x-linked-etag '[^0-9a-fA-F]')"
  if [ -z "$revision" ] || [ -z "$fingerprint" ]; then
    echo "FAIL: could not derive AURA_EMBED_REVISION/AURA_EMBED_FINGERPRINT from ${EMBED_MODEL_URL}." >&2
    echo "      compose requires both. A non-HuggingFace mirror does not serve those headers;" >&2
    echo "      set the pair in .env from the artifact you actually serve." >&2
    exit 1
  fi
  ensure_env_default AURA_EMBED_REVISION "$revision"
  ensure_env_default AURA_EMBED_FINGERPRINT "$fingerprint"
}

# An :edge install tracks the image home continuously (deploy/aura-image-update.*): compose
# must re-pull the moving tag on every up, and each repo-built sidecar the machine runs
# needs its own moving tag — a SHA-pinned default would make the update timer a no-op.
# WhatsApp and Gofer ride their compose pins. Idempotent like the rest: explicit
# operator choices are preserved.
ensure_edge_channel_env() {
  case "$(env_value AURA_IMAGE)" in
    *:edge)
      ensure_env_default AURA_PULL_POLICY always
      # caddy, ingest, arcadedb-mcp and crm are repo-built images whose compose
      # pull_policy defaults to `never`: without a published pin AND `always` a
      # fresh appliance tries to `docker build` them against a payload that has
      # no build context and dies (measured 2026-08-31 for caddy and ingest on
      # the first clean-host E2E, 2026-09-10 for arcadedb-mcp on the first npx
      # install).
      ensure_env_default AURA_CADDY_IMAGE ghcr.io/chetto1983/aura-caddy:edge
      ensure_env_default AURA_CADDY_PULL_POLICY always
      ensure_env_default AURA_CLOUDFLARED_IMAGE ghcr.io/chetto1983/aura-cloudflared:edge
      ensure_env_default AURA_CLOUDFLARED_PULL_POLICY always
      ensure_env_default AURA_INGEST_IMAGE ghcr.io/chetto1983/aura-ingest:edge
      ensure_env_default AURA_INGEST_PULL_POLICY always
      ensure_env_default AURA_ARCADEDB_MCP_IMAGE ghcr.io/chetto1983/aura-arcadedb-mcp:edge
      ensure_env_default AURA_ARCADEDB_MCP_PULL_POLICY always
      ensure_env_default AURA_CRM_IMAGE ghcr.io/chetto1983/aura-crm:edge
      ensure_env_default AURA_CRM_PULL_POLICY always
      # The per-identity box and its egress sidecar are repo-built too, but the daemon
      # creates them per identity (compose names only the tunnel's use of the second), so
      # they escaped the pin above and defaulted to the bare local names
      # aura-sandbox:latest / aura-egress:latest, which no appliance has ever
      # built and no registry serves. The daemon's ensureImage then cannot find
      # them, Route denies, and EVERY box-capable tool denies with it while the
      # sandbox readiness probe holds the machine unhealthy. Pointing them at
      # the edge tags makes ensureImage pull on first box creation, which is the
      # whole install: there is nothing to build here.
      ensure_env_default AURA_SANDBOX_IMAGE ghcr.io/chetto1983/aura-sandbox:edge
      ensure_env_default AURA_SANDBOX_EGRESS_IMAGE ghcr.io/chetto1983/aura-egress:edge
      ;;
  esac
}

# Decided here, on the target, the only machine whose answer is true. Docker registers its
# `nvidia` device driver only when nvidia-container-runtime-hook or nvidia-cdi-hook is on
# its PATH (moby daemon/devices_nvidia_linux.go), and without it compose.yaml's
# reservation kills `up` ("could not select device driver nvidia", measured 2026-09-10 on
# a mini PC) -- so a GPU nvidia-smi sees is CUDA only if a hook is there too. A render
# node is Intel or AMD, integrated included, which the Vulkan image drives. Metal cannot
# reach a Docker container on macOS, so a Mac lands on the CPU.
detect_embed_backend() {
  dri_dir="${1:-/dev/dri}"
  drm_sys="${2:-/sys/class/drm}"
  if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi >/dev/null 2>&1 &&
    { command -v nvidia-container-runtime-hook >/dev/null 2>&1 || command -v nvidia-cdi-hook >/dev/null 2>&1; }; then
    echo cuda
    return
  fi
  for node in "$dri_dir"/renderD*; do
    if [ -e "$node" ] && vulkan_capable_render_node "$node" "$drm_sys"; then
      echo vulkan
      return
    fi
  done
  echo cpu
}

# A render node is NECESSARY but not SUFFICIENT: a virtual display adapter publishes one
# too, with no Vulkan implementation behind it. Measured 2026-09-21 on a VMware guest --
# /dev/dri/renderD128 present, backed by vmwgfx (PCI 15AD:0405) -- where the old
# presence-only probe chose the Vulkan overlay and the pinned llama.cpp server-vulkan
# image had no device to run on. The discriminator is the DRM driver behind the node,
# which the kernel states in its uevent.
#
# This is an ALLOWLIST on purpose, and the asymmetry of the two mistakes is the reason: a
# real GPU whose driver is missing here lands on the CPU, which is slower but works and
# which the operator can override with AURA_EMBED_BACKEND; a virtual adapter mistaken for
# a GPU produces a stack that does not start at all. Add a driver here only when a real
# device has been measured with it.
vulkan_capable_render_node() {
  node_path="$1"
  drm_sys="${2:-/sys/class/drm}"
  driver="$(sed -n 's/^DRIVER=//p' "${drm_sys}/$(basename "$node_path")/device/uevent" 2>/dev/null)"
  case "$driver" in
    i915 | xe | amdgpu | radeon) return 0 ;;
    *) return 1 ;;
  esac
}

# One knob: AURA_EMBED_BACKEND is detected once and is the operator's to change after that.
# The overlay and offload are derived from it on every run so they can never disagree, and
# the overlay pins the image build for its backend -- so the image is never written here: a
# value in .env would outrank compose's pin on this machine and freeze the build forever.
# docker compose reads COMPOSE_FILE from .env, so the installer, systemd and the update timer
# all resolve the same files.
ensure_embed_backend_env() {
  if [ -z "$(env_value AURA_EMBED_BACKEND)" ]; then
    set_env_value AURA_EMBED_BACKEND "$(detect_embed_backend "$@")"
  fi
  backend="$(env_value AURA_EMBED_BACKEND)"
  case "$backend" in
    cuda)
      set_env_value COMPOSE_FILE compose.yaml
      set_env_value AURA_EMBED_NGL 99
      ;;
    vulkan)
      set_env_value COMPOSE_FILE compose.yaml:compose.vulkan.yaml
      set_env_value AURA_EMBED_NGL 99
      ;;
    cpu)
      set_env_value COMPOSE_FILE compose.yaml:compose.cpu.yaml
      set_env_value AURA_EMBED_NGL 0
      ;;
    *)
      echo "FAIL: AURA_EMBED_BACKEND must be cuda, vulkan or cpu, got '$backend'." >&2
      exit 2
      ;;
  esac
}

# D-04: make the sandbox image available BEFORE `docker compose up` starts anything, so
# the documented fresh-install path never reaches the boot preflight's refusal
# (cmd/aura/serve_sandbox_preflight.go): a strict, isolation-on daemon whose box image is
# neither present nor pullable now fails loud at boot instead of denying every tool call
# silently at the operator's first shell_exec. Covers the pinned-version path
# ensure_edge_channel_env misses: that function only sets AURA_SANDBOX_IMAGE inside its
# `*:edge` branch, so a pinned install (AURA_INSTALL_REF=vX.Y.Z) never enters it and
# reaches this step with only the value the write_env_if_missing heredoc wrote --
# non-empty, because that heredoc now writes it unconditionally (D-01).
ensure_sandbox_image() {
  sandbox_image="$(env_value AURA_SANDBOX_IMAGE)"
  if [ -z "$sandbox_image" ]; then
    echo "FAIL: AURA_SANDBOX_IMAGE is unset -- cannot make the sandbox image available" >&2
    exit 1
  fi
  egress_image="$(env_value AURA_SANDBOX_EGRESS_IMAGE)"
  if [ -f docker/aura-sandbox/Dockerfile ]; then
    # A repo build context is present (a local/dev install run from a checkout) -- build
    # the same two images `make sandbox-images` builds, against the CONFIGURED refs so
    # the deployed image matches what .env actually names.
    docker build -f docker/aura-sandbox/Dockerfile -t "$sandbox_image" . || {
      echo "FAIL: could not build the sandbox box image ($sandbox_image)" >&2
      exit 1
    }
    if [ -n "$egress_image" ]; then
      docker build -f docker/aura-egress/Dockerfile -t "$egress_image" . || {
        echo "FAIL: could not build the sandbox egress image ($egress_image)" >&2
        exit 1
      }
    fi
    return 0
  fi
  # The documented path: an appliance never builds -- it pulls the published edge/pinned
  # tags scripts/install.sh already resolved into .env (Makefile's own sandbox-images
  # target comment: "An appliance never runs this -- it pulls the published edge tags").
  docker pull "$sandbox_image" || {
    echo "FAIL: could not pull the sandbox box image ($sandbox_image)" >&2
    exit 1
  }
  if [ -n "$egress_image" ]; then
    docker pull "$egress_image" || {
      echo "FAIL: could not pull the sandbox egress image ($egress_image)" >&2
      exit 1
    }
  fi
}

ensure_internal_env_secrets() {
  command -v openssl >/dev/null 2>&1 || {
    echo "FAIL: openssl is required to generate Aura internal secrets." >&2
    exit 1
  }
  ensure_generated_env_secret POSTGRES_PASSWORD 32
  ensure_generated_env_secret AURA_ACCESS_TOKEN 32
  ensure_generated_env_secret AURA_AUTHULA_SECRET 32
  # ArcadeDB holds the memory, one database per identity. compose fail-fasts on
  # all three, and it interpolates the whole file before selecting a service, so
  # a missing one aborts every compose invocation.
  ensure_generated_env_secret ARCADEDB_PASSWORD 32
  ensure_generated_env_secret ARCADEDB_APP_PASSWORD 32
  ensure_generated_env_secret AURA_ARCADEDB_TENANT_SECRET 32
  # Gofer seals stored mail credentials with the first and opens its instance routes (where Aura
  # hands over the provider apps) with the second; the team CRM (aura-crm) has its own
  # database role and Laravel key; appliance_posture.sh adds them all on an update.
  ensure_generated_env_secret AURA_GOFER_SECRET_KEY 32
  ensure_generated_env_secret AURA_GOFER_ADMIN_SECRET 32
  ensure_generated_env_secret AURA_CRM_DB_PASSWORD 32
  # The CRM's own Garage key, in Garage's form (GK and 24 hex): its files' bucket.
  ensure_generated_env_secret AURA_CRM_OBJECTSTORE_ACCESS_KEY 12 GK
  ensure_generated_env_secret AURA_CRM_OBJECTSTORE_SECRET_KEY 32
  # The base64: form `php artisan key:generate` writes: 32 random bytes, which Laravel's
  # AES-256-CBC cipher requires.
  [ -n "$(env_value AURA_CRM_APP_KEY)" ] || set_env_value AURA_CRM_APP_KEY "base64:$(openssl rand -base64 32)"
  ensure_objectstore_env_secrets
  ensure_embed_provenance
  ensure_env_default ARCADEDB_APP_USER "aura_memory"
  ensure_env_default ARCADEDB_DATABASE "aura_memory"
  ensure_env_default AURA_IMAGE "${AURA_IMAGE:-$DEFAULT_IMAGE}"
  ensure_edge_channel_env

  # Observability is an appliance default, not a hidden profile an operator must
  # remember after every reboot. Preserve additional profiles and explicit off
  # switches. The in-stack tracing endpoint is compose's, not this file's.
  profiles="$(env_value COMPOSE_PROFILES)"
  case ",${profiles}," in
    *,observability,*) ;;
    ,,) set_env_value COMPOSE_PROFILES observability ;;
    *) set_env_value COMPOSE_PROFILES "${profiles},observability" ;;
  esac
  ensure_env_default AURA_OTEL_EXPORTER otlp
  ensure_env_default AURA_OBSERVABILITY_CHECK_ENABLED true
  if [ "$APPLIANCE" -eq 1 ]; then
    bash "${AURA_PAYLOAD_DIR:-$INSTALL_DIR}/scripts/appliance_posture.sh" .env
  fi
}

ensure_objectstore_public_endpoint() {
  if [ -n "$(env_value AURA_OBJECTSTORE_PUBLIC_ENDPOINT)" ]; then
    return
  fi
  set_env_value AURA_OBJECTSTORE_PUBLIC_ENDPOINT "https://$(host_for_summary)"
}

write_env_if_missing() {
  if [ -f .env ]; then
    ensure_internal_env_secrets
    chmod 600 .env
    return
  fi

  command -v openssl >/dev/null 2>&1 || {
    echo "FAIL: openssl is required for secret generation." >&2
    exit 1
  }

  pg_pw="$(openssl rand -hex 32)"
  access_token="$(openssl rand -hex 32)"
  objectstore_access_key="GK$(openssl rand -hex 12)"
  objectstore_secret_key="$(openssl rand -hex 32)"
  garage_rpc_secret="$(openssl rand -hex 32)"
  garage_admin_token="$(openssl rand -hex 32)"
  authula_secret="$(openssl rand -hex 32)"
  aura_image="${AURA_IMAGE:-$DEFAULT_IMAGE}"

  umask 077
  cat > .env <<EOF
POSTGRES_PASSWORD=${pg_pw}
POSTGRES_USER=aura
POSTGRES_DB=aura
POSTGRES_HOST=127.0.0.1
POSTGRES_PORT=5432

AURA_IMAGE=${aura_image}
AURA_ACCESS_TOKEN=${access_token}
AURA_AUTHULA_SECRET=${authula_secret}
# Appliance upgrades enforce the same strict posture as a fresh install.
AURA_PROFILE=single_user_hardened
AURA_MUSR_ISOLATION=true
AURA_SANDBOX_IMAGE=ghcr.io/chetto1983/aura-sandbox:edge
AURA_HTTPS_PORT=443
AURA_AGUI_PORT=9080
AURA_SETUP_PORT=9081
AURA_WHATSAPP_MCP_PORT=8092
AURA_ARCADEDB_MCP_PORT=8096
AURA_BACKUP_DIR=./backups
COMPOSE_PROFILES=observability
AURA_OTEL_EXPORTER=otlp
AURA_OBSERVABILITY_CHECK_ENABLED=true

AURA_OBJECTSTORE_ACCESS_KEY=${objectstore_access_key}
AURA_OBJECTSTORE_SECRET_KEY=${objectstore_secret_key}
GARAGE_RPC_SECRET=${garage_rpc_secret}
AURA_GARAGE_ADMIN_TOKEN=${garage_admin_token}
EOF
  # The heredoc above is the fresh-install template and it WILL drift: compose
  # fail-fasts on every `:?` variable and interpolates the whole file before it
  # selects a service, so one missing name aborts every compose invocation — including
  # `ps`. Rather than list them twice, hand the file to the same idempotent filler the
  # already-have-a-.env path uses; it only writes keys that are absent. Counting them
  # here is what rotted last time: `grep -oE '\$\{[A-Z_]+:\?' compose.yaml | sort -u`
  # is the live count, and this installer must cover all of it.
  ensure_internal_env_secrets
  chmod 600 .env
}

# Records, under the names the updater reads (deploy/aura-image-update.sh), the aura image the
# stack runs and the payload it was brought up with -- but only when that payload is the one
# the image carries. Without the record the first tick took the installed build for a new one
# and restarted every service that mounts a payload file (lab VM, 2026-10-14); with a payload
# the image does not carry, an apply is exactly what the tick owes, so any record goes.
record_applied_update() {
  rm -f update/applied-image payload_manifest.applied
  image_manifest="$(mktemp)"
  if container="$(docker create "$1" 2>/dev/null)"; then
    if docker cp "$container:/usr/share/aura/payload/payload_manifest.txt" "$image_manifest" >/dev/null 2>&1 \
      && sha256sum --check --quiet --strict "$image_manifest" >/dev/null 2>&1; then
      install -m 0644 "$image_manifest" payload_manifest.txt
      install -m 0644 "$image_manifest" payload_manifest.applied
      docker image inspect --format '{{.Id}}' "$1" > update/applied-image
    fi
    docker rm -f "$container" >/dev/null 2>&1 || true
  fi
  rm -f "$image_manifest"
}
