# Self-healing on Compose: the E2E record (2026-12-04)

**What is tested:** the tasks of `docs/superpowers/plans/2026-12-04-self-healing-on-compose.md`, against spec `2026-12-04-self-healing-on-compose-design.md`.
- **Order:** one section per task, written after that task's E2E on the lab VM. The plan stops after each one for the operator's review.

**How:**
- **Driver:** Claude, over SSH by key from WSL, with scripts piped through `bash -s`.
- **Coordination:** the parallel session that owns Gofer had closed its VM run (`ec82d6202`) and confirmed the VM was free before any container was stopped.
- **Untouched:** `/opt/aura/.env` was not read. No database row was written.

## Task 1: aura's Docker health is liveness; updates wait on `/readyz` (`5b56b4cb1`, `d8531da83`, `1b91071bf`)

**Before** (Step 1, on the running build `602f00e33`, aura started 16:04:30Z). Claude ran `docker stop aura-arcadedb-mcp` at 16:28:46Z. Every 15 s it sampled `docker inspect -f '{{.State.Health.Status}}' aura` and, inside the container, the status code of `/readyz`.

| Time (UTC) | aura's Docker health | `/readyz` | memory sidecar |
|---|---|---|---|
| 16:28:35 | healthy | 200 | running |
| 16:28:46 | (stop) | | |
| 16:29:03 to 16:29:52 | healthy | 503 | exited |
| 16:30:09 to 16:32:02 | **unhealthy** | 503 | exited |
| 16:32:03 | (start) | | |
| 16:32:19 to 16:33:23 | healthy | 200 | running |

- **The problem, measured.** A memory outage alone turned aura `unhealthy` between 66 s and 83 s after the stop (the samples are 15 s apart), which matches the probe's 30 s interval × 3 retries. Any tool that restarts unhealthy containers, autoheal included, would have restarted Aura over a sidecar.
- **Recovery without a restart.** aura's start time did not change. `/readyz` was 200 again within 16 s of the start: the bridge supervisor redialled the memory sidecar.
- **The log.** aura logged 27 `agui: readiness probe failed` lines with `probe=memory` between 16:29:02Z and 16:31:10Z: transport errors, `reconnect breaker open`, and one DNS miss for `aura-arcadedb-mcp` while the container was gone. It logged none between its start at 16:04:30Z and the stop.

**The review.** Spec ✅, quality approved, no Critical or Important finding. Six minors are in the plan's ledger, for the next touch or the final sweep.

**Found on the way:** the cockpit's runtime panel jumped on every 5 s health poll. The operator saw it during the outage: "la pagina flickera". The refetch bar sat in the panel's flex column, so each poll pushed every row down by 10 px. Fixed in `60220b64c`: the bar overlays the panel. The fix shipped with the same update. During Step 8's outage the operator opened the panel on the new build and confirmed it no longer jumps ("il flicker è ok").

**The update** (`60220b64c`, applied by the operator from the cockpit at 17:04:19Z). The updater's journal:
- the payload brought `deploy/aura-health.sh` and a new updater, which re-executed itself;
- `aura: waiting up to 600s for /readyz.` at 17:05:08, then `aura: /readyz answered ready.` at 17:05:14, after the stack's `up`;
- the same pair at 17:05:57, after the restart that remounts `arcadedb-mcp`;
- `Aura image update completed; the appliance is healthy.` at 17:06:00.

aura's healthcheck on the VM is now `curl -fsS --max-time 3 http://127.0.0.1:9080/healthz`, and `/healthz` reports `build_commit 60220b64c131…`.

**After** (Step 8, the same script as Step 1, aura started 17:05:45Z):

| Time (UTC) | aura's Docker health | `/readyz` | memory sidecar |
|---|---|---|---|
| 17:06:10 | healthy | 200 | running |
| 17:06:20 | (stop) | | |
| 17:06:36 to 17:09:24 | **healthy** | 503 | exited |
| 17:09:24 | (start) | | |
| 17:09:39 | healthy | 503 | running |
| 17:09:54 to 17:11:56 | healthy | 200 | running |

- **Through the whole 184 s outage aura stayed `healthy`.** Before the change it was unhealthy after about 70 s. `/readyz` still said not ready, which the cockpit showed as "Degradato".
- **No restart.** aura's start time stayed 17:05:45Z. `/readyz` was ready again 15 to 30 s after the sidecar came back.

**Not shown:**
- **The never-ready path on the VM.** Neither apply met an aura that was never ready. The stub tests show that the apply fails and names `/readyz` (`scripts/aura_image_update_test.sh`, `scripts/aura_health_test.sh`).
- **The installer's wait.** No fresh install ran. Only its order is pinned by the stub test.
- **A real hang.** Restarting a hung aura is autoheal's job, in Task 3. This task only makes aura's health stop reporting a sidecar outage.

**Verdict:** Task 1 closed on the VM, 2026-12-04. CI on `60220b64c` was still running at the time of writing; it is checked before Task 2 starts.
