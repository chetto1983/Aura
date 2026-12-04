# The stack heals itself on Docker Compose — design

**Status:** approved by the operator on 2026-12-04 ("va bene"). It supersedes the K3s half of
`2026-12-03-self-healing-stack-and-k3s-design.md`.

## Why

On 2026-12-03 at 13:31 a failed `compose up` left half the stack down until a person ran `docker start`.
The memory sidecar was among the containers left down. The operator's aim:
- **The aim:** "tutto in HA".
- **What HA means here (2026-12-04):** "se si rompe un sidecar o aura deve ripartire da sola", on
  one machine.
- **K3s:** "era solo il mezzo, restiamo su compose".

So this design covers one host. Nothing here survives the loss of the box.

## Goals, non-goals, anti-goals

**Goals:**
1. **A hung container restarts by itself.** That means a container that is running but whose
   healthcheck fails, Aura included.
2. **An MCP sidecar that was missing when Aura started is mounted later, without a restart of Aura.**
3. **Every self-repair is recorded in Prometheus** (operator: "salvalo su prometeus"). It covers
   restarts of each container, including Aura's own, and MCP reconnects and late mounts. A
   Prometheus rule flags repeated restarts.

**Non-goals:**
- Kubernetes, multi-node, and surviving the loss of the box. That is approaches C and D of the
  2026-12-03 design.
- A Telegram or chat notice of a repair. The operator chose Prometheus.
- Switching sidecars on or off for a cloud route. That is the cloud session's branch
  `ccr-f63138fe-inxw38`, a separate piece.
- ArcadeDB native, which has its own spike (111).

**Anti-goals:**
- **A sidecar outage that restarts Aura.** Aura must not be restarted because a dependency is
  down. Restarting fixes nothing and cuts the operator's chat.
- **A first boot killed while it downloads its model.** For example, `aura-stt` fetches 1.6 GB on
  its first start.
- **Aura gaining power over containers.** Aura only reads container state for the metrics. The
  restarts are autoheal's.

## Measured before this design (2026-12-04, lab VM, build `955381135`)

**Restart of the memory sidecar** (`docker restart aura-arcadedb-mcp`, 15:06:09Z):
- **15:06:22Z.** Aura's next call to the memory sidecar failed with "session not found". Aura
  logged "mcp session closed", and the readiness probe failed once.
- **15:06:53Z.** Aura logged "mcp session open" with a new session id. `/readyz` answered `ready`
  at 15:08:30Z and again at 15:09:01Z.
- **The container.** It was running again at 15:06:20Z. Docker marked it `healthy` only at
  15:08:27Z, when its first health check ran.

**So a mounted MCP sidecar that restarts is already re-dialled**, in about 30 s. The bridge
supervisor (`internal/agent/mcptools/bridge_supervisor*.go`) handles it: a back-off from 0.5 s to
30 s, a breaker after 3 failures in 30 s, and a re-read of the tools. This design does not build that.

**What the measurement does not prove:**
- That a call made in the 30 s window succeeds. It fails.
- That the other sidecars (PIM, WhatsApp, Gofer) behave the same. They share the supervisor, but
  were not restarted.
- That a sidecar that was absent at Aura's boot recovers. It does not: `cmd/aura/main.go:456`
  logs "mcp mount failed" and continues, with no later retry. The 2026-12-03 incident showed it.

**Docker does not act on `unhealthy`.** `restart: unless-stopped` restarts a container only when
its process exits. All long-running services carry a healthcheck and that restart policy, but a
hung container stays up and unhealthy.

## Ecosystem search (2026-12-04)

| Candidate | Licence, activity | Verdict |
|---|---|---|
| `willfarrell/docker-autoheal` | MIT, about 2,000 stars, 100M+ pulls, last commit `f535158fb` on 2025-09-09; `latest` is built daily | **Taken** for the restarts. It is a small shell loop over the Engine API, with label opt-in. |
| `touilleio/docker-autoheal` (a Go rewrite with metrics) | no licence, 1 star, last push 2021 | Left: no licence, dead |
| `AnchorFree/dkrmgr` (metrics plus healing) | GPL-3.0, archived | Left: archived |
| `prometheus-net/docker_exporter` | MIT, archived in 2021 | Left: archived |
| Forks of autoheal with ntfy or Apprise notices | various | Left: the operator wants Prometheus, not notices |
| cAdvisor | Apache-2.0, alive | Left: it does not report Docker health. It is one more heavy container. |

