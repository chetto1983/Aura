#!/usr/bin/env bash
# extract_aura.py in the ingest image, with no network: nothing here can reach a model.
set -euo pipefail
R=/mnt/d/Aura
docker run --rm --name documents-fill-tika --network none --cpus 4 --memory 3g --entrypoint python \
  -e PYTHONDONTWRITEBYTECODE=1 -e PYTHONPATH=/app -e ARCADEDB_PASSWORD=unused -e AURA_EMBED_SPACE=unused \
  -e AURA_INGEST_IDENTITY_ID=00000000-0000-0000-0000-000000000000 -e AURA_INGEST_S3_BUCKET=unused -e AURA_INGEST_S3_ACCESS_KEY_ID=unused \
  -e AURA_INGEST_S3_SECRET_ACCESS_KEY=unused \
  -v "$R/services/ingest:/app/ingest:ro" -v "$R/spikes/documents-fill:/spike:ro" \
  -v "$R/.superpowers/research/2026-12-27-paperless-ngx/corpus:/corpus:ro" aura-ingest:local /spike/extract_aura.py /corpus \
  > /mnt/d/tmp/documents-fill/aura.json
