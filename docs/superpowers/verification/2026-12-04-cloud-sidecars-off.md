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

## Task 2, live in the cloud dev container (2026-12-04)

Operator, 2026-12-04: "Procedi". As with Task 1, this run was not on the lab VM: this session
cannot reach it. Task 2, Step 6 on the VM is still to do there.

### Tree and stack

- **Tree:** `7a1717a` (Task 2 is `123154d`; `7a1717a` is its payload manifest). The SPA was
  rebuilt from the same tree into a scratch worktree, not committed. That is why the daemon's
  version string carries `+dirty`.
- **Aura:** as in Task 1. It ran natively, on `single_user_hardened`, against a fresh
  `aura_e2e`, with `AURA_IN_CONTAINER=1`, the raw socket, and the shell loop that stands in for
  Compose's restart.
  - The env set `TTS_BASE_URL` and `AURA_STT_CLOUD_MODEL`. STT stayed in the cloud for the
    whole run, so its 1.6 GB model was not fetched again.
  - TTS started on the default local route: no `aura.settings` row.
- **The containers:** the same core three, plus `aura-stt` and `aura-tts`.
  - Both were created with `compose up --no-start`.
  - Both ran on the host network behind the egress proxy (run-only overlay).
- **Method:**
  - Scenes 1 and 3: Playwright drove the cockpit, signed in as the operator, in Italian.
  - Scene 2: `docker compose up -d`.
  - TTS requests: `POST /api/tts` with the operator's cockpit session.

### Scene 0: boot with TTS local and `aura-tts` never started

| Time (UTC) | Event |
|---|---|
| 13:18:05.8 | `aura serve` starts |
| 13:18:10.2 | the boot tick starts `aura-tts` (`action=start`, `state=starting`) |
| 13:19:40.3 | Docker reports it healthy |
| 13:19:40.8 | the loop's settle tick logs `state=running health=healthy` |

**This first start was slow, and its cause is not known (corrected 2026-12-04, Task 4).** This
text first blamed a download from Hugging Face. The model is in the image, and three later fresh
starts took 15.4 to 16.6 s (see "Task 4"). The warm start in scene 3 took 10 s.

- The healthcheck failed once past its 60 s `start_period`, without turning `unhealthy`.
- `POST /api/tts` then answered 200 in 2.25 s: 62 KB of MP3, 24 kHz mono.
- `GET /api/admin/sidecars` listed both containers:
  - `aura-stt`: `wanted=false`, `stopped`;
  - `aura-tts`: `wanted=true`, `running`, `healthy`.

### Scene 1: TTS to the cloud, from the cockpit

**Before:** the panel read "STT: cloud — container locale spento" and "TTS: locale — attivo".

**Path:** Settings → "Sidecar e backend cloud" → "Modello text-to-speech" →
`hexgrad/kokoro-82m` → "Salva impostazioni runtime" → "Riavvia Aura". The cockpit filled in
`AURA_TTS_CLOUD_VOICE=af_alloy` by itself.

| Time (UTC) | Event |
|---|---|
| 13:21:02.6 | "Riavvia Aura" clicked |
| 13:21:07.7 | the old process exits 0 |
| 13:21:08.7 | the new process starts |
| 13:21:13.2 | the page reloads by itself |
| 13:21:13.5 | `aura-tts` exits; the loop logs `state=stopped wanted=false action=stop` |
| 13:21:16.3 | the cockpit reads "TTS: cloud — container locale spento" |

The stop came 10.9 s after the click.

**The routing.** `POST /api/tts` then answered 502. The daemon logged
`multimodal sidecar tts: HTTP 401`: OpenRouter, called with no key. The request went to the
cloud, not to the stopped container, where the connection would have been refused. No cloud
voice was produced.

### Scene 2: `docker compose up -d aura-tts` from outside

| Time (UTC) | Event |
|---|---|
| 13:22:05.4 | `compose up -d aura-tts` |
| 13:22:15.6 | the loop's next tick stops it again, logged with `action=stop` |

The stop came 10.2 s after the `up`. The 60 s tick happened to fall soon after it (Review Focus 3).

### Scene 3: back to local, from the cockpit

**Path:** the same field → "Usa il sidecar locale" → save → "Riavvia Aura". After the automatic
reload the page was not reloaded again.

