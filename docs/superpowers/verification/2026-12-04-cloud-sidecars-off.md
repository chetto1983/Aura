# Local model sidecars stop when the cockpit picks the cloud: measurements (2026-12-04)

Plan: [2026-12-04-cloud-sidecars-off.md](../plans/2026-12-04-cloud-sidecars-off.md).
Spec: [2026-12-04-cloud-sidecars-off-design.md](../specs/2026-12-04-cloud-sidecars-off-design.md).

## Pre-measurement, before any code (operator, 2026-12-04: "Hai docker puoi fare tutte le misure")

This run was not on the lab VM. Task 1, Step 1 still measures there, for the GPU, its Compose and
the operator's real setting.

### Where it ran

- **Host:** Claude's cloud dev container: 4 vCPU, 16 GiB RAM, no GPU, no IPv6.
- **Docker:** Docker 29.9.3 (API 1.56, minimum 1.40), Compose v5.7.1.
- **Definitions:** the three services ran from the repository's own `compose.yaml` and
  `compose.cpu.yaml` at `26b0895`, as project `auramisura`, with `AURA_EMBED_NGL=0` and dummy values
  for the unrelated required variables.
- **A measurement-only overlay:**
  - It gave `aura-stt` and `aura-tts` `network_mode: host`, plus this sandbox's egress proxy and its
    CA, so their first boot could reach Hugging Face. That changes the network path, not the image,
    the model or the limits.
  - It gave `docker-socket-proxy` `DISABLE_IPV6=1`.
- **Embedding model:** the GGUF was fetched by `scripts/fetch_embedding_model.sh` and copied into
  the volume, as the installer does.
- **Images:**

| Image | Size |
|---|---|
| `ghcr.io/remsky/kokoro-fastapi-cpu:v0.10.0` | 4.87 GB |
| `ghcr.io/ggml-org/llama.cpp:server-b11960` | 1.2 GB |
| `ghcr.io/chetto1983/aura-whisper-server:2026.11.30.0634@sha256:a2b96dec…` | 826 MB |

### Memory (`docker stats --no-stream`)

| Sidecar | Idle after its first boot | After one real request | Idle after a warm restart |
|---|---|---|---|
| `aura-stt` (large-v3-turbo, int8, CPU) | 1.824 GiB | 1.938 GiB | 1.688 GiB |
| `aura-tts` (Kokoro-82M, CPU) | 1.00 GiB | 1.264 GiB | 1.007 GiB |
| `aura-llama-embed` (EmbeddingGemma-300M Q8_0, CPU, `-ngl 0`) | 405 MiB | 449 MiB | 405 MiB |

- **STT and TTS together:** 2.7–3.2 GiB, so this is what cloud mode frees on a CPU host.
- **The embed sidecar alone:** about 0.4 GiB.
- **CPU at idle:** under 1% for all three.
- **The STT model loads at boot, not on first use.** The log reads "Loading model
  'large-v3-turbo' | device=cpu compute_type=int8 threads=2".

### Latency of one request

| Request | Time |
|---|---|
| TTS, a 150-character Italian sentence, `if_sara` | 2.63 s (wav), 2.86 s (opus) |
| STT of that opus (9.2 s of audio, beam 5) | 7.26 s, then 6.48 s |
| Embedding, one short sentence | 15–17 ms (three calls) |
| Embedding, 1,162 tokens | 0.86 s, then 0.81 s |

- **STT accuracy:** the transcript matched the text word for word, except that "quarantadue" became
  "42".
- **The embedding cost in cloud mode:** `.env.example` records the cloud embedder at 1.4–2.1 s per
  call. Aura makes one embedding call per turn, so moving it to the cloud costs about 1.4–2.1 s per
  turn against 15–17 ms locally, to free about 0.4 GiB.

### Start and stop

| Sidecar | First boot, to `healthy` | Warm restart, to HTTP 200 on `/health` | `docker stop` |
|---|---|---|---|
| `aura-stt` | 16.6 s, including the 1.6 GB model download | 6.2 s | 0.1 s |
| `aura-tts` | 10.4 s (model inside the image) | 10.5 s | 1.5 s |
| `aura-llama-embed` | 5.4 s | 1.0 s | 0.3 s |

- **Docker's `healthy` lags the HTTP 200 by up to 10 s,** because the healthchecks have
  `interval: 10s` and no `start_interval`.
- **The STT download time depends on bandwidth.** 1.6 GB took seconds here. At 50 Mbit/s it would
  take about 4.5 minutes, longer than the 120 s `start_period`.

### Disk that stays used while the containers are stopped

| What | Size |
|---|---|
| Images | about 6.9 GB in total |
| `aura-stt-models` volume | 1.622 GB |
| `aura-llama-embed` volume | 333.6 MB |

### Docker and Compose behaviour, measured on this host

| Check | Result |
|---|---|
| `docker stop aura-tts`, then `docker compose up -d aura-tts` | `running` again |
| `docker stop aura-tts`, then `up -d --no-deps --pull missing aura-tts` (the updater's per-service form) | `running` again |
| `docker stop aura-tts`, then `up -d --pull missing aura-stt aura-llama-embed` | `aura-tts` stays `exited` |
| The Docker daemon restarted (SIGTERM, then a new `dockerd`) with `aura-tts` stopped by hand and the other two running | the two came back; `aura-tts` stayed `exited` (`restart: unless-stopped`) |
| `GET /containers/json?all=1` on a stopped container | `Health: {"Status": "unhealthy"}`: the health of a stopped container is stale |

### Through `docker-socket-proxy`

The proxy ran with `compose.yaml`'s own definition (`tecnativa/docker-socket-proxy:3.4@sha256:027f9fa5…`,
`CONTAINERS=1 POST=1 EXEC=1 IMAGES=1 ...`), plus `DISABLE_IPV6=1`. The calls were made from a
container on the project network.

| Call | Answer |
|---|---|
| `GET /_ping` | 200 |
| `GET /v1.56/containers/json?all=1&filters={"name":["^/aura-tts$"]}` | 200 |
| `GET /v1.56/containers/aura-tts/json` | 200 |
| `POST .../aura-tts/start`, then again | 204, then 304 |
| `POST .../aura-tts/stop`, then again | 204, then 304 |
| `POST /containers/create` with no body, and `DELETE` of a missing name | 400 and 404 from the daemon. The proxy let both through, so `CONTAINERS=1` also allows create and delete. |

### A finding outside this plan's scope

**Without `DISABLE_IPV6=1` the proxy does not start on a host without IPv6.** haproxy exits with
"Binding [/tmp/haproxy.cfg:47] … cannot create receiving socket (Address family not supported by
protocol) for [:::2375]".
- The default Aura install is not affected: it uses the raw socket.
- An install that turns on the `sandbox` profile on an IPv6-less host would lose the Docker API, so
  every box tool would be denied.
- **Not fixed here.** The operator decides whether `compose.yaml` sets `DISABLE_IPV6` for the proxy.

### What this does not prove

- **The lab VM and the clients' machines.** Memory on another CPU or with another thread count is
  close, but not equal.
- **The embed sidecar on a GPU.** Its VRAM, and the RAM of the CUDA image, are not measured here.
- **Aura itself.** It did not run, so no loop existed yet: these are the sidecars and Docker alone.
- **The cloud latencies.** They are `.env.example`'s record, not measured here.
- **STT and TTS under concurrent load.** Each was measured alone.
