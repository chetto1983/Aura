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

## One update for Tasks 2, 3 and 4 (2026-12-07)

The operator moved on to Task 3, then Task 4, before the VM runs of Tasks 2 and 3. So the three tasks shipped in one update and were tested in one session; each keeps its own section.
- **The update.** Build `ff2fc560f`, which also carried a parallel session's Gofer `0.25.0-aura.5`. The operator applied it from the cockpit; it completed at 10:51:25Z. The operator agreed beforehand to the VM pulling `willfarrell/autoheal:latest@sha256:1d3946b4…` (about 5.8 MB).
- **The updater's journal.** `aura: waiting up to 600s for /readyz.` and `aura: /readyz answered ready.` three times: 10:49:55/56, 10:50:38/39 and 10:51:17/17. Then `Container aura-autoheal Running`, and `Aura image update completed; the appliance is healthy.`
- **autoheal on the VM:**
  - `Up (healthy)`, with `AUTOHEAL_CONTAINER_LABEL=autoheal`, `AUTOHEAL_INTERVAL=5`, `AUTOHEAL_DEFAULT_STOP_TIMEOUT=10`, `AUTOHEAL_START_PERIOD=0` and `AUTOHEAL_ONLY_MONITOR_RUNNING=true`;
  - the labelled containers are `aura`, `aura-arcadedb-mcp`, `aura-llama-embed`, `aura-pim-mcp`, `aura-searxng` and `aura-whatsapp`. `aura-llama-decide` is labelled in compose but is not running on this VM's profile.
- **Coordination.** The parallel session that owns Gofer finished its own check and handed the VM over before any container was stopped. `mail` stayed disabled, no approval card was pending, and none was raised.

## Task 2: Aura exports container health and start time; Prometheus flags loops (`4f189c063`, `a47adfb0a`)

- **Every service, one state.** On the Prometheus scrape after the update, `aura_container_health` has one series at 1 for each of the 25 compose services:
  - the running services with a probe are `healthy`;
  - `garage`, which has no probe, is `none`;
  - the one-shot services that had exited are `stopped`.
- **Start times.** `aura_container_started_at_seconds` equals `docker inspect`'s `StartedAt` for `aura`, `arcadedb-mcp`, `postgres` and `autoheal`.
- **After each restart below.** It equals `docker inspect` again on the next scrape:
  - `arcadedb-mcp` after autoheal's restart: `1796641054`;
  - `aura` after autoheal's restart: `1796641728`;
  - `arcadedb-mcp` after the last restart of the loop: `1796642500`.
- **`changes()` counts restarts.** After four restarts between 11:11 and 11:21Z, `changes(aura_container_started_at_seconds{container="arcadedb-mcp"}[10m])` read 4.

**Not shown:** a `restarting` or `paused` container (review minor n5). None was caught between two scrapes.

**Verdict:** Task 2 closed on the VM, 2026-12-07.

## Task 3: docker-autoheal restarts labelled containers that hang (`504868429`..`b4c567fcb`)

`docker exec <c> kill -STOP 1` is ignored, because PID 1 is a namespace init and ignores signals it has no handler for. So every hang below was made with `docker kill --signal=STOP <c>` from the host.

1. **A hung sidecar.**
   - **The hang.** SIGSTOP on `aura-arcadedb-mcp` at 10:54:45Z. Its probe is `wget --spider -T 3 …/health` every 10 s, with 12 retries. It turned `unhealthy` at 10:57:22Z.
   - **The restart.** autoheal logged at 10:57:23Z: `Container /aura-arcadedb-mcp (ecae7ed45e01) found to be unhealthy - Restarting container now with 10s timeout`. The new start was 10:57:34Z.
   - **Recovery.** `/readyz` answered 200 at 10:57:35Z. aura's start time did not change.
2. **A hung Aura.**
   - **The hang.** SIGSTOP on `aura` at 11:07:02Z. It turned `unhealthy` at 11:08:18Z, three 30 s probes later.
   - **The restart.** autoheal logged at 11:08:17Z: `Container /aura (e0f467c598c7) found to be unhealthy - Restarting container now with 30s timeout`. The `autoheal.stop.timeout` label was honoured.
   - **Recovery.** aura started again at 11:08:48Z. `/healthz` answered 200 at 11:08:55Z and `/readyz` at 11:09:00Z.
   - **Found: a false failure line.** autoheal also logged, at 11:08:47Z, `Restarting container e0f467c598c7 failed`. The restart had not failed.
     - **Why.** autoheal's entrypoint calls the Docker API with `curl --max-time "${CURL_TIMEOUT}"`, and `CURL_TIMEOUT` defaults to 30 s, the same as aura's stop timeout. So the client gave up while the daemon finished the restart.
     - **The fix** goes in the plan's minor sweep: set `CURL_TIMEOUT` above the largest stop timeout on the autoheal service.