| Time (UTC) | Event |
|---|---|
| 13:22:31.2 | "Riavvia Aura" clicked |
| 13:22:37.3 | the new process starts |
| 13:22:41.1 | the loop starts `aura-tts` (`action=start`) |
| 13:22:44.4 | the cockpit reads "TTS: locale — avvio in corso" |
| 13:22:51.4 | the first passing healthcheck |
| 13:22:56.3 | the loop's settle tick logs `state=running health=healthy` |
| 13:22:57.8 | the cockpit reads "TTS: locale — attivo", with no reload |

**A real synthesis after the switch back.** `POST /api/tts` answered 200 in 1.08 s, with 53 KB of
MP3.

### Memory, this host

STT was in the cloud and stopped in both rows.

| TTS route | `aura-tts` | Host memory in use (`free -m`) |
|---|---|---|
| local (healthy, after one synthesis) | 1.09 GiB | 2948–2959 MiB |
| cloud (container exited) | not running | 1787–1789 MiB |

- **TTS:** the difference is about 1166 MiB, which is `aura-tts`.
- **With STT:** together with Task 1's 1736 MiB, cloud speech frees about 2.8 GiB on this host.
  The figure is recorded in prd.md §17, 2026-12-04.

### Gates on the committed tree

- **Go:**
  - `go test -race` on `internal/localsidecars` (97.9%);
  - the `cmd/aura` wiring test, now driving both speech sidecars, and the admin-gate test.
- **Web:**
  - vitest on `src/settings` and `src/i18n`: 65 files, 850 tests;
  - `tsc`, `oxlint --type-aware` and prettier on the touched files.
- **Pre-commit hooks:** gofmt, vet, lint, file-size and dup, on `123154d`.

### What this does not prove

- **The lab VM and the clients' machines**, as for Task 1.
- **A cloud voice.** There was no OpenRouter key, so no spoken reply came through the cloud,
  neither on the web route nor on Telegram. The 401 shows the route, not the voice.
- **Telegram voice notes**, in either direction.
- **The socket proxy as the loop's path**, as for Task 1.
- **No real model ran.** No chat turn was needed.

## Final whole-branch review (2026-12-04)

An independent reviewer read `d62d10c..5288cbb` against the spec, the plan and CLAUDE.md, and
reran the package tests. It found one Important and six Minors. Every one is fixed, in
`df25e08` and in the docs commit that carries this section.

### Important: the installer's `--wait` against the loop

- **The defect.** `scripts/install.sh:571` runs `docker compose up -d --wait --wait-timeout 300`,
  and re-running the installer is supported. On a host that routes speech to the cloud, the
  loop's tick could stop `aura-tts` while it was still starting. Compose then fails the whole
  `up`, and `set -e` would abort the installer on a stack that was fine.
- **Reproduced on this stack**, TTS in the cloud, aura `5288cbb`:
  - When `up --wait` led the tick by about 3.5 s, compose won: Kokoro ignores SIGTERM while it starts,
    so the stop waited 10 s for SIGKILL, and it turned healthy first.
  - When `up --wait` started 0.3 s before the tick:

    | Time (UTC) | Event |
    |---|---|
    | 13:38:30.7 | `compose up -d --wait --wait-timeout 300 aura-tts` |
    | 13:38:30.95 | the container starts; the tick stops it while it is still starting |
    | 13:38:41.2 | SIGKILL after the 10 s grace, exit 137 |
    | 13:38:41.6 | compose: "container aura-tts exited (137)", exit 1 |

- **The fix, `df25e08`.**
  - An unwanted container whose health is `starting` is left to finish, and reported as
    `starting`.
  - It is stopped one 5 s settle tick after its health settles.
  - One that is already settled at boot is still stopped at once.
  - Test: `TestLoopLetsAnUnwantedStartingContainerSettle`.
- **Live rerun on `df25e08`, with the same 0.3 s lead:**

  | Time (UTC) | Event |
  |---|---|
  | 13:43:06.0 | `compose up -d --wait --wait-timeout 300 aura-tts` |
  | 13:43:06.4 | the tick sees it starting and leaves it (`state=starting health=starting`) |
  | 13:43:16.6 | the first passing healthcheck |
  | 13:43:16.9 | compose: "Healthy", exit 0 |
  | 13:43:27.8 | the loop stops it (`action=stop`), exit 0 |

### Minors