No live project does both the restart and the metrics. So autoheal restarts the containers, and
Aura, which Prometheus already scrapes, reports what happened.

## LibreChat / Hermes (read 2026-12-04)

- **LibreChat** (`danny-avila/LibreChat` at `bb99552`).
  - **A connection that drops** reconnects on a transport `onerror`, or on use when an
    `isConnected()` ping (60 s TTL) fails (`packages/api/src/mcp/connection.ts`, about lines
    2006-2130). It makes `MAX_RECONNECT_ATTEMPTS = 3` attempts, with a back-off of
    `min(1000·2ⁿ, 30000)` ms plus up to 1 s of jitter, and a circuit breaker
    (`mcpConfig.ts:72-84`).
  - **Its tools** are re-listed after a reconnect.
  - **A server that was down at startup** becomes a stub. The stub is retried on request, after
    5 min (`MCPServersRegistry.ts:38`), or by the catalog recovery at 5, 10, 20 and 30 min.
- **Hermes** (`NousResearch/hermes-agent` at `208a7834`).
  - **Each server** runs its own task (`tools/mcp/server_run.py`) with a 180 s keep-alive ping.
  - **On a session-expired error** it reconnects and retries a read once. The back-off runs from
    1 s, doubling to 60 s, with ±20% jitter.
  - **A server down at start** gets 3 retries, then is parked and probed every 300 s, doubling to
    3600 s. Tools are listed on every connect.
- **What Aura takes:**
  - Hermes's park-and-probe for a server that failed at boot, because it keeps probing without a
    user request.
  - The existing supervisor for a server that drops, which already does what both references do.
- **Neither reference restarts its own containers.** Both leave that to the orchestrator.
  LibreChat's Docker deployment uses Compose restart policies, as Aura does.

## Approaches

**Hung containers (goal 1):**
- **A. docker-autoheal on labelled containers.** Chosen: it is reuse, and it is the standard tool.
- **B. A systemd timer on the host.** Rejected: it is our own code, run as root.
- **C. Aura watches its sidecars.** Rejected: Aura cannot restart itself when it is the one that
  hangs.

**Metrics (goal 3):**
- **Aura exports them.** Chosen.
- **An external exporter.** Rejected: the candidates are dead or of unknown provenance.
- **cAdvisor.** Rejected: it has no Docker health.

**Late MCP mounts (goal 2):** one sensible way, a retry inside Aura. Neither K3s nor autoheal can
mount a server inside Aura's process.

## The design

### 1. docker-autoheal in `compose.yaml`

- **The service.** A new service, `autoheal`:
  - image `willfarrell/autoheal`, pinned by digest, as the other third-party images are;
  - `restart: unless-stopped`;
  - `network_mode: none`;
  - the Docker socket mounted as Aura's is on the host. It is the raw socket on the lab VM, where
    `docker-socket-proxy` is in the `sandbox` profile and does not run.
- **Its environment:**
  - `AUTOHEAL_CONTAINER_LABEL=autoheal`, so only containers labelled `autoheal=true` are watched;
  - `AUTOHEAL_ONLY_MONITOR_RUNNING=true`. A container the cloud-sidecars loop stopped on purpose
    is not running, so it is never touched.
- **The rule for the label `autoheal=true`** (decided after the builder check, 2026-12-04). A
  service is labelled only when all three hold:
  1. **Its probe is liveness-shaped.** It fails only when that process is wedged, never because
     another service, the internet or a pairing is down.
  2. **Its probe can fail at all.** `caddy version`, aura-ingest's `kill -0 1` and tempo's config
     check never fail, so a label on them does nothing.
  3. **Every start fits its health window.** A start includes the first one and a recovery after
     an unclean stop. The window is `start_period + retries × interval`.