3. **Memory down for 180 s.** `docker stop aura-arcadedb-mcp` at 10:59:04Z, `docker start` at 11:02:06Z. Throughout:
   - aura stayed `healthy` and `/readyz` answered 503;
   - `/readyz` answered 200 at 11:02:07Z;
   - aura was not restarted, and autoheal logged nothing.
4. **An unlabelled container is never touched.** `postgres` kept its start time, 07:47:20Z, through every step.
5. **The restart-loop rule fires live.**
   - **The restarts.** `docker restart aura-arcadedb-mcp` at 11:11:26, 11:14:00, 11:16:33, 11:19:06 and 11:21:40Z. Together with the three restarts above, `changes(…{container="arcadedb-mcp"}[1h])` read 8.
   - **The alert.** `/api/v1/alerts` lists `AuraContainerRestartLoop{container="arcadedb-mcp"}` as `firing`, active since 11:14:45Z: the first evaluation after the sixth change.
   - **Side effects.** aura was not restarted, `/readyz` answered 200 after the loop, and autoheal logged nothing during it.

**Not shown:**
- **`AuraContainerUnhealthy` live.** It needs a container unhealthy for 5 min that autoheal does not restart. Only its promtool case shows it.
- **A hang of the other labelled services** (embed, PIM, SearXNG, WhatsApp). Their probes were read in the task's inventory, not exercised.
- **A restart that really fails.** The false "failed" line means autoheal's log alone cannot tell a real failure from a timeout until `CURL_TIMEOUT` is raised.

**Verdict:** Task 3 closed on the VM, 2026-12-07, with one new minor (`CURL_TIMEOUT`) for the sweep.

## Task 4: A missing MCP sidecar is mounted late, and every reconnect is counted (`3c4e2d86d`)

1. **A late memory sidecar.**
   - **The start without it.** `docker stop aura-arcadedb-mcp`, then `docker restart aura` at 11:02:24Z. `/healthz` answered 200 at 11:02:33Z, and `/readyz` answered 503.
   - **The schedule.** After the 180 s boot budget, aura logged at 11:05:33Z: `mcp late mount: retrying on a schedule`, `server=memory`, `first_in=30s`.
   - **The late mount.** `docker start aura-arcadedb-mcp` at 11:05:35Z. aura logged at 11:06:03Z: `mcp live mounted`, `server=memory`, `tools=13`.
   - **Recovery.** `/readyz` answered 200 at 11:06:06Z, and aura's start time did not change.
   - **The counter.** `aura_mcp_reconnect_total{server="memory",outcome="late_mounted"}` read 1.
2. **A memory tool is used.**
   - **The turn.** The operator asked Claude to send it through Claude in Chrome. At 11:23Z a new cockpit conversation asked "Cosa ricordi di me? Cerca nella tua memoria a lungo termine." Aura answered from the operator's stored facts.
   - **The tool rows.** Read in a read-only transaction from `aura.tool_invocations`, every `end` row is `ok`:
     - `skill`;
     - `memory__memory_entities`, 187 ms;
     - `memory__memory_recall` three times: 232, 31 and 44 ms.
3. **The redial is not counted, because none happens.**
   - **What was measured.** The memory sidecar now speaks MCP protocol `2026-07-28` with no session: aura logs `mcp session open`, `protocol_version=2026-07-28`, `session_id=""`.
   - **What follows.** Across the five restarts of Task 3 item 5, aura logged no `mcp session closed` and no new session, so the supervisor had nothing to redial. `outcome="redialled"` never appeared.
   - **The contrast.** On 2026-12-04, build `955381135`, the same restart closed a session and opened one with a new id (prd.md §17). Now each call is its own request, so there is no session to lose. Whether a call made during the restart window fails was not measured.
   - **The counter's reach.** The `redialled` path is still counted for a sidecar that keeps a session; the unit test `TestRedialIsCounted` covers it.
   - **A restart clears the counter.** `aura_mcp_reconnect_total` is a process counter, so aura's restart at 11:08:48Z (item 2 of Task 3) cleared the `late_mounted` series.

**Not shown:**
- **A redial counted live.** No sidecar on the VM kept a session across a restart.
- **A late mount of PIM, WhatsApp or Gofer.** Only memory was held back.
- **A server dropped while its late mount was pending.** Only the unit test shows that the loop stops.

**Verdict:** Task 4 closed on the VM, 2026-12-07. With it, every task of the plan has run on the VM; the plan's own verdict follows the final review and the minor sweep.
