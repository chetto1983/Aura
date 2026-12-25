#!/usr/bin/env bash
# Fetches and verifies the five files of faster-whisper large-v3-turbo, the model aura-stt
# loads (compose.yaml, STT_MODEL's default). The installer places them in the aura-stt-models
# volume from the host (ensure_stt_model, scripts/install_env.sh), so the sidecar's first start
# finds them on disk and does not need Hugging Face itself.
#
# The repository is the one faster-whisper resolves "large-v3-turbo" to
# (faster_whisper/utils.py, _MODELS), MIT-licensed. Sizes are from the hub's tree API at the
# pinned commit (https://huggingface.co/api/models/mobiuslabsgmbh/faster-whisper-large-v3-turbo/tree/<commit>);
# model.bin's SHA-256 is its lfs.oid there, and the four small files, which the API names by git
# blob id only, were hashed from the files that commit serves (2026-12-25).
set -euo pipefail

repo_commit="0a363e9161cbc7ed1431c9597a8ceaf0c4f78fcf"
repo_base="https://huggingface.co/mobiuslabsgmbh/faster-whisper-large-v3-turbo/resolve/${repo_commit}"
fetch_script_name="fetch_stt_model.sh"
artifact_names="model config preprocessor tokenizer vocabulary"

pin_artifact() {
  gguf_magic=0
  case "$artifact" in
    model)
      official_file="model.bin"
      official_bytes=1617884929
      official_sha256="e76620f83d5f5b69efd3d87e3dc180c1bd21df9fbebacfd4335e5e1efcc018da"
      ;;
    config)
      official_file="config.json"
      official_bytes=2263
      official_sha256="b0253ea6c0d3bea6b1e19e91a02acfd3b53f4467362efcb5a3e6b16c9b3a9b7e"
      ;;
    preprocessor)
      official_file="preprocessor_config.json"
      official_bytes=340
      official_sha256="7ccc62c6f2765af1f3b46c00c9b5894426835a05021c8b9c01eecb6dfb542711"
      ;;
    tokenizer)
      official_file="tokenizer.json"
      official_bytes=2710337
      official_sha256="297b13372ac43916285644fb9687add3cc62ee2a1adb60da3dc25cc94c1871fd"
      ;;
    vocabulary)
      official_file="vocabulary.json"
      official_bytes=1068114
      official_sha256="c69260f2ab26d659b7c398f9a2b2b48ed0df16c3b47d7326782fd9cba71690c1"
      ;;
    *) return 1 ;;
  esac
}

# shellcheck source=scripts/lib/pinned_fetch.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/pinned_fetch.sh"
pinned_fetch_main "$@"
