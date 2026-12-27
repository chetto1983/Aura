# Sidecar update tracking: Dependabot, the upstream watch and the lab VM (2026-11-30 / 12-01)

**What was tested:** Task 6 of `docs/superpowers/plans/2026-11-30-sidecar-update-tracking.md`, against spec `2026-11-30-sidecar-update-tracking-design.md`. The goal was that every pin the stack runs has a watcher, and that the new pins reach an appliance.

**Shipped by:** `0579c104e` and its parents. The lab VM ran its edge image from 2026-11-30 16:09 UTC, applied by its own updater.

## Dependabot's first run under the widened entry

The run went at 2026-11-30, 15:54 UTC, triggered by the push that changed `.github/dependabot.yml`.

| PR | Image | Move |
|---|---|---|
| #318 | chetto1983/aura-whisper-server | 2026.11.27.0624 → 2026.11.30.0634 |
| #319 | remsky/kokoro-fastapi-cpu | v0.9.2 → v0.10.0 |
| #320 | postgres | 18.6-alpine → 18.7-alpine (a minor; majors ignored) |
| #322 | ghcr.io/searxng/searxng | `latest` → `latest`, digest only |
| #323 | grafana/grafana | 13.2.5 → 13.3.2 |
| #324 | prom/prometheus | v3.13.5 → v3.16.0 |
| #325 | tecnativa/docker-socket-proxy | v0.5.0 → 3.4 |
| #326 | dxflrs/garage | v2.4.1 → v2.6.0 |

- **Images with no PR.** ArcadeDB and Tempo got none. Docker Hub on 2026-12-01 had 26.11.1 and 3.1.1 as their newest releases, the versions already pinned.
- **The same run's other PRs:**
  - #321, the pip group, moved `docker/aura-ingest` and `docker/aura-sandbox` in one PR;
  - #328, the docker-base group, moved the uv stage in both Dockerfiles in one PR.

## The weekly scan's upstream job

The scheduled run was 46459393804 on 2026-11-30.
- **Timing.** It started at 16:13 UTC, 11 h 32 min after its 04:41 cron, and so ran the workflow pushed that afternoon.
- **The issue.** It opened issue #330.
- **`Upstreams reviewed`: failure.** It listed exactly the three rows the plan expected:

| upstream | reviewed | now |
|---|---|---|
| pim-upstream | 3b2762b7 | 3f641b80 |
| whatsmeow | b2b1e71d | f669d7f5 |
| llama.cpp | v0.8.0 | v1.1.0 |

- **`Dependabot ran`: success**, including the pip entry under its new title.
- **This replaces Step 5's dispatch.** The plan asked for a dispatched run, which opens no issue. The scheduled run shows more: the red job, the green job and the issue.
- **A red Monday is expected** (review M8). whatsmeow moves almost weekly, so the `security-scan` issue stays open until each row is reviewed and its `reviewed` value bumped. Read that as the job working, not as a scan regression.

## Lab VM

The checks were read-only, over SSH by key as `aura`. `/opt/aura/.env` is not read.

| Check | Result |
|---|---|
| `aura-whatsapp` `.Config.Image` | `ghcr.io/chetto1983/whatsapp-mcp:0.3.1@sha256:f2045e74…`, healthy (2026-11-30 16:10 and 2026-12-01 07:38) |
| `AURA_WHATSAPP_MCP_IMAGE` in `.env` | updater journal, 2026-11-30 16:09:22: `env: retired AURA_WHATSAPP_MCP_IMAGE removed from .env.` |
| `aura-searxng` `.Config.Image` | `ghcr.io/searxng/searxng:latest@sha256:ed612bca…`, healthy |
| `aura-postgres` `.Config.Image` | `postgres:18.6-alpine@sha256:9ba53c7d…`, healthy |
| `web_search` through the agent | 53 results. The `[aura-misura]` conversation was deleted. |
| `whatsapp__list_chats` through the agent | 3 chats, and the link status answered |

- **A 502 during the edge restart.** One `/agent/run` returned 502 while the updater restarted the edge. The retry answered.

## The WhatsApp fork moves through a release

- **The bump.** The scan's whatsmeow row was handled in the fork with `fix(deps): update whatsmeow to f669d7f`: chetto1983/whatsapp-mcp#19, merged as `e1170779f`.
- **Local checks.** go build, vet, `go test -race` and golangci-lint v2.14.0 were all green in WSL.
- **A fork-only trap.** GitHub had disabled workflows on the fork ("Workflows on this fork have been disabled"), while the REST API still reported Actions as enabled. Nothing ran on the PR or on the merge push.
  - The operator approved re-enabling them on 2026-12-01.
  - CI and Release Please were then dispatched by hand.
