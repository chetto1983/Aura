#!/usr/bin/env bash
# d1-3B on 127.0.0.1:18091 for decide_arm.py. serve.sh gpu | cpu | stop
set -euo pipefail
docker rm -f documents-fill-d1 >/dev/null 2>&1 || true
[ "${1:-gpu}" = stop ] && exit 0
where=(--gpus all)
layers=99
[ "${1:-gpu}" = cpu ] && where=(--cpus 4) && layers=0
docker run -d --name documents-fill-d1 "${where[@]}" -p 127.0.0.1:18091:8080 --memory 6g \
  -v /mnt/d/Aura/output/d1-italian-email-200:/m:ro ghcr.io/ggml-org/llama.cpp:server-cuda-v1.1.1 \
  -m /m/d1-3B-Q4_K_M.gguf --host 0.0.0.0 --port 8080 -ngl "$layers" -np 1 -c 4096 -b 1024 -ub 512 -t 4 >/dev/null
for _ in $(seq 1 120); do
  curl -sf http://127.0.0.1:18091/health >/dev/null && echo ready && exit 0
  sleep 1
done
docker logs --tail 30 documents-fill-d1
exit 1
