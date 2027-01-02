# Aura's local voice: Libra TTS on the CPU behind the OpenAI /v1/audio/speech endpoint
# (services/tts). The model is in the image, so the service starts with no internet.

FROM python:3.15-slim-bookworm@sha256:d774b04182cb28e408cc2857045ca7de23fcd4e813e901ea7c7038c0f43c8017 AS model
WORKDIR /model
COPY docker/aura-tts/model.sha256 docker/aura-tts/requirements-compress.txt docker/aura-tts/compress.py /build/
RUN pip install --no-cache-dir -r /build/requirements-compress.txt
# The files and their checksums are one list: a file the list does not name is not in the image.
RUN <<'FETCH'
python - <<'PY'
import hashlib, pathlib, time, urllib.request

base = "https://huggingface.co/Ekam/Libra-TTS/resolve/a29b9e64155bffd08966f180502ca412cb358c92/"
for line in pathlib.Path("/build/model.sha256").read_text().splitlines():
    digest, name = line.split()
    path = pathlib.Path(name)
    path.parent.mkdir(exist_ok=True)
    for attempt in (1, 2, 3):
        try:
            urllib.request.urlretrieve(base + name, path)
            break
        except OSError:
            if attempt == 3:
                raise
            time.sleep(attempt * 20)
    with path.open("rb") as file:
        if hashlib.file_digest(file, "sha256").hexdigest() != digest:
            raise SystemExit(f"{name} is not the file pinned")
PY
FETCH
# The decoder makes the sound and stays whole; these two only choose what it will say.
RUN for part in talker predictor; do \
      python /build/compress.py onnx/$part.onnx /build/$part.onnx && mv /build/$part.onnx onnx/$part.onnx || exit 1; \
    done

FROM python:3.15-slim-bookworm@sha256:d774b04182cb28e408cc2857045ca7de23fcd4e813e901ea7c7038c0f43c8017
# A changed ARG re-runs every RUN after it; the builders pass scripts/apt_week.sh, so the base's
# packages are upgraded once a week (docker/aura-ingest/Dockerfile says why).
ARG APT_WEEK=""
RUN apt-get update && apt-get upgrade -y && rm -rf /var/lib/apt/lists/*
COPY docker/aura-tts/requirements.txt /tmp/requirements.txt
RUN pip install --no-cache-dir -r /tmp/requirements.txt && pip uninstall -y pip
COPY --from=model /model /model
COPY services/tts /app/tts
WORKDIR /app
# ONNX Runtime 1.32 reports to mobile.events.data.microsoft.com unless told not to. An appliance
# reports to no one.
ENV LIBRA_MODEL=/model \
    ORT_DISABLE_TELEMETRY=1 \
    HF_HUB_OFFLINE=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1
USER nobody
EXPOSE 8880
CMD ["python", "-m", "tts.server"]
