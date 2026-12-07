# A stack that heals itself: sidecars switched from the cockpit, and K3s — design (parked)

**Superseded on 2026-12-04** by `2026-12-04-self-healing-on-compose-design.md`. The operator meant
HA as one host that recovers by itself, and dropped K3s: "era solo il mezzo, restiamo su compose".
The sidecar switch is the cloud session's `ccr-f63138fe-inxw38`.

**Status: parked (operator, 2026-12-03: "non ora scrivitilo in un design").** Nothing here is
built. The spikes below come first; their verdicts decide what a plan builds. This document records
the conversation of 2026-12-03 so it can be picked up without redoing it.

## Why

On 2026-12-03 at 13:31 a cgroup/dbus error starting `aura-stt` aborted `aura.service`'s
`compose up -d`. The unit failed, and the containers not yet started stayed Created until a hand
ran `docker start` at 14:17, aura's memory sidecar among them. The unit now retries every 30 s
(`9d5a6d705`, prd.md §17, 2026-12-03). Two holes remain:

- **aura mounts its MCP sidecars only at boot.** A mount that fails at start is logged
  (`cmd/aura/main.go:456`, `mcp mount failed`) and never tried again. A sidecar that comes up
  late (memory, PIM, WhatsApp) stays unmounted until aura restarts. The post-listener OAuth path
  already mounts and remounts at run time (`cmd/aura/mcp_live_mount.go`, `StartReconnect`); the
  boot path does not.
- **Local sidecars run whether or not they are used.** Embedding, STT and TTS are always on. The
  decision model (`localdecide`), OCR (`ocr`) and the local LLM (`localllm`) are compose profiles
  that only `scripts/install_env.sh` turns on, on the host. Choosing "Cloud" in the cockpit moves
  the route and leaves the sidecar running.

The operator's aim, in their words: "l'ideale sarebbe avere tutto in HA", meaning K3s, and
"potremmo usare anche ArcadeDB nativo e spegnere i sidecar che non servono se sono in cloud".
The lighter stack is what would pay for K3s's own weight.

## What exists today

- **Single-node Docker Compose.** `compose.yaml` has 49 services and volumes, started by
  `deploy/aura.service` (oneshot, `compose up -d --pull missing`, `Restart=on-failure`). Every
  long-running service has `restart: unless-stopped`. Nothing waits on aura's health
  (`cmd/aura/compose_boot_order_test.go`).
- **The host updater** `deploy/aura-image-update.sh` runs as root, pulls, applies and installs
  units. The cockpit reaches it through a directory both share (`internal/hostupdate`,
  `internal/agui/system_update_api.go`). That is how "Aggiorna subito" becomes an apply on the
  host.
- **Per-identity sandbox boxes** are created over the Docker Engine API through
  `docker-socket-proxy` (`CONTAINERS=1`, `POST=1`), in `internal/sandbox/usersandbox` (15 files).
  The ADR is `docs/adr/0037-per-identity-docker-sandbox.md`.
- **Two ADRs already reject Kubernetes on the appliance.** ADR 0037 calls it "operational weight
  with no payoff at one node / N≈10–20 boxes" and reserves it, with `agent-sandbox`, for the
  DGX / multi-node tier. ADR 0044 (deployment profiles) says the same. Adopting K3s reopens both:
  the ADRs get an amendment citing the measurement that overturns them.
- **ArcadeDB native image**, measured 2026-10-14
  (`docs/superpowers/verification/2026-10-14-arcadedb-native-image-and-go-driver.md`):
  - `latest-native`: 12/12 of Aura's statement shapes, about 17 MiB idle against the JVM's
    2.09 GiB, ready in about 1 s;
  - `26.10.1-native`: 8/12, with FULL_TEXT and CREATE EDGE broken.

  It was not adopted while no stable release passed.
- **Footprint.** The default cloud-model stack measured 7 GB at rest with STT and TTS running
  (2026-09-02, 16 GB mini-PC). K3s adds roughly 0.5–1 GB. That figure is from K3s's own
  documentation and is not measured here.

## Goals

1. **A choice in the cockpit is the whole action.** Choosing Local or Cloud for embedding,
   decision, STT, TTS, OCR or the LLM starts or stops the matching sidecar, with no hand on the
   host (operator: "si fa tutto da frontend"). The cockpit shows the sidecar's state: starting,
   on, off, failed, or downloading its model.
2. **The choice survives a reboot and the unit's `compose up`.**
3. **Nothing on the box needs a hand to recover from a transient fault.** aura mounts a sidecar
   that arrives late, and readiness turns green by itself.
4. **Later, if the spikes say so:** the stack runs on K3s, and with three nodes it survives the
   loss of one box.

## Non-goals

- Changing which models or routes exist; only whether their local sidecar runs.
- Moving ArcadeDB's role. It stays long-term memory only.
- Multi-node HA before the single-node spikes have verdicts.

## Anti-goals

- **aura controlling arbitrary containers.** Today aura can create and stop only its sandbox
  boxes. The sidecar switch must not widen that into "aura can stop Postgres".
- **A choice that silently does not hold.** For example, a sidecar stopped by API that the boot
  `compose up` starts again, or a "Local" choice that shows on while its model was never
  downloaded (the `compose.cloud.yaml` silent-degradation family).
