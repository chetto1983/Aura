#!/usr/bin/env bash
# Runs an aura-tts image as compose does, with no network, and checks that it speaks:
#
#   aura_tts_smoke.sh IMAGE
#
# Its unit tests run first, in the image, whose Python and libraries are the ones that ship.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
image=${1:?usage: aura_tts_smoke.sh IMAGE}

docker run --rm -u 0 -v "$PWD/services/tts/tests:/app/tts/tests:ro" --tmpfs /tmp "$image" \
  sh -c 'python -m ensurepip >/dev/null && python -m pip install -q --root-user-action=ignore pytest==9.2.0 && python -m pytest -q -p no:cacheprovider tts/tests'

name=aura-tts-smoke-$$
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
docker run -d --name "$name" --network none --read-only --tmpfs /tmp "$image" >/dev/null
docker exec -i "$name" python - <<'PY'
import json, time, urllib.error, urllib.request

base = "http://127.0.0.1:8880"
for _ in range(60):
    try:
        urllib.request.urlopen(base + "/health", timeout=2)
        break
    except OSError:
        time.sleep(1)
else:
    raise SystemExit("the service never became healthy")

for response_format, start in (("opus", b"OggS"), ("mp3", b"\xff")):
    body = {"input": "Lunedì, ore otto. Ci pensa Aura.", "voice": "nina", "response_format": response_format}
    begun = time.monotonic()
    with urllib.request.urlopen(base + "/v1/audio/speech", json.dumps(body).encode(), timeout=120) as answer:
        audio = answer.read()
    if not audio.startswith(start) or len(audio) < 5000:
        raise SystemExit(f"{response_format}: {len(audio)} bytes that are not speech")
    print(f"{response_format}: {len(audio)} bytes in {time.monotonic() - begun:.1f} s")
PY
