# Local model sidecars stop when the cockpit picks the cloud (2026-12-04)

## Intent

Aura is installed by us for clients. On a client's machine every backend can run in the cloud
(OpenRouter), chosen from the cockpit's Backends pane, but the three local model sidecars keep
running anyway: `aura-stt` (faster-whisper large-v3-turbo), `aura-tts` (Kokoro-82M) and
`aura-llama-embed` (EmbeddingGemma-300M on llama.cpp). They carry no profile in `compose.yaml`,
so every `docker compose up` starts them, and nothing ever stops them.

The operator wants the cockpit to be the only switch (operator, 2026-12-04: "Io farei tutto da
cockpit"). When a backend is on the cloud, its local container is stopped. When it goes back to
local, the container is started again.

## Goals, non-goals, anti-goals

- **Goal:** for STT and TTS, the local container runs if and only if the cockpit's setting, saved
  or the one `aura` booted on, routes that backend to it. Embeddings are out of scope (operator, 2026-12-04, on the measurement
  below).
- **Goal:** the cockpit shows each sidecar's state: wanted or not, running, stopped, starting,
  missing, or unknown.
- **Goal:** switching back to local works from the cockpit alone.
  - **STT keeps its model.** It stays in the `aura-stt-models` volume, so no download is needed,
    except in the case in "Calls made here", item 5.
  - **TTS has its model in the image (corrected 2026-12-04, plan Task 4).** Kokoro ships it under
    `/app/api/src/models/v1_0` (335 MB), so a freshly created `aura-tts` downloads nothing.
    - **Measured:** three fresh containers turned healthy in 15.4, 15.4 and 16.6 s.
    - **The 90 s of Task 2's first start.** It did not come back, and its cause is not known.
    - **The earlier reading.** The final review read it as a download from Hugging Face into a
      container with no volume. The image disproves it.
- **Non-goal: the other sidecars.** `aura-llm`, `aura-llama-decide` and `aura-ocr-vl` are already
  opt-in through profiles. `searxng`, `whatsapp`, `aura-gofer` and `aura-pim-mcp` are features,
  not cloud/local choices. They stay as they are.
- **Non-goal: lowering the peak at update.** Compose still starts all three sidecars on every
  `up`. The steady state drops; the peak stays where today's steady state is.
- **Non-goal: idle stop of a local sidecar that is in use.** The problem is cloud mode, not an
  idle local mode (see "LibreChat / Hermes").
- **Anti-goal: Aura creating or removing containers.** Aura only starts and stops containers that
  Compose already created. A missing container is reported, never created.
- **Anti-goal: the model reaching this.** No tool starts or stops a sidecar. The box keeps having
  no Docker socket.

## Measurement (2026-12-04, before any code)

The three sidecars were measured on a 4-vCPU, 16 GiB host with no GPU, using the repository's own
service definitions and the CPU overlay. Full record:
[verification/2026-12-04-cloud-sidecars-off.md](../verification/2026-12-04-cloud-sidecars-off.md).

| Sidecar | RAM idle → after one request | Warm restart to HTTP ready |
|---|---|---|
| `aura-stt` | 1.82 → 1.94 GiB | 6.2 s |
| `aura-tts` | 1.00 → 1.26 GiB | 10.5 s |
| `aura-llama-embed` | 405 → 449 MiB | 1.0 s |

- **STT and TTS are worth it.** Cloud mode frees 2.7–3.2 GiB on a CPU host.
- **The embed sidecar is not.**
  - **What its stop saves:** about 0.4 GiB.
  - **What it costs:** cloud mode turns its 15–17 ms per turn into 1.4–2.1 s, the cloud figure
    `.env.example` records.
  - **What it needs:** the grace, the hold and the preview start, which are the riskiest part of
    this design.
  - **So:** it is out of scope. The operator dropped it on 2026-12-04 ("Parti pure", on this
    recommendation).
- **The lab VM still measures in Task 1:** its own figures, the embed sidecar's VRAM if it runs on
  the GPU, and its Compose version. The figures then go into prd.md §17.

**What the measurement does not prove:** the GPU case, the clients' machines, and the cloud
latencies, which are recorded, not measured here.

## What exists (inventory, 2026-12-04, `d62d10c`)

**Docker access from the daemon.**
- `aura` already holds the Docker Engine API. By default it is the raw socket
  (`compose.yaml:355`, `/var/run/docker.sock`). Optionally it is `docker-socket-proxy`
  (`profiles: [sandbox]`, `CONTAINERS=1 POST=1`, ...), reached through `AURA_SANDBOX_DOCKER_HOST`.
- The client is `github.com/moby/moby/client` v0.6.3, built once with `client.New(client.FromEnv)`
  in `cmd/aura/serve_dispatch.go:354` (`buildSandboxRouter`).
- `internal/sandbox/usersandbox` already lists containers by exact name (`findBox`,
  `docker_backend_lifecycle.go:265`), and starts and stops them (`ContainerStart`, `ContainerStop`).

**The three sidecars** have fixed `container_name`s (`aura-stt`, `aura-tts`, `aura-llama-embed`),
`restart: unless-stopped`, and healthchecks:

| Sidecar | Healthcheck | `start_period` |
|---|---|---|
| `aura-stt` | `/health` or `/v1/models` | 120 s: the first boot downloads about 1.6 GB |
| `aura-tts` | `/health` | 60 s |
| `aura-llama-embed` | `/health` | 300 s |

`aura` and `aura-ingest` declare `depends_on: aura-llama-embed: condition: service_healthy`.

**The switches.**

| Backend | Setting | Cloud when | Read by |
|---|---|---|---|
| STT | `AURA_STT_CLOUD_MODEL` | non-empty | `aura` at boot (`cmd/aura/serve_voice.go`, `multimodal.STTConfigFrom`); `aura-media-index` on each run (`cmd/aura-media-index/main.go:217`, `OverlayEnv`) |
| TTS | `AURA_TTS_MODEL` | non-empty | `aura` at boot |
| Embeddings | `AURA_EMBED_MODEL` / `AURA_EMBED_CLOUD_BASE_URL` | `config.EmbedRouteKind(cfg.Embed) != config.EmbedLocal` (`internal/config/config_routes.go:50`) | `aura` at boot; `arcadedb-mcp`, which re-reads every 60 s and exits on a change (`cmd/arcadedb-mcp/space_watch.go`); the ingest supervisor on each 15 s tick (`internal/ingestsupervisor/supervisor.go:248`) |

- STT and TTS changes are boot-bound for `aura`: the setting is saved, and
  `POST /api/admin/restart` applies it (`internal/settings/settings.go` package comment;
  `internal/agui/settings_api.go:59-61`).
  - **`aura-media-index` does not wait for the restart (2026-12-04, final review).** It reads the
    STT setting on each run.
  - **So the loop follows the saved setting too (2026-12-04, plan Task 4).** See "Desired state".
  - **The window left.** It runs from the save to the loop's next tick, at most 60 s, plus the
    container's start, 15 s warm. In it `aura-media-index` posts to a stopped `aura-stt`.
  - **What happens to that file.** Ingest retries any failure other than a missing vision route
    (`cmd/aura-media-index/main.go:35-40`), so the file is transcribed on a later run.
- The embedding route changes only through a preview and a confirmed apply, and the apply
  restarts `aura` (`internal/agui/settings_embedding_route.go:228-268`).
- **The preview probes the route.** For a local route that is a real embed call to the sidecar. If
  the container is stopped, the probe fails and the cockpit shows `probe_failed`.

**What starts the stack.**
- **The installer** runs `docker compose up -d --wait --wait-timeout 300`
  (`scripts/install.sh:571`), and re-running it is supported. `--wait` fails the whole `up` when
  a container it waits on exits before it is healthy. Measured 2026-12-04, with the container
  stopped while starting: "container aura-tts exited (137)", exit 1. Found by the final review.
- **The updater** runs `docker compose up -d --pull missing`, for the whole stack or for `aura`
  alone (`deploy/aura-image-update.sh:504-520`), and `up -d --no-deps` for a single service (:361).
- **The host's boot** runs the same `up -d` through the systemd unit (`deploy/aura.service:25`).
- `restart_sidecar_if_replaced` in `scripts/install_env.sh:115` restarts a sidecar only if it is
  running.

**What the cockpit has.**
- The Backends group in `web/src/settings/ModelSettingsPanel.tsx`.
- The settings definitions in `web/src/settings/modelSettingsDefs.ts:247-253`.
- The embedding preview in `web/src/settings/EmbeddingRoutePreview.tsx`.
- The restart control (`RestartAuraControl`).

**What nothing has.** No code maps a setting to a container's lifecycle. There is no status of a
sidecar anywhere in the API or the cockpit.

## Docker and Compose facts this design rests on

Read on 2026-12-04. The Compose behaviour comes from docs plus `docker/compose` `main`
(`759e166`), so Task 1 confirms it on the lab VM's Compose version.

- **Engine API** (moby `api/swagger.yaml`, API v1.57):
  - `GET /containers/json?all=1` lists stopped containers too. Its `filters` takes `name`, `label`
    and `health`.
  - `POST /containers/{id}/start` answers 204, or 304 "container already started".
  - `POST /containers/{id}/stop?t=` answers 204, or 304 "container already stopped".
  - **Health:** `State.Health.Status` ∈ `none | starting | healthy | unhealthy`. The list summary
    has carried `Health` only "since v1.52", so health is read through inspect, which works against
    an older client daemon too.
- **`restart: unless-stopped`**: "when the container is stopped (manually or otherwise), it isn't
  restarted even after Docker daemon restarts"
  (docs.docker.com/engine/containers/start-containers-automatically). On the appliance this
  matters little: the host's boot runs `compose up -d` (`deploy/aura.service`), which starts it
  anyway, and the loop stops it again.
- **`docker compose up -d`**: "(re)creates, starts" the services. In source, `up` runs a start phase
  that starts every container of the active model (`pkg/compose/reconcile.go`). So an update brings
  the stopped sidecars back, which is why the design has a loop and not only a boot pass.
- **`depends_on: required: false`** (Compose ≥ 2.20.0) and **profiles**:
  - a service in an inactive profile gets no container at all;
  - a dependency on it is legal only with `required: false`.

  This design does not use either (see "Approaches considered", 2).
- **Container lookup.** Compose's own lookup filters on `com.docker.compose.project` and
  `com.docker.compose.service`. Aura's three sidecars have fixed `container_name`s, so the exact-name
  filter `usersandbox.findBox` already uses finds the same container with no project name to pass
  in.
- **`tecnativa/docker-socket-proxy`** (`haproxy.cfg.template`, `1d29662`):
  - `POST=1` lets a request other than `GET` through;
  - `CONTAINERS=1` is a prefix rule on `/containers`, so start and stop are already allowed;
  - the `ALLOW_START`, `ALLOW_STOP` and `ALLOW_RESTARTS` flags matter only with `CONTAINERS=0`.

  Aura's proxy env needs no change.

## LibreChat / Hermes

- **LibreChat** (`danny-avila/LibreChat`, commit `7e8c879`, 2026-12-03).
  - **Compose:** `rag_api` and `vectordb` are always declared, with `restart: always`, and `api`
    depends on `rag_api` (`docker-compose.yml`, `deploy-compose.yml`, `rag.yml`). Local or cloud
    embeddings are chosen at deploy time by image: `librechat-rag-api-dev-lite` or
    `librechat-rag-api-dev`. To switch a service off you write an override:
    `profiles: [donotstart]` in `docker-compose.override.yml.example`.
  - **Speech:** a provider is named in `librechat.yaml` (`api/server/services/Files/Audio/STTService.js`,
    `TTSService.js`). An admin can override the section in Mongo (`api/server/services/Config/app.js`).
  - **When a service is absent:** the boot check only warns (`packages/api/src/app/checks.ts:271`),
    and the client falls back to the browser's speech when external speech is unavailable.
  - **Lifecycle control: none.** `dockerode`, `docker.sock`, `compose up` and `child_process` have
    no lifecycle hits in `api/` or `packages/api/src`.
  - **Aura takes:** an "available" flag per service that the UI reads (here, the status endpoint).
  - **Aura leaves:** the deploy-time image choice and the warn-only boot check. Neither frees RAM.
- **Hermes Agent** (`NousResearch/hermes-agent`, commit `455e3b1c`, 2026-12-04).
  - **No Docker control for these services.** It does have a full lifecycle for the llama-server it
    spawns itself (`hermes_cli/local_runtime/supervisor.py`, `hermes_cli/web_routers/local_models.py:904-940`).
  - **Durable off switch:** stop/start persists `local_runtime.enabled`: "the user said off, so
    boots stay off until they say on".
  - **Desired state apart from observed state:** "so a transient runtime state can't erase
    operator intent" (`hermes_cli/container_boot.py`).
  - **No crash loop:** a failed start is shown as failed and is not restarted in a loop.
  - **Readiness:** "health-200 is NOT readiness". A test generation follows the `/health` wait.
  - **Speech** leases and idle unload (`speech/synthesis/lifecycle.py`, `keep_warm_seconds` 60).
  - **Aura takes:**
    - the setting as the one persisted desired state, kept apart from the observed state;
    - a start that failed is shown, not retried in a loop;
    - before traffic moves to a local sidecar, a real call, not only `/health`. The embedding
      preview's probe already is one.
  - **Aura leaves:** lazy start and idle unload. They answer an idle local mode, not cloud mode,
    and the embed sidecar sits on the recall path, where a cold start is latency.

## Ecosystem search

**The need, as searched:** "an application's own settings decide which optional Docker Compose
services run, and its web UI starts and stops them, reconciling desired against actual".

**Queries:**
- "start stop docker compose services from web UI open source";
- "self-hosted app toggle optional docker services from settings";
- "docker compose service lifecycle controller label-based reconcile";
- the Komodo docs.

| Candidate | What it covers | Licence | Activity | Taken? |
|---|---|---|---|---|
| Sablier (`sablierapp/sablier`) | Starts label-opted containers on demand and stops them after inactivity; "never creates, recreates or removes a container" | AGPL-3.0 | v1.22.1, 2026-12-01 | Pattern only: it is driven by traffic, not a setting, and it would be one more holder of the socket |
| Home Assistant Supervisor | The app controls its own add-on containers; `boot: auto/manual` is reconciled at start | Apache-2.0 | 2026.12.0 | Pattern only (the same shape as this design); not embeddable |
| Komodo (`moghtech/komodo`) | Reconciles resources declared in TOML across a fleet | GPL-3.0 | v2.3.4, 2026-10-22 | Pattern only: fleet-level and outside the app |
| Dockge (`louislam/dockge`) | Web UI to start and stop whole stacks; no documented API | MIT | 1.5.0, 2025-03-31 | No: whole stacks, a UI for people |
| Portainer CE | Full Docker UI and REST API | zlib | 2.45.4, 2026-11-18 | No: a second privileged service to run what three API calls do |
| lazytainer | Starts and stops on network traffic | MIT | v2.0.31, 2026-11-12 | No: traffic-driven |
| Coolify | A PaaS over Compose | Apache-2.0 | v4.8.0-rc.1 | No |
| Yacht | Container UI | MIT | stale since 2025-06 | No |
| Immich ML | The container stays up and unloads idle models (`MACHINE_LEARNING_MODEL_TTL`) | AGPL-3.0 | active | A counter-pattern, for idle local mode, not cloud mode |

**Result:** no component covers the need as a dependency. The daemon-side reconcile over the
Docker client Aura already holds is the fit. It takes the shape of Sablier's ("never creates") and
of the HA Supervisor's (a persisted boot flag reconciled at start).

## Threat before defence

- **What it protects:** the client machine's RAM and CPU, so cost. This is not a security control.
- **New power:** none. `aura` already holds the Docker API, the raw socket by default, and already
  starts and stops containers (the boxes). The reconciler acts only on three container names fixed
  in code. No name comes from a request, and no model tool reaches it.
- **So:** no new gate. The status endpoint sits behind the same admin capability as the settings
  read.

## Approaches considered

1. **The daemon reconciles the three containers against its own config (chosen).**
   - **Desired state:** Aura's config after `OverlayEnv`, which is what the cockpit saved.
   - **Observed state:** Docker, read by container name.
   - **When:** at boot, then on a fixed interval.
   - **Compose:** unchanged.
2. **Profiles per sidecar, written by the installer, as `localdecide` does.** The choice would
   then live in `.env` (the installer) and in `aura.settings` (the cockpit) at once: two sources of
   truth. A cockpit switch back to local would point at a container Compose never created, which
   the API cannot create without rewriting Compose in Go. Left out because the operator wants the
   cockpit as the only switch.
3. **The cockpit runs `docker compose` itself.** This needs the Compose binary, the project files
   and `.env` inside the `aura` container. Left out because the Engine API already does everything
   this needs.

## The design

**The embedding parts of this design are not built.** They are its desired-state row, the embed
grace, the preview start and hold, and their acceptance items. They stay here as the design in
case the operator reverses the 2026-12-04 decision (plan, Task 3).

- **Desired state:** a sidecar is wanted when its backend routes locally in a config.
  - STT: `cfg.STTCloudModel == ""` and `cfg.STTBaseURL != ""`.
  - TTS: `cfg.TTSModel == ""` and `cfg.TTSBaseURL != ""`.
  - Embeddings: `config.EmbedRouteKind(cfg.Embed) == config.EmbedLocal`.
- **Which config (2026-12-04, plan Task 4).** A speech sidecar is wanted while the boot route OR
  the saved route sends it locally.
  - **The boot route** is the config `aura` runs, fixed for the life of the process. Every switch
    reaches the daemon through a restart: STT and TTS through `POST /api/admin/restart`, the
    embedding route through its own apply.
  - **The saved route** is the pre-settings baseline with the stored `AURA_STT_CLOUD_MODEL` and
    `AURA_TTS_MODEL` rows applied: what a fresh `aura-media-index` reads. The loop re-reads it from
    `aura.settings` at every tick (`cmd/aura/serve_sidecars.go`).
  - **An unreadable `aura.settings`** falls back to the boot route, logged once.
    `aura-media-index` cannot read it either.
  - **Why both.** `aura` still uses its boot route until the restart, and `aura-media-index` uses
    the saved one at once.
- **Observed state:** the container found by exact name (as `findBox` does), its `State.Status`,
  and its `State.Health.Status`.
  - **Health only when running.** It is read only while the container runs: a stopped container
    keeps a stale `unhealthy` (measured 2026-12-04).
  - A container that does not exist is `missing`.
  - A Docker API that does not answer is `unknown`.
- **The reconcile loop** runs in a goroutine started at boot, never holding the boot, then every
  60 s. While a container is not ready (starting or unhealthy) it ticks every 5 s.
  - **Not wanted and running:** stop it.
    - **Unless it is still starting (2026-12-04, final review).** Then it is left to finish and
      stopped one 5 s tick after its health settles. By then the installer's `--wait` has seen it
      healthy.
    - **Already settled at boot:** stopped at once.
  - **Wanted and stopped** (exited or created): start it, **at most once per process and per
    change of wanted** (2026-12-04, plan Task 4), so a route switched back and forth without a
    restart can start it again.
    - A start call that fails, or a container that is not running again at the next tick, is shown
      as `start_failed` until the next boot.
    - **A container that ran after the start and was then stopped** reads `stopped`, not
      `start_failed`, because it did start (2026-12-04, final review).
    - A running container that is unhealthy is shown as running with health `unhealthy`, not as
      failed. A first STT boot on a slow line downloads past its `start_period` and becomes healthy
      later.
    - Crashes of a running container stay Docker's job (`restart: unless-stopped`).
    - The loop never fights Docker or Compose in a restart loop.
  - **Missing:** reported, never created.
  - **Docker unreachable:** logged once, nothing stopped, status `unknown`.
- **Why a loop and not only boot:** an update that does not recreate `aura` still runs
  `compose up -d`, which starts the stopped sidecars again. So does the host's boot
  (`deploy/aura.service`), and so does a manual `docker start`. The loop stops them within one
  interval.
- **Embed grace.** The loop never stops `aura-llama-embed` in the first 180 s after boot. The other
  consumers move to a new route on their own clock: `arcadedb-mcp` within 60 s, and each ingest
  child at the next 15 s tick that sees a new route. A route change always restarts `aura`, so the
  grace covers exactly the window where they may still call the local sidecar.
- **Switching back to local, STT and TTS.** The setting is saved, `aura` restarts, and the loop
  starts the container. Until it answers, which is about 6 s for STT and 10.5 s for TTS once the
  model is on disk (measured), a voice request fails as it does today when the sidecar is down: 503
  on the web routes, and the existing error on Telegram. It never hangs. The cockpit shows
  `starting`.
- **Switching back to local, embeddings.** The preview of a local route starts the container if it
  is stopped, then waits for health, bounded by the sidecar's `start_period` (300 s), before it
  probes. A timeout is a new refusal, `sidecar_starting`, which the cockpit shows. The probe is the
  real call that proves readiness.
  - **The hold.** A preview that started the sidecar holds it for 15 minutes, so the loop, whose
    route is still cloud, does not stop it while the operator reads the preview.
  - **The apply** restarts `aura` on the local route with the sidecar already healthy.
  - **No apply:** the loop stops the sidecar once the hold ends.
- **The status endpoint.** `GET /api/admin/sidecars` returns
  `{"sidecars": [{name, backend, wanted: bool, state, health}]}`, where:
  - `backend` ∈ `stt | tts`;
  - `state` ∈ `running | stopped | starting | missing | unknown | start_failed`;
  - `health` ∈ `healthy | starting | unhealthy | none`.

  It is behind the admin capability.
- **The cockpit.** One line per sidecar under the Backends group. For example: "STT: cloud —
  container locale spento" or "TTS: locale — avvio in corso". It is in English and Italian, using
  "tu".
- **Docs.**
  - A comment on each of the three services in `compose.yaml`: "aura stops this container while
    the cockpit routes this backend to the cloud".
  - The same sentence in `.env.example` next to each switch.
  - prd.md §17 gets the measured saving.

## Calls made here (the operator can overturn them)

1. **Compose stays unchanged.** No profile and no `required: false`. The cost: on every update the
   three sidecars start for up to one loop interval, plus the embed grace, before they are
   stopped.
2. **The loop interval is 60 s, the embed grace 180 s and the preview hold 15 minutes,** as
   constants in the new package, not env vars. The grace is derived from `arcadedb-mcp`'s 60 s
   route watch and the ingest supervisor's 15 s tick. The hold is a guess at how long the operator
   reads a preview.
3. **A manual `docker start` of an unwanted sidecar is undone within 60 s.** To run one by hand,
   the operator routes that backend locally.
4. **Start at most once per process.** A sidecar that cannot start does not cycle. A restart of
   `aura` retries.
5. **A cloud-from-day-one install has no STT model on disk.** Its first local start downloads
   about 1.6 GB: in 16.6 s on the measurement host, about 4.5 minutes at 50 Mbit/s, which is past
   the 120 s `start_period`. The cockpit shows running with health `unhealthy` until the download
   ends, then healthy. Nothing is retried, and nothing needs to be.
6. **The embed sidecar stays out** (operator, 2026-12-04). See the measurement. Task 3 of the
   plan keeps its design in case the decision is reversed.

## Acceptance

- **Unit:**
  - the desired-state table, for each backend in cloud, local and absent;
  - the loop over a fake engine:
    - stop when unwanted;
    - start once when wanted;
    - `start_failed` not retried;
    - missing not created;
    - unknown stops nothing;
    - the embed is not stopped inside the grace and is stopped after it.
- **Daemon-free adapter test:** the moby adapter against an `httptest` Engine API, covering list by
  name, inspect health, start and stop, a 404 as `missing`, and a dial error as `unknown`.
- **API:** `GET /api/admin/sidecars` with the shape above, refused without the admin capability.
- **Web:** the status lines for each state.
- **Embeddings:**
  - a preview of a local route over a stopped sidecar starts it and probes after health;
  - a timeout answers the `sidecar_starting` refusal;
  - the loop does not stop a held sidecar, and stops it once the hold ends.
- **Live on the lab VM, one per plan task:**
  - the backend switched to the cloud from the cockpit;
  - the container `exited`;
  - the backend working through the cloud (a voice note transcribed, a voice reply spoken, a
    memory recalled);
  - `docker stats` before and after;
  - `docker compose up -d` brings the container back, and the loop stops it again;
  - then back to local from the cockpit, and the backend works locally again.

## What it does not prove

- **Real client machines.** The lab VM is one host. Its socket mode (raw or proxy) is recorded in
  the verification file, and the other mode is not exercised.
- **The peak at update.** It is today's steady state, and this design does not lower it.
- **An embedding route change that re-embeds a real corpus.** Its cost is shown by the preview and
  is the operator's call (see the plan, Task 3).