| # | Finding | Fixed in |
|---|---|---|
| 2 | `aura-tts` has no volume, so a freshly created one fetches from Hugging Face at first start (the 90 s of scene 0, Task 2), against the spec's "no download is needed" | withdrawn by measurement in Task 4: the model is in the image, and fresh starts take 15–17 s |
| 3 | The plan's constraints still said `unhealthy` means `start_failed` and that the route used `callerIsAdmin`; the spec's endpoint shape had no `backend` and no envelope | plan and spec corrected |
| 4 | A container the loop started, that ran and was then stopped by hand, read "did not start" | `df25e08`: it reads `stopped`. Test: `TestLoopStartedThenStoppedIsStopped` |
| 5 | A running but unhealthy line never refreshed on its own, and its dot was green | `df25e08`: the daemon and the cockpit re-check it every 5 s, and the dot is the warning colour |
| 6 | `aura-media-index` reads the STT setting on each run, so between saving STT back to local and the restart it posts to a stopped `aura-stt` | `7161375`, Task 4: the loop follows the saved setting too |
| 7 | The `dockerClientFromEnv` comment cited moby client v0.5.0 | `df25e08`: it cites v0.6.3 (`client.go:190-261`), and the code was rechecked: no network I/O |

### Gates on `df25e08`

- **Go:**
  - `go test -race` on `internal/localsidecars`: 98.0%;
  - pre-commit gofmt, vet, lint, file-size and dup.
- **Web:**
  - vitest on `sidecarsApi.test.ts` and `SidecarStatus.test.tsx`: 23 tests;
  - `tsc`, `oxlint --type-aware` and prettier.

### What this does not prove

- **A real installer run.** The race was reproduced with `compose up -d --wait` on one service,
  not through `scripts/install.sh` on a client host.
- **STT under the same race.** STT's first start downloads 1.6 GB, and its volume was empty here.
  The rule is the same, and the unit test covers it.

## Task 4: follow-ups from the final review (2026-12-04)

Operator, 2026-12-04: "Sistema i bachi trovati". Two Minors were still open: 2 and 6.

### Tree and stack

- **Tree:** `7161375`. `aura` and `aura-media-index` were built from it and ran natively.
- **Daemon:** `aura serve` with `AURA_IN_CONTAINER=1`, under a supervisor that restarts it on
  `POST /api/admin/restart`.
  - **Its boot environment routes STT locally:** `STT_BASE_URL=http://127.0.0.1:9000/v1`,
    `STT_MODEL=large-v3-turbo`, `STT_LANGUAGE=it`, and no cloud model.
  - **Database:** a fresh disposable `aura_e2e`, with 146 migrations.
  - **LLM:** the `aura-model-in-the-loop` endpoint. No turn was driven: the LLM is not on this
    path.
- **Sidecars:** the real `aura-stt` and `aura-tts` images, on the host network, as in Tasks 1 and 2.
- **The cockpit:** driven through its HTTP API by `cockpit.py`. The settings were saved with
  `PUT /api/settings/AURA_STT_CLOUD_MODEL` and applied with `POST /api/admin/restart`, as the
  panel does. The status came from `GET /api/admin/sidecars`.
- **The note:** a 24 kHz WAV of Italian speech, the TTS output of Task 2.

### Minor 2 is withdrawn by measurement

The review read "`aura-tts` has no volume, so a freshly created one fetches from Hugging Face",
and scene 0 of Task 2 blamed its 90 s on that.

- **The image says otherwise.** The model is in it: 335 MB under `/app/api/src/models/v1_0`.
  `entrypoint.sh` runs `download_model.py`, which checks the file is there and asks the Hub for
  two configs, with a 3 s timeout each.
- **Three fresh containers** (`docker rm -f aura-tts`, then `compose up -d` through the
  measurement overlay, polling `State.Health.Status` every second):

  | Run | Healthy after |
  |---|---|
  | plain | 15.4 s |
  | after `echo 3 > /proc/sys/vm/drop_caches` | 15.4 s |
  | beside a cold start of Postgres, ArcadeDB and the embedder | 16.6 s |

- **The 90 s did not come back.** Its cause is not known.
- **Nothing changed in code.** The spec, prd.md §17 and scene 0 above are corrected.

### Minor 6: the loop follows the saved setting too

- **The bug.** `aura-media-index` reads `AURA_STT_CLOUD_MODEL` from `aura.settings` on each run.
  The loop read only the boot route. So between saving STT back to local and the restart,
  `aura-stt` stayed stopped and ingest's transcriptions failed.
- **The fix, `7161375`.** A sidecar is wanted while the boot route OR the saved route sends it
  locally.
  - The saved route is re-read at every tick.
  - An unreadable table falls back to the boot route.
  - A change of wanted clears the once-per-process start.