- **Kubernetes as ceremony.** If single-node K3s buys only what compose already gives (restarts,
  retries), it is weight without payoff, as ADR 0037 said.

## Approaches

### A. The sidecar switch: a host bridge, as for updates (recommended)

1. The cockpit choice makes aura write the wanted sidecar state into the directory it shares with
   the host (the `internal/hostupdate` pattern).
2. On the host, a systemd `.path` unit reacts in about a second; the updater's minutes-long tick
   is too slow for a click.
3. It sets `COMPOSE_PROFILES` in `.env`, so the boot `compose up` keeps the choice.
4. It runs `docker compose up -d <svc>` or `docker compose stop <svc>`, fetching the model first
   when Local needs one (as `ensure_decide_model` does).
5. It writes the outcome back for the cockpit.

Embedding, STT and TTS become profiles like the others.

### B. The sidecar switch: aura over the Docker API (rejected)

aura could start and stop containers itself through `docker-socket-proxy`, which already allows
`POST`. Rejected for three reasons:
- A service whose profile is off has no container to start.
- The boot `compose up` would start again what aura stopped.
- It gives aura power over containers that are not its boxes (anti-goal 1).

### C. K3s single-node

K3s brings Deployments that restart pods, Services that re-route, and liveness probes. On K3s the
sidecar switch becomes a scale of a Deployment to 0 or 1, through RBAC limited to those
Deployments, which is natural to Kubernetes. Costs:
- the control plane's RAM;
- a rewrite of `compose.yaml` into manifests, plus the updater, `install.sh`, the payload
  manifest and `create-aura-appliance`;
- sandbox boxes moving off the Docker API: either K3s on the Docker runtime, or pods per
  identity, the `agent-sandbox` path ADR 0037 reserved for the cluster tier.

K3s alone does **not** close hole 1. It restarts the sidecar's pod, but aura still mounts only at
boot. A liveness probe on `/readyz` that restarts aura is the crude Kubernetes answer; an
in-app remount is the real one.

### D. K3s on three nodes (real HA)

This is the only option that survives a broken box. It needs:
- three server nodes (embedded etcd);
- Postgres replication (for example CloudNativePG);
- ArcadeDB in HA mode;
- Garage, which is already distributed.

The product model changes from "one mini-PC at home" to a small cluster.

**Recommendation.** Do A and the in-app remount first. They fix what broke on 2026-12-03 and
are needed under every later option. Take C or D only if spikes 112-113 show a payoff that
compose cannot give.

## Spikes (in `.planning/spikes/`, verdict VALIDATED / PARTIAL / INVALIDATED)

| # | Name | What it must show |
|---|---|---|
| 110 | sidecar switch from the cockpit | On a throwaway compose stack in WSL with systemd, approach A: <ul><li>a written request starts and stops a sidecar within seconds;</li><li>the choice survives a simulated reboot (the unit's `compose up`);</li><li>Local without the model starts the download, and the state shows "downloading", not "failed";</li><li>a malformed or half-written request starts nothing;</li><li>embedding switched off on Cloud leaves aura booting without looking for it.</li></ul> |
| 111 | ArcadeDB native on the current release | Aura's 12 statement shapes and the `arcadedb_integration` live tier on the latest native image, in a local container. It also checks the 2026-10-14 adoption needs: `-D` settings, a shell-less healthcheck, volume ownership as UID 0. |
| 112 | K3s single-node with the lean stack | k3d in WSL (the VM untouched): <ul><li>the control plane's RAM next to compose's;</li><li>killing the memory sidecar's pod, with and without an in-app remount, and with a `/readyz` liveness probe;</li><li>the sidecar switch as a Deployment scale.</li></ul> |
| 113 | sandbox boxes on K3s | K3s with the Docker runtime against one pod per identity, behind the existing `Backend` seam (`internal/sandbox/usersandbox/backend.go`). Box invariants hold: no host bind, no docker socket in the box. |

Spike 110 does not depend on K3s and can run alone.

**Downloads the spikes need** (the operator's yes is required before each):
- the k3d binary from `k3d-io/k3d` releases, about 20 MB;
- the `rancher/k3s` image, about 70 MB;
- the ArcadeDB native image, about 1.3 GB.

## Owed before this becomes a spec a plan can use

These are CLAUDE.md rules, not yet done for this design:
- **The ecosystem search for the whole need.** "A web UI that switches an appliance's services on
  and off", for example Umbrel, CasaOS, Portainer, Coolify. Also "single-node or three-node
  Kubernetes for a home appliance with an LLM agent". Record each candidate's licence and
  activity, and why it was taken or left.
- **The LibreChat / Hermes section.** How each deploys and recovers its sidecars (LibreChat's
  Docker and Helm charts; Hermes's deployment), with the commit read.
- **The threat-before-defence lines for the host bridge:**
  - what it protects: a cockpit admin's choice reaching the host;
  - from whom: a non-admin or a forged request;
  - what already contains it: the admin-only route, as for update apply.
- **The PRD paragraph**, after the spikes, recording what they measured (PRD-first).

## Left to the builder

- The request file's format and its atomic write, which can follow `internal/hostupdate`.
- Whether the `.path` unit is a new unit or a mode of the updater.
- The cockpit's wording for each sidecar state, with it/en i18n keys.
