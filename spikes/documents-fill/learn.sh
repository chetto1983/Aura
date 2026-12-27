#!/usr/bin/env bash
# learn_arm.py in a throwaway container: 4 CPUs, 2 GB, the repository read only except results/.
set -euo pipefail
R=/mnt/d/Aura
H=$R/spikes/documents-fill
docker image inspect documents-fill-sk >/dev/null 2>&1 || docker build -q -t documents-fill-sk - <<'D'
FROM python:3.12-slim
RUN pip install --no-cache-dir scikit-learn==1.9.1 tantivy
D
docker run --rm --name documents-fill-sk --cpus 4 --memory 2g -e OMP_NUM_THREADS=4 -e OPENBLAS_NUM_THREADS=4 \
  -e PYTHONDONTWRITEBYTECODE=1 -v "$R:$R:ro" -v "$H/results:$H/results" \
  -v /mnt/d/tmp/documents-fill:/mnt/d/tmp/documents-fill:ro -w "$H" documents-fill-sk python learn_arm.py "$@"
