#!/usr/bin/env bash
# fetch_stt_model.sh pins the five files faster-whisper loads for large-v3-turbo at one commit,
# and refuses a file that is not the pinned one (scripts/lib/pinned_fetch.sh's contract).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
script="$repo_root/scripts/fetch_stt_model.sh"
fixture_root="$(mktemp -d)"
trap 'rm -rf "$fixture_root"' EXIT

# Every artifact names its file at the pinned commit, and none is a GGUF.
want="model.bin config.json preprocessor_config.json tokenizer.json vocabulary.json"
got=""
for artifact in model config preprocessor tokenizer vocabulary; do
  pin="$(bash "$script" --artifact "$artifact" --show)"
  file="$(printf '%s\n' "$pin" | awk '$1 == "file" { print $2 }')"
  url="$(printf '%s\n' "$pin" | awk '$1 == "url" { print $2 }')"
  [ "$url" = "https://huggingface.co/mobiuslabsgmbh/faster-whisper-large-v3-turbo/resolve/0a363e9161cbc7ed1431c9597a8ceaf0c4f78fcf/$file" ] \
    || { echo "FAIL: $artifact is not pinned at the commit: $url" >&2; exit 1; }
  got="${got:+$got }$file"
done
[ "$got" = "$want" ] || { echo "FAIL: the artifacts are '$got', want '$want'" >&2; exit 1; }

# The pinned size and hash pass, anything else is refused and leaves nothing behind.
payload="$fixture_root/config.json"
printf '{"fixture": "config"}' > "$payload"
bytes="$(wc -c < "$payload" | tr -d ' ')"
sha="$(sha256sum "$payload" | awk '{print $1}')"
target="$fixture_root/cache/config.json"
bash "$script" --artifact config "$target" "file://$payload" "$bytes" "$sha" >/dev/null
cmp "$payload" "$target"
rm -f "$target"
if bash "$script" --artifact config "$target" "file://$payload" "$bytes" "$(printf '%064d' 0)" >/dev/null 2>&1; then
  echo "FAIL: a file with the wrong SHA-256 was kept" >&2
  exit 1
fi
[ ! -e "$target" ] && ! compgen -G "$fixture_root/cache/*.partial.*" >/dev/null \
  || { echo "FAIL: a refused download left a file behind" >&2; exit 1; }
if bash "$script" --artifact nope "$target" >/dev/null 2>&1; then
  echo "FAIL: an unknown artifact was accepted" >&2
  exit 1
fi

echo "ok: fetch_stt_model.sh pins large-v3-turbo's five files and refuses any other"