- **What the rule gives today, read in `compose.yaml`:**
  - **Labelled:** `aura` (after part 2), `arcadedb-mcp`, `aura-llama-embed`. The embedding model is
    pre-fetched by `install_env.sh`.
  - **Labelled if the plan's first task confirms the rule from the probe's source:** `aura-llm`,
    `aura-llama-decide`, `searxng`, `prometheus`.
  - **Not labelled:**
    - `aura-cloudflared` and `grafana`, whose probes are readiness-shaped. Cloudflared's
      `/healthz` fails while the tunnel is down (`internal/cloudflaresupervisor/health.go:13-22`),
      and Grafana's fails while tempo or Prometheus is down.
    - `postgres` and `arcadedb`. A data store's crash recovery can outlast its window, and a
      restart in the middle of it does harm.
    - `aura-stt`, `aura-tts` and `aura-ocr-vl`, whose first start downloads a model (anti-goal 2).
    - `caddy`, `aura-ingest` and `tempo`, whose probes never fail.
    - `garage`, which has no healthcheck.
  - **The forks** (`aura-pim-mcp`, `whatsapp`, `aura-gofer`) are labelled only after their probe's
    source is read. WhatsApp's `/healthz` may report pairing, and a box that is not paired would
    loop. A probe that is not liveness-shaped stays unlabelled. Its fix is a fork release, outside
    this design.
- **Every unlabelled service still restarts when its process exits** (`restart: unless-stopped`).
  The rule only decides who is restarted while still running.
- **Threat before defence:**
  - **What autoheal protects:** service against a hung container.
  - **Who could abuse it:** anything that can make a container report unhealthy, to cause a
    restart. That is a denial of service it could cause anyway by hanging the service.
  - **What contains it:**
    - the socket is root-equivalent, so the image is pinned by digest and has no network;
    - Aura already holds the same socket today (ADR 0037, Residual A).

### 2. Aura's container healthcheck becomes liveness

- **Today.** `aura`'s healthcheck calls `/readyz` (`compose.yaml:366-372`, every 30 s, 3
  retries). `/readyz` fails when the memory sidecar fails a functional read, as at 15:06:22Z.
  Under autoheal, a memory outage longer than about 90 s would restart Aura, which is anti-goal 1.
- **The change.** The probe becomes liveness. It answers when the HTTP listener is up and the
  process is not wedged: `/healthz`, which today checks nothing external (`HealthCheck` is never
  set in production).
- **The cost.** Two scripts read Docker health as "migrated and ready":
  - **The updater:** `deploy/aura-image-update.sh:72-90` (`service_is_healthy`, `wait_healthy`).
  - **The installer:** `scripts/install.sh:571`, `compose up --wait`.

  Both must poll `/readyz` explicitly, so the bootstrap gate keeps its meaning. The
  `arcadedb-mcp` healthcheck comment already states this rule: an outage elsewhere must not restart
  this process.

### 3. Late MCP mounts inside Aura

- **Where the failure happens (corrected after the builder check, 2026-12-04).** Under
  `aura serve` the first-party sidecars (memory, PIM, WhatsApp, Gofer) are not mounted by the boot
  loop. Their mount is deferred (`deferOAuthMountsUntilListener`, `chat_boot.go:228`), and
  `liveMCPMount.StartReconnect` mounts them (`cmd/aura/mcp_live_mount.go:72-226`). A failure
  there logs "mcp live mount failed" and returns.
- **The trigger.** The retry covers both paths:
  - **The live path**, the main case: its failure is handed to the retry loop.
  - **The boot path** (`main.go`, "mcp mount failed"), which covers stdio servers and HTTP
    servers with a bearer.
- **Not covered: a server skipped for having no grant owner** ("no grant owner resolved").
  Retrying cannot help until a grant exists, and `OnAuthorized` already mounts it when one appears.
- **The loop's owner.** It lives with `liveMCPMount`, which already owns run-time mounts. In serve,
  memory reaches the chat through `MemoryContext.setClient` and `liveMCP.OwnedHost`
  (`serve_memory_readiness.go`), not through `handles.Memory`.
- **The schedule, after Hermes.** The first retry comes 30 s after the boot attempt failed, then
  1, 2, 5, 10 and 30 minutes, then every 60 minutes, for the life of the process. A success mounts
  the server as at boot: tools registered, `handles.Memory` set for the shared memory server, and
  `ViewCallers` filled.
- **The obstacles the builder must clear** (read in code on 2026-12-04):
  - the boot path and the live path own their closers and hosts separately. A boot-path server that
    is mounted late is handed to `liveMCPMount`, which owns its closer from then on;
  - the `ViewCallers` map is written without a lock by both paths;
  - a server that failed has no `MountedServer` to redial, so the retry is a fresh mount.

  The registry is mutable (RWMutex, `Forget`), so the comments in `mount_retry.go` that call it
  immutable are stale. Fix them on touch.