**Scene A: STT to the cloud, saved and restarted.**

| Time (UTC) | Event |
|---|---|
| 14:52:30.4 | `aura-stt` running, healthy, wanted |
| | the cloud model saved, then the restart |
| 14:52:47.6 | the boot tick stops it (`action=stop`) |

**Scene B: STT back to local, saved, no restart.**

| Time (UTC) | Event |
|---|---|
| 14:54:25.66 | `PUT AURA_STT_CLOUD_MODEL ""` |
| 14:54:25.73 | `aura-media-index -kind audio note.wav` starts |
| 14:54:28.77 | it fails, exit 1: "stt: transcription failed after 3 attempts … connect: connection refused" |
| 14:54:47.8 | the next tick starts `aura-stt` (`state=starting wanted=true action=start`), 22 s after the save |
| 14:55:02.8 | the settle tick logs `state=running health=healthy`, 37 s after the save |
| 14:55:13 | `aura-media-index` runs again |
| 14:55:22 | it prints the transcription, exit 0, 48 s after the save |

The transcription: "Buongiorno, questa è una prova di misura per Aura. Il preventivo per il
cliente Rossi va inviato entro venerdì, con la pratica numero 42 allegata."

**Scene C: back to the cloud, saved, no restart.**

| Time (UTC) | Event |
|---|---|
| 14:55:22.0 | `PUT AURA_STT_CLOUD_MODEL "openai/whisper-large-v3"` |
| 14:56:03.0 | the next tick stops `aura-stt` (`action=stop`), 41 s after the save; `Exited (0)` |

Wanted is false here because both routes now send STT to the cloud: the daemon booted on the
cloud in scene A.

**Scene D: booted local, cloud saved, no restart.**

| Time (UTC) | Event |
|---|---|
| | `""` saved, then the restart |
| 14:56:34.9 | the boot tick starts `aura-stt` |
| 14:56:50.0 | running, healthy |
| 14:56:54 | `PUT AURA_STT_CLOUD_MODEL "openai/whisper-large-v3"`, no restart |
| 14:58:09 | after 75 s, the panel still reads `wanted=true running healthy`: `aura` still routes to it |
| 14:58:09 | the restart |
| 14:58:19.7 | the boot tick stops it (`action=stop`) |

### The window that is left

- **How long.** From the save to the loop's next tick, at most 60 s, plus the start, 15 s warm.
  Scene B measured 37 s.
- **What fails in it.** An `aura-media-index` run in the window fails, as in scene B. Ingest
  retries any failure other than a missing vision route (`cmd/aura-media-index/main.go:35-40`).
- **Why it is not closed.** Closing it means a wake-up from the settings API into the loop.
  Ingest already retries, and before Task 4 the window lasted until the restart.

### Gates on `7161375`

- **Go:**
  - `go test -race -count=1 -cover ./internal/localsidecars/`: 98.1%;
  - `go test -race -count=1 -run Sidecar ./cmd/aura/`: green, including
    `TestSidecarsWantedIsTheBootOrTheSavedRoute` (7 cases) and
    `TestWireLocalSidecarsStopsCloudRoutedSpeech`;
  - pre-commit gofmt, vet, lint, file-size and dup.

### What this does not prove

- **Ingest's own retry.** `aura-media-index` was run by hand, not by the ingest supervisor, so a
  retried file was not observed.
- **The saved route for TTS, live.** Only the unit test covers it. Nothing but `aura` reads the
  TTS row, so it only makes the container start before the restart.
- **A row removed with "Ripristina"**, which deletes it. The unit test covers it as the baseline;
  `cockpit.py` has no DELETE.
- **An unreadable `aura.settings`, live.** Only the unit test covers the fallback.
- **The 90 s first start's cause.**
- **The lab VM, a client host, and aura inside its own container**, as in Tasks 1 and 2.

## On the lab VM, after the merge (2026-12-04)

Operator, 2026-12-04: "Fai il merge", then "adesso sei sul mio pc con la vm accesa", and the
update applied with "Aggiorna subito".

### Tree and stack

- **Tree:** `361ece3`, the merge into `master`, as the `aura:edge` image the updater pulled.
  The update finished at 15:47:13 UTC ("the appliance is healthy").
- **aura inside its own container**, on the appliance's raw `/var/run/docker.sock`
  (`DOCKER_HOST` empty), with `AURA_IN_CONTAINER=1`.
