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

## Task 1, live in the cloud dev container (2026-12-04)

Operator, 2026-12-04: "Parti pure". This run was not on the lab VM: this session cannot reach it.
Task 1, Step 1 (the VM's own figures) and Step 7 (the live run on the VM) are still to do there.

### Tree and stack

- **Tree:** `8f81b2d` for scenes 1 to 3, and `7e288d6`, the log fix below, for scene 4. The SPA
  was rebuilt from the same tree into `internal/webui/dist` of a scratch worktree, not committed.
- **Aura:** `aura serve` ran natively, on the `single_user_hardened` profile, against a disposable
  database `aura_e2e`, with `AURA_IN_CONTAINER=1` forced so the loop runs.
  - Docker was reached through the raw socket (`DOCKER_HOST` unset), as in the default install.
  - A shell loop restarted it on a clean exit, standing in for Compose's
    `restart: unless-stopped`. The cockpit's "Riavvia Aura" therefore ran its real path: 202, a
    drain, exit 0, then a new process.
- **The containers:** `aura-postgres`, `aura-arcadedb`, `aura-llama-embed` and `aura-stt`, from
  `compose.yaml`, `compose.cpu.yaml` and `.github/compose.ci-cache.yaml`, plus a run-only overlay:
  - Docker Hub answered 429, so Postgres and ArcadeDB came from `mirror.gcr.io` at the same
    digests;
  - `aura-stt` ran on the host network, behind this sandbox's egress proxy, to download its model.
- **Method:**
  - Scenes 1 and 3 were driven through the cockpit by Playwright, signed in as the operator, in
    Italian: the same clicks the operator makes.
  - Scene 2 used `docker compose up -d`.
  - Scene 4 used `cockpit.py`, the operator's API session.
  - Container events came from `docker events`, and the loop's lines from the daemon's log.

### Scene 1: STT to the cloud, from the cockpit

**Path:** Settings → "Sidecar e backend cloud" → "Modello cloud speech-to-text" →
`openai/whisper-large-v3` → "Salva impostazioni runtime" → "Riavvia Aura".

| Time (UTC) | Event |
|---|---|
| 12:39:27.5 | "Riavvia Aura" clicked; the note named `AURA_STT_CLOUD_MODEL` |
| 12:39:32.6 | the old process exits 0 after its drain |
| 12:39:33.6 | the new process starts |
| 12:39:37.4 | `aura-stt`: kill, stop, die. The loop logs `state=stopped wanted=false` |
| 12:39:38.1 | the page reloads by itself (the restart watch) |
| 12:39:41.2 | the cockpit line reads "STT: cloud — container locale spento" |

The stop came 3.8 s after the new process started, and 9.9 s after the click. `docker ps -a`
showed `aura-stt` as `Exited (0)`.

### Scene 2: `docker compose up -d` brings it back, and the loop stops it again

| Time (UTC) | Event |
|---|---|
| 12:39:54.4 | `compose up -d aura-stt`: start |
| 12:40:04.5 | healthy |
| 12:40:37.5 | the loop's next tick stops it: kill, stop, die |

The second stop came 43 s after the `up`, inside the 60 s interval (Review Focus 3).

**Found here and fixed:**
- **The second stop left no line in the log.** The loop logged only changes of state, and
  between two ticks the state had gone from stopped to stopped.
- **The fix, `7e288d6`:** every successful stop and start is logged with `action=stop` or
  `action=start`. A state that holds, and a failure that repeats, are still logged once.
- **Verified in scene 4.**

### Scene 3: back to local, from the cockpit

**Path:** the same field → "Usa il sidecar locale" → save → "Riavvia Aura". After the automatic
reload the page was not reloaded again, so the change of line is the panel's own 5 s poll.

| Time (UTC) | Event |
|---|---|
| 12:41:02.2 | "Riavvia Aura" clicked |
| 12:41:08.3 | the new process starts |
| 12:41:12.3 | the loop starts `aura-stt` (`state=starting`) |
| 12:41:15.5 | the cockpit line reads "STT: locale — avvio in corso" |
| 12:41:22.4 | Docker reports it healthy |
| 12:41:27.3 | the loop's settle tick sees it healthy (`state=running`) |
| 12:41:28.8 | the cockpit line reads "STT: locale — attivo", with no reload |

**A real transcription after the switch back.** `POST /api/stt` with the 9.2 s Italian note from
the pre-measurement, through the cockpit's session, answered 200 in 9.97 s. The text was right
(the same "42" as before), and the `aura-stt` log shows the `POST /v1/audio/transcriptions`.

### Scene 4: the log fix, live

**Steps:**
1. `PUT /api/settings/AURA_STT_CLOUD_MODEL`, then `POST /api/admin/restart`, both as the operator.
2. The boot tick stopped `aura-stt` at 12:43:08.1, logged with `action=stop`.
3. `compose up -d aura-stt` started it.
4. The next tick stopped it again at 12:44:08.2, logged with `action=stop`.

**Two lines, one per stop.** In between, `GET /api/admin/sidecars` still said `stopped`: the
status is the last tick's, so after an outside `up` it can be up to 60 s behind.

### Memory, this host

| STT route | `aura-stt` | Host memory in use (`free -m`) |
|---|---|---|
| cloud (container exited) | not running | 1903 MiB |
| local (idle, healthy, 20 s after start) | 1.689 GiB | 3639 MiB |

The difference is 1736 MiB, which is `aura-stt`.

### Gates on the committed tree

- **Go:**
  - `go test -race` on `internal/localsidecars` (97.9%) and `internal/dockerfind` (100%);
  - the `agui` route tests;
  - the `cmd/aura` wiring and admin-gate tests;
  - the whole `internal/sandbox/usersandbox` unit suite;
  - `golangci-lint` on the touched packages: 0 issues.
- **Web:**
  - vitest on `src/settings` and `src/i18n`: 65 files, 848 tests;
  - `tsc`, `oxlint --type-aware`, prettier, the lint contract and jscpd.
- **Pre-commit hooks:** gofmt, vet, lint, file-size and dup, on both commits.

### What this does not prove

- **The lab VM and the clients' machines.** That covers their Compose, their GPU, a real
  `restart: unless-stopped` of the `aura` container, and the real updater. All of that is Step 7
  on the VM.
- **The cloud transcription.** No OpenRouter key was set, so no voice note was transcribed
  through the cloud while `aura-stt` was stopped. That is also on the VM, with Telegram.
- **The socket proxy as the loop's path.** The proxy was measured to allow start and stop (first
  section), but the loop ran here over the raw socket.
- **These were checked by tests only, not live:**
  - a member refused with 403 (`TestDeploymentControlRoutesRequireAnAdmin`);
  - an unreachable daemon showing `unknown` and stopping nothing (`TestLoopUnknownStopsNothing`,
    `TestEngineDocker`);
  - the English lines (`SidecarStatus.test.tsx`).
- **No real model ran.** The LLM was the skill's hand endpoint, and no chat turn was needed.