- **The release.** The release PR (chetto1983/whatsapp-mcp#20) passed CI and Security and was merged. Its publish run put `0.3.2@sha256:c0d32c10…` on ghcr.io from tag `v0.3.2`.
- **Aura's side.** The pin moves in compose.yaml, both ci.yml jobs and `scripts/mcp_live_integration.sh` in one commit of Claude's own (the multi-file rule), not through a Dependabot PR. The whatsmeow row's `reviewed` moves to `f669d7f5` in the same commit.

## The moved sidecars on the lab VM (`09d4b4609`, 2026-12-01 09:00-09:45 UTC)

**The garage-data backup.** Before the push, the v2.4.1 volume was snapshotted with `garage meta snapshot --all` and tarred (171 entries) into `/home/aura/backups/` on the VM. The identity bucket held 1 object (9.1 kB) and `aura-assets` 0.

**The apply.** The first apply failed, and the updater was fixed in `1c939ff6c`.
- **What failed.** It pulled about 17 GB of new images while the ones they replaced were still on the 57 GB disk, and the disk reached 100%:
  - Prometheus v3.16.0 and Kokoro v0.10.0 restart-looped on `no space left on device`;
  - Grafana waited on Prometheus;
  - at 09:13 Postgres was unhealthy;
  - the tick exited 1.
- **Why it would never recover alone.** The reclaim ran only after a successful apply, so no later tick would ever have freed the space.
- **Freeing it by hand.** With the operator's approval, `docker image prune -a` freed 19.67 GB.
  - That also removed the sign-in browser image (`lscr.io/linuxserver/chromium`, 4.7 GB), which no container ran at that moment.
  - Aura downloads it again on first use, and it was re-pulled at once.
- **Completion.** The 09:24 tick then completed: "Aura image update completed; the appliance is healthy".

**The fix.** `1c939ff6c` runs `remove_superseded_images` before every tick pulls anything. It spares every image a pin names, and Docker refuses an image a container uses. A new case in `scripts/aura_image_update_test.sh` failed before the change.

| Sidecar | Check | Result |
|---|---|---|
| Garage v2.6.0 | `garage status`; bucket info; bootstrap log | v2.6.0; the same object counts (1 and 0); "bucket aura-assets key is ready" |
| Garage v2.6.0 | the data blocks on the volume against the pre-upgrade tar | 2 blocks before and after, both byte-identical (`cmp`) |
| Garage v2.6.0 | a new upload: presign, PUT, finalize, download | 200 at each step, and the same bytes back |
| Garage v2.6.0 | the pre-existing asset rows | 17 rows, all `NoSuchKey` before the upgrade too: the bucket held 1 object. This is the known acked-write-loss case, not the upgrade |
| Postgres 18.7 | healthy; `REINDEX INDEX CONCURRENTLY` on every GIN index, as the 18.7 notes advise | 2 GIN indexes (`conversation_turns_content_trgm` in 0.98 s, `mcp_server_profiles_idx` in 0.11 s); 0 invalid indexes |
| Kokoro v0.10.0 | `POST /v1/audio/speech`, `if_sara`, opus | 200, `audio/opus`, 33 KB; 1.7 GiB RSS |
| whisper 2026.11.30.0634 | the container's env | `WHISPER_DISABLE_USAGE_COUNTS=1` |
| SearXNG 2026.11.30-ac80ddb03 | JSON search on the VM | general 51 results; news 24, and 3 for the last week (upstream engines, see the scheduled-tasks file) |
| Grafana 13.3.2 / Prometheus v3.16.0 | `/api/health`; `/-/ready`; active targets | ok; ready; 3 of 3 up |
| WhatsApp 0.3.2 | `whatsapp__list_chats` through the agent | link up, 63 chats |

**What this does not prove:**
- **Garage at larger scale:** a large volume and a two-node layout;
- **Grafana:** whether its dashboards render;
- **WhatsApp:** whether messages newer than 2026-11-24 reach the bridge;
- **Kokoro:** a Telegram voice note through it.

## Verdict

- **Every pin has a watcher.**
  - Dependabot proposed every third-party image that had a newer release.
  - The upstream job reported the three upstreams Dependabot cannot read.
  - The appliance runs the new pins, and the retired key is gone.
- **Score: 9.8/10, so this file does not close the plan** (the Definition of Done asks for more than 9.8).
  - Every check the plan names was measured.
  - The fork's release path depended on a GitHub setting the plan had not foreseen. It was found and fixed the same day.
  - **What holds it at 9.8:** the acknowledge half of the loop has not run. A bumped `reviewed` value clearing its row on the next scheduled scan closes it: whatsmeow, once Aura pins the fork's 0.3.2.

## 2026-12-27: an acknowledged row stays clear, and the plan closes

Read from the "Upstreams reviewed" job of three scans. The row was bumped in between by `c7349d8e3`, `bd91a5720` and
`4f6b0c92d`, on the evening of 2026-12-21.

| Row | 2026-12-21 12:21 UTC, scheduled (50799499225) | 2026-12-21 21:07 UTC, by hand (50899341007) | 2026-12-23 09:47 UTC, by hand (51301640933) |
|---|---|---|---|
| llama.cpp | red | clear | clear |
| pnpm | red | clear | clear |
| ruff | red | clear | clear |
| osv-scanner | red | clear | red again: v2.8.1 came out |
| whatsmeow | red | clear | red again: upstream moved |

- **The loop closes both ways.** A bumped `reviewed` clears its row, the row stays clear while upstream stands still, and it goes red
  at the next move.
- **What it does not prove:** the same on a scheduled run. The two later scans were started by hand, with the same job.
- **Score: 9.9/10.** This closes the plan.

## What this does not prove

- **Postgres and Garage majors held back.** No major was released in the window.
  - Postgres: only the ignore rule and `TestComposePinsDependabotCanMove`'s `18.N` shape assert it.
  - Garage: the ignore rule, and `TestGarageBootstrapCLIMatchesTheServerPin` turns any compose-only Garage PR red.
- **The sidecar PRs themselves.** Each is measured as it merges: release notes first, then the container healthy and working on the VM.
- **The cron's usual delay.** 11 h 32 min is one sample.