- **The VM:** 8 vCPU, 15 GiB, CPU only. The sidecars ran from the stack's own images:
  `aura-whisper-server:2026.11.30.0634` and `kokoro-fastapi-cpu:v0.10.0`.
- **Driven through the cockpit's HTTP API** with the operator's session, as the panel does:
  - `PUT` or `DELETE /api/settings/<key>`;
  - `POST /api/admin/restart`;
  - `GET /api/admin/sidecars`.
- **Before:** no speech row in `aura.settings`, so STT and TTS were local. Both containers had
  been up for 25 h.
- **Memory:** "used" from `free -m`. It includes aura's own restarts, so it is an approximate
  figure.

### Scenes

| Time (UTC) | Event | Used MiB |
|---|---|---|
| 15:44:41 | the boot tick: both `running wanted=true healthy` | 6456 |
| 15:48:43.5 | `PUT AURA_STT_CLOUD_MODEL openai/whisper-large-v3`, then the restart | |
| 15:49:31.0 | the boot tick stops `aura-stt`, `Exited (0)` | 4715 |
| 15:49:52.9 | `PUT AURA_TTS_MODEL deepgram/aura-2`, then the restart | |
| 15:51:01.3 | the boot tick stops `aura-tts`, `Exited (137)`: Kokoro ignores SIGTERM | 3919 |
| 15:51:29.97 | **"Ripristina" on STT** (`DELETE`), no restart | |
| 15:52:02.9 | the next tick starts `aura-stt` (`action=start`), 33 s after the delete | |
| 15:53:11.3 | `running healthy`, 101 s after the delete: Whisper loads in 68 s on this CPU | 5588 |
| 15:53:40.5 | **"Ripristina" on TTS**, no restart | |
| 15:54:12.0 | the next tick starts `aura-tts`, 32 s after the delete | |
| 15:55:17 | a restart from the cockpit, made by the operator | |
| 15:55:51 | after the boot: both `running wanted=true healthy` | 6815 |
| 15:56:32 | `POST /api/tts` on the local route: 200, 74 924 B of MP3, 24 kHz mono, 4.9 s | |

- **Saved for real (15:56:47).** The operator saved their own cloud route in the cockpit:
  - STT `deepgram/nova-3`;
  - TTS `microsoft/mai-voice-2.1-flash`, voice `it-IT-Grant`.

  They restarted at 15:56:48.
- **What that restart cut.** It cut a `POST /api/stt` in flight: `context canceled`, 502 after
  21.7 s. The whisper server had already started on the 4.7 s clip.
- **After the boot, the ticks stopped both containers:**
  - `aura-stt` at 15:57:24.8, `Exited (0)`;
  - `aura-tts` at 15:57:28.6, `Exited (0)`.
- **The same clip, sent again at 15:57:26.** It was transcribed by the cloud route in 1.2 s:
  "Prova di misura: il preventivo per il cliente Rossi va inviato entro venerdì.", exactly the
  text sent to TTS. `aura-stt` was stopping and logged no request. It was one paid call, made
  without knowing the route had just changed.
- **End state, left as the operator set it:** both `wanted=false stopped`, used 3957 MiB.

### What this run shows

- **The stops.** The loop stops each speech sidecar after a cockpit save and restart.
- **"Ripristina" without a restart.** It starts the container again at the next tick: 32–33 s
  here. That is the deleted-row path, which before this run only a unit test covered.
- **The saving on this VM.** Both sidecars stopped: about 2.5–2.8 GiB.
  - **STT alone:** −1.70 GiB, as in the Docker measurement.
  - **TTS alone:** −0.78 GiB here, against −1.14 GiB in Docker.

### A new Minor (ledger)

- **The status reads `unknown` for about 14 s after a boot that stops Kokoro.**
- **Seen** 15:50:47–15:50:58.
- **Why.** The loop publishes the whole tick's status at its end. Kokoro's stop waits 10 s for
  SIGKILL, so both lines read `unknown` until then. The cockpit shows them as unknown in that
  window.
- **Fix:** publish each sidecar's status as soon as it is reconciled. Not fixed yet.

### What this does not prove

- **The socket-proxy path.** The VM runs on the raw socket.
- **A real installer run** on a client host (`up --wait`).
- **Ingest's own retry** of a file that failed in the window.
- **An unreadable `aura.settings`.**
- **Telegram voice** on either route.
- **The cloud TTS voice.** No cloud TTS call was made.
- **The 90 s first start's cause** (Task 4).
