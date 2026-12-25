#!/usr/bin/env bash
# ensure_stt_model (scripts/install_env.sh): the installer places aura-stt's default model in the
# sidecar's volume from the host, in the hub-cache layout faster-whisper reads, so the sidecar's
# first start needs no Hugging Face of its own. Docker and the fetch script are stubs.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT

# shellcheck source=/dev/null
source "$repo_root/scripts/install.sh"

commit=0a363e9161cbc7ed1431c9597a8ceaf0c4f78fcf
snapshot="/var/lib/whisper/models--mobiuslabsgmbh--faster-whisper-large-v3-turbo/snapshots/$commit"

stt_case() {
  rm -rf "$fixture"/*
  mkdir -p "$fixture/scripts"
  printf '%s' "$1" > "$fixture/.env"
  printf '%064d' 5 > "$fixture/pin-sha"
  printf '%s' "${2:-}" > "$fixture/volume-sha"
  if [ "${3:-}" = running ]; then echo stt-cid > "$fixture/running"; fi
  cat > "$fixture/scripts/fetch_stt_model.sh" <<FETCH
#!/usr/bin/env bash
case "\$*" in
  *--show*)
    case "\$*" in
      *" model "*) file=model.bin ;; *config*) file=config.json ;; *preprocessor*) file=preprocessor_config.json ;;
      *tokenizer*) file=tokenizer.json ;; *vocabulary*) file=vocabulary.json ;;
    esac
    printf 'file     %s\nurl      https://huggingface.co/mobiuslabsgmbh/faster-whisper-large-v3-turbo/resolve/$commit/%s\nsha256   %s\n' \
      "\$file" "\$file" "\$(cat "\$(dirname "\$0")/../pin-sha")"
    ;;
  *) printf '%s\n' "\$*" >> "\$(dirname "\$0")/../fetch-calls" ;;
esac
FETCH
  chmod +x "$fixture/scripts/fetch_stt_model.sh"
}
docker() {
  printf '%s\n' "$*" >> "$fixture/docker-calls"
  case "$*" in
    *" create "* | *" restart "*) ;;
    *" ps -aq "*) echo stt-cid ;;
    *" ps -q --status running "*) cat "$fixture/running" 2>/dev/null || true ;;
    "run --rm "*sha256sum*) cat "$fixture/volume-sha" ;;
    "run --rm "*"mkdir -p"*) [ ! -e "$fixture/mkdir-fails" ] ;;
    "cp "*) printf '%s\n' "$3" >> "$fixture/cp-targets" ;;
    *) echo "FAIL: unexpected docker $*" >&2; exit 1 ;;
  esac
}
expect() { [ "$1" = "$2" ] || { echo "FAIL: $3: got '$1', want '$2'" >&2; exit 1; }; }

# Another STT_MODEL is the operator's own: nothing is fetched and docker is not touched.
(
  stt_case STT_MODEL=small
  cd "$fixture"
  out="$(ensure_stt_model)"
  case "$out" in *"aura-stt downloads it itself"*) ;; *) echo "FAIL: no word on the operator's model: $out" >&2; exit 1 ;; esac
  [ ! -e fetch-calls ] && [ ! -e docker-calls ] || { echo "FAIL: another STT_MODEL fetched or touched docker" >&2; exit 1; }
)
# The default: five files fetched once each into the pinned snapshot, refs/main naming the commit,
# and a sidecar that was not running is not restarted.
for model in "" "STT_MODEL=large-v3-turbo"; do (
  stt_case "$model"
  cd "$fixture"
  ensure_stt_model >/dev/null
  expect "$(wc -l < fetch-calls | tr -d ' ')" 5 "fetches for STT_MODEL='$model'"
  expect "$(cat cp-targets)" "$(printf "stt-cid:$snapshot/%s\n" model.bin config.json preprocessor_config.json tokenizer.json vocabulary.json)" "docker cp targets"
  expect "$(grep -c 'mkdir -p' docker-calls)" 1 "the snapshot directory is prepared once"
  grep -q "printf %s '$commit' > '/var/lib/whisper/models--mobiuslabsgmbh--faster-whisper-large-v3-turbo/refs/main'" docker-calls \
    || { echo "FAIL: refs/main does not name the pinned commit: $(cat docker-calls)" >&2; exit 1; }
  ! grep -q ' restart ' docker-calls || { echo "FAIL: a sidecar that was not running was restarted" >&2; exit 1; }
); done
# Files replaced under a running sidecar restart it once; files already hashing to their pins are
# neither fetched nor restarted.
(
  stt_case "" "" running
  cd "$fixture"
  ensure_stt_model >/dev/null
  expect "$(grep ' restart ' docker-calls)" "compose restart aura-stt" "the restart"
  rm -f fetch-calls cp-targets docker-calls
  printf '%064d' 5 > volume-sha
  ensure_stt_model >/dev/null
  [ ! -e fetch-calls ] && [ ! -e cp-targets ] && ! grep -q ' restart ' docker-calls \
    || { echo "FAIL: files already hashing to their pins were fetched or restarted" >&2; exit 1; }
)
# A volume that cannot be prepared stops the install with a message, before any download.
(
  stt_case ""
  cd "$fixture"
  touch mkdir-fails
  err="$( (ensure_stt_model) 2>&1 >/dev/null)" && { echo "FAIL: an unprepared volume passed" >&2; exit 1; }
  expect "$err" "FAIL: could not prepare the speech-to-text model directory in the aura-stt volume" "the failure"
  [ ! -e fetch-calls ] || { echo "FAIL: a model was fetched into a volume that could not be prepared" >&2; exit 1; }
)
unset -f docker

echo "ok: the installer places aura-stt's pinned model in its volume from the host"