- **What the model sees.** The model sees nothing new. A late mount adds the tools to the next
  turn's catalogue, as an operator install does today.

### 4. Metrics, read by Prometheus from `aura:9464`

They are added to `internal/obs/catalog.go` beside the existing MCP metrics.

**The catalog accepts only closed sets of label values** (`allowedAttributeValues`). A server name
an operator installed is user data. So:
- `container` takes the Compose service names, a fixed list kept beside the catalog, or `other`;
- `server` takes the first-party recipe names (`memory`, `calendar`, `whatsapp`, `mail`) or
  `other`;
- the new values `healthy`, `unhealthy`, `none`, `redialled` and `late_mounted` are added to their
  sets.

The metrics:
- **`aura_container_health{container,state}`**: a gauge, 1 for the current state (`healthy`,
  `unhealthy`, `starting`, `none`, `stopped`) of each container of Aura's Compose project.
  - **How it is read.** It is read-only, through the Docker access Aura already has. The
    containers are found by the project label of Aura's own container.
  - **Without Docker access** the series is absent, never zero.
- **`aura_container_started_at_seconds{container}`**: a gauge, the container's `State.StartedAt`.
  - A restart, whether by autoheal, by Docker's restart policy or by hand, shows as a change.
  - `changes()` counts restarts across Aura's own restarts, which a counter inside Aura could not.
- **`aura_mcp_reconnect_total{server,outcome}`**: a counter with the outcomes `redialled`,
  `late_mounted` and `failed`. It covers the supervisor's redials and part 3's late mounts.
- **Prometheus rules** (`observability/prometheus/rules/`, with their tests in
  `observability/prometheus/tests/`):
  - `changes(aura_container_started_at_seconds[1h]) > 5` for a restart loop. An updater apply
    restarts `aura` up to about three times (`deploy/aura-image-update.sh:466-521`), so an
    update alone stays below the threshold;
  - `aura_container_health{state="unhealthy"} == 1` for 5 min, which means autoheal is not
    fixing it.

## Acceptance (on the lab VM)

1. **A hung container restarts.** `docker pause` cannot simulate a hang, because a paused container
   is not checked. Instead, a throwaway healthcheck override on one labelled sidecar makes it
   report unhealthy. autoheal then restarts it, and `aura_container_started_at_seconds` changes.
2. **Aura stays up through a memory outage.** `docker stop aura-arcadedb-mcp` for 3 min: Aura
   stays up, and its `StartedAt` is unchanged.
3. **A hung Aura restarts.** A throwaway liveness failure in `aura` is restarted by autoheal.
4. **A late sidecar is mounted.** The memory sidecar is stopped, Aura is restarted, and the
   sidecar is started after Aura is ready. Aura mounts it within the schedule without a restart,
   `aura_mcp_reconnect_total{outcome="late_mounted"}` increments, and a chat turn uses a memory
   tool.
5. **The bootstrap gate still holds.** An update through the updater still waits for `/readyz`.
6. **The rules fire.** Both Prometheus rules fire in their unit tests, and the restart-loop rule
   fires live when acceptance 1 is repeated.

## Owed before code (CLAUDE.md, PRD-first)

- A dated paragraph in prd.md §17 recording the 2026-12-04 measurement and this design's decision.
- ADR 0037 and ADR 0044 stay as they are: Kubernetes stays rejected.
- The status line of `2026-12-03-self-healing-stack-and-k3s-design.md` points here.

## Calls made after the builder check (2026-12-04, Claude's, not the operator's)

- The late-mount retry hooks into the live path first, which is where the first-party sidecars
  fail under serve.
- A no-grant-owner skip is not retried.
- The label rule has three conditions. Stores, readiness probes, downloads and never-failing
  probes stay unlabelled.
- Metric labels are folded to closed sets.
- The restart-loop rule fires at more than 5 restarts in an hour, so an update does not fire it.

## Left to the builder

- autoheal's digest, and whether it reaches Docker through the raw socket or, where it runs,
  `docker-socket-proxy`.
- How the retry loop shares ownership with `liveMCPMount`: one owner, or a handoff.
- The exact liveness probe, if `/healthz` needs a listener-only variant.
- The it/en wording of any cockpit text. None is planned.
