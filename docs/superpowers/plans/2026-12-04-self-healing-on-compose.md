# The stack heals itself on Docker Compose. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Status (2026-12-09):** closed. Tasks 1-4 are done and verified live on the lab VM. The final whole-branch review found Critical 0, Important 1 and Minor 2. The Important finding: hung boot-path MCP mounts could outlast aura's health window. One fix wave covered it, and that wave also fixed the swept task minors. The fix was verified live on 2026-12-09 with two hung box servers: `/healthz` answered at +94 s, inside the 390 s window, and there was no restart. Evidence: `docs/superpowers/verification/2026-12-04-self-healing-on-compose.md`.

**Goal:** On one host, a hung container restarts by itself, Aura included. An MCP sidecar missing
at Aura's start is mounted later without restarting Aura. Prometheus records both.

**Architecture:** Four live-checked slices:
1. **Aura's Docker healthcheck becomes liveness.** The updater and the installer wait on
   `/readyz` explicitly, so the bootstrap gate keeps its meaning.
2. **Aura exports metrics.** It reads every container of its Compose project read-only, and
   exports their health and start time. Prometheus rules flag a restart loop and a container stuck
   unhealthy.
3. **`docker-autoheal` restarts labelled containers that report unhealthy**, and only those that
   pass the spec's three-condition label rule.
4. **`liveMCPMount` retries a failed mount** on a Hermes-style schedule, and counts redials and
   late mounts.

**Tech Stack:** Go 1.27.4; the moby client (already a dependency: `cmd/aura/serve_dispatch.go:364`
`dockerClientFromEnv`, `internal/dockerfind`); OpenTelemetry metrics through `internal/obs`;
Prometheus rules tested with promtool; Docker Compose; bash (updater, installer).

**Spec:** [docs/superpowers/specs/2026-12-04-self-healing-on-compose-design.md](../specs/2026-12-04-self-healing-on-compose-design.md), approved 2026-12-04.

## Global Constraints

- **E2E on the VM at every step (operator rule, 2026-12-01).** A task closes only after its own E2E on the lab VM:
  1. push;
  2. "Publish Aura edge image" is green on the pushed SHA;
  3. the VM is updated (the operator authorized Claude to press "Aggiorna subito" in the operator's signed-in cockpit);
  4. `/healthz` `build_commit` equals the SHA;
  5. the behaviour is driven for real;
  6. `docs/superpowers/verification/2026-12-04-self-healing-on-compose.md` is updated.
- **Stop after every task.** After a task's E2E the controller reports and waits for the operator's go.
- **Peer sessions.** Before each push, `git fetch` and merge `origin/master`, and tell `aura-58` before a push or a VM update: it shares master and the VM's update button.
- **Shell.** `GO '<cmd>'` means `wsl -e bash -lc 'cd /mnt/d/Aura && export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH" GODEBUG=goindex=0 && <cmd>'`. Never run Go, Python, node or an `.exe` on the Windows host.
- **Tests per task.** Run only the task's own tests, as `GO 'go test -race -count=1 -run "<names>" ./<pkg>/'`. `db_integration` tests run against the disposable `aura_cov`, never the live `aura` DB.
- **Commit and push** from WSL with the `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks` prefix, using pathspec commits. Never `--no-verify`, never amend.
- **Files.** None goes above 600 LOC; split on touch. `deploy/aura-image-update.sh` is at 600 and `scripts/install.sh` at 599 today.
- **Updater tests.** Any change to `deploy/aura-image-update.sh` runs all three stub tests: `scripts/aura_image_update_test.sh`, `scripts/aura_update_consent_test.sh`, `scripts/cloudflare_update_test.sh`. A new docker call is a new line in every allowlist that reaches it.
- **Payload.** After touching `compose.yaml`, `deploy/*` or `scripts/install.sh`, run `GO 'make payload-manifest'` and commit the manifest.
- **Metrics labels are closed sets** (`internal/obs/catalog.go` `allowedAttributeValues`):
  - `container` is a Compose service name from a fixed list, or `other`;
  - `server` is `memory`, `calendar`, `whatsapp`, `mail`, or `other`.

  No free-form name reaches Prometheus.
- **Metric names, exact:**
  - `aura_container_health{container,state}`, where `state` is one of `healthy`, `unhealthy`,
    `starting`, `none`, `stopped`;
  - `aura_container_started_at_seconds{container}`;
  - `aura_mcp_reconnect_total{server,outcome}`, where `outcome` is one of `redialled`,
    `late_mounted`, `failed`.
- **The late-mount schedule, exact:** 30 s, 1 min, 2 min, 5 min, 10 min, 30 min, then every 60 min for the life of the process.
- **The autoheal environment, exact:**
  - `AUTOHEAL_CONTAINER_LABEL=autoheal`;
  - `AUTOHEAL_ONLY_MONITOR_RUNNING=true`;
  - `CURL_TIMEOUT=60`, above the largest `autoheal.stop.timeout` (aura's 30), added by the
    final review's fix wave (q1, 2026-12-07): at the default 30 a restart that went through
    was logged as failed;
  - the image `willfarrell/autoheal` pinned by digest;
  - `network_mode: none`.
- **Rule thresholds, exact:**
  - `changes(aura_container_started_at_seconds[1h]) > 5`;
  - `aura_container_health{state="unhealthy"} == 1` for `5m`.
- **On the VM:**
  - container stops and hangs happen only in the task's E2E, with the operator told beforehand;
  - database reads run `BEGIN TRANSACTION READ ONLY … ROLLBACK`;
  - `/opt/aura/.env` is never read;
  - a hang is simulated with `docker exec <c> kill -STOP 1`, and undone by the restart itself or by `kill -CONT 1`.
- **Downloads.** The autoheal image is a new pull on the VM and in CI. The controller asks the operator before Task 3's first push.
- **Implementer self-test** before each commit:
  - fail closed on a Docker error: no metric is better than a wrong one;
  - boundary inputs: no containers, a container with no health, a container with no Compose label;
  - two mounts racing for the same server;
  - a restart in the middle of a retry.

## Review Focus

1. **The operator disables or uninstalls a server while its late mount is pending.** The retry stops, and never mounts a server the operator turned off (Task 4: `TestLateMountStopsWhenTheServerIsDisabled`).
2. **A late mount racing an operator `MountNow` of the same server** leaves one mount, one closer, and no leaked session (Task 4: `TestLateMountAndMountNowLeaveOneMount`).
3. **Docker unreachable or slow.** The container metrics are absent, not zero, and the observer never blocks the boot or `/readyz` (Task 2: `TestContainerObserverWithoutDockerExportsNothing`).
4. **An update restarts `aura` up to about three times.** The restart-loop rule stays silent for one update (Task 2: the promtool case `update_restarts_stay_below_the_loop_threshold`).
5. **Memory down for more than 90 s** leaves Aura's Docker health `healthy`, so autoheal never restarts Aura for a sidecar outage. Task 1 checks this live, and Task 3 again with autoheal running.

## Decisions taken while writing this plan

- **Order:** liveness, then metrics, then autoheal, then late mounts.
  - Liveness comes first because autoheal must never see a readiness probe on Aura.
  - Metrics come before autoheal, so Task 3's E2E shows each restart in Prometheus.
- **A hang is `kill -STOP 1`.** A frozen PID 1 stops answering its probe, while `docker exec` and
  `docker restart` still work. It is the real failure mode (alive but stuck), not an exit.
- **The Compose project** is read from the `com.docker.compose.project` label of the container named
  `aura`, found with `dockerfind.FindByName` (`container_name: aura` is fixed in `compose.yaml`).
  The containers are listed with that label as a filter.
- **The fixed list of Compose services** lives in Go. A unit test reads `compose.yaml` and asserts
  that the list equals its `services:` keys, so the list cannot drift.
- **The late mount covers `StartReconnect`'s failures and the boot loop's.** It does not cover an
  operator's `MountNow` failure, which the operator sees and can retry. A no-grant-owner skip is
  not retried, because `OnAuthorized` mounts it when a grant appears.
- **The boot loop hands a failure over** through an optional `onMountFailed func(name string, server mcp.ManagedServer)`, which is nil outside `aura serve`.
- **The readiness gate:** one shell function, `wait_aura_ready <timeout_seconds>`. It polls
  `docker exec aura curl -fsS --max-time 3 http://127.0.0.1:9080/readyz` every 5 s. It lives in one
  file that both the updater and the installer source, so there is no copy. The builder picks the
  file and confirms the installer can reach it from the payload.

## File structure

| File | Responsibility | Task |
|---|---|---|
| `compose.yaml` | aura's liveness probe; the `autoheal` service; the `labels: [autoheal=true]` | 1, 3 |
| `deploy/aura-image-update.sh` (+ a split file) | the updater waits on `/readyz` | 1 |
| `scripts/install.sh` | the installer waits on `/readyz` after `up --wait` | 1 |
| `prd.md` §17 | the dated paragraph recording the 2026-12-04 measurement and the design | 1 |
| `internal/stackhealth/` (new) | the container observer: list, fold, export | 2 |
| `internal/obs/catalog.go` | the new instrument IDs, attribute keys and closed values | 2, 4 |
| `cmd/aura/serve_observability.go` | wires the observer | 2 |
| `observability/prometheus/rules/aura-alerts.yml`, `tests/aura-rules.test.yml` | the two rules and their cases | 2 |
| `scripts/coverage_package_policy.json` | the new package at the 85% floor | 2 |
| `cmd/aura/mcp_live_mount.go` (+ `mcp_live_mount_retry.go`, new) | the late-mount loop | 4 |
| `cmd/aura/main.go` | the boot loop hands failures over | 4 |
| `internal/agent/mcptools/bridge_supervisor_redial.go` | counts the redials | 4 |
| `internal/agent/mcptools/mount_retry.go` | stale "immutable registry" comments fixed on touch | 4 |

---

### Task 1: Aura's Docker healthcheck is liveness; updates and installs wait on readiness

**Files:**
- Modify: `compose.yaml:366-372`, `deploy/aura-image-update.sh` (`wait_healthy aura` call sites at 467, 508, 521), `scripts/install.sh:571`, `prd.md` §17
- Create: the shared file holding `wait_aura_ready`
- Test: the three updater stub tests; `cmd/aura/compose_boot_order_test.go` or the compose contract test that pins aura's probe

**Interfaces:**
- Produces: `wait_aura_ready <timeout_seconds>`, which returns 0 when `/readyz` answered 2xx and 1 on timeout.

- [x] **Step 1: The "before" measurement on the VM, on the current build.**
  - Tell the operator, then run `docker stop aura-arcadedb-mcp` for 180 s, sampling `docker inspect -f '{{.State.Health.Status}}' aura` every 15 s.
  - Then `docker start aura-arcadedb-mcp`.
  - Expected: `aura` turns `unhealthy`, which is the problem.
  - Record it in the verification file.
- [x] **Step 2: The PRD paragraph first, alone.** Add a dated bold paragraph to prd.md §17, "Self-healing on Compose (2026-12-04)". It records:
  - the 15:06 restart measurement and Step 1's result;
  - the decision: liveness probe, autoheal, late mounts, metrics;
  - what the measurement does not prove (the spec's list).

  Commit (`docs(prd): record the self-healing measurement before the code`).
- [x] **Step 3: Failing test.**
  - Find the test that pins aura's healthcheck command, or add `TestAuraHealthcheckIsLiveness` beside the compose contract tests in `cmd/aura`.
  - It asserts that aura's `healthcheck.test` calls `http://127.0.0.1:9080/healthz`, not `/readyz`.
  - In the updater stub test, assert that an apply calls `docker exec aura curl -fsS --max-time 3 http://127.0.0.1:9080/readyz` after `wait_healthy aura`, and fails the apply when it never answers.
- [x] **Step 4: Run them.** Expected: FAIL.
- [x] **Step 5: Implement.**
  - The probe becomes `curl -fsS --max-time 3 http://127.0.0.1:9080/healthz >/dev/null`. Update its comment: liveness only, an outage elsewhere must not restart this process.
  - Add `wait_aura_ready`, and call it after each `wait_healthy aura` in the updater, with `HEALTH_TIMEOUT_SECONDS`. Call it after `compose up --wait` in `install.sh`, with 300 s. Its failure message names `/readyz`.
  - Split the updater so it stays at or under 600 LOC.
  - Add the new docker call to every stub allowlist that reaches it.
  - Run `make payload-manifest`.
- [x] **Step 6: Run tests.** Run the three updater stub tests, `bash scripts/payload_manifest_gate.sh`, and the compose contract tests in `cmd/aura`. Expected: PASS.
- [x] **Step 7: Commit** (`fix(compose): aura's Docker health is liveness; updates wait on /readyz`).
- [x] **Step 8: E2E on the VM.**
  - **The update itself.** The updater log shows the readiness wait after `wait_healthy aura`, and the apply succeeds.
  - **Step 1 again.** `aura` stays `healthy` through the 180 s memory outage; `/readyz` is not ready meanwhile, and `ready` again after the start.
  - Record both in the verification file. Stop for the operator.

### Task 2: Aura exports container health and start time; Prometheus flags loops

**Files:**
- Create: `internal/stackhealth/observer.go`, `internal/stackhealth/services.go`, and their tests
- Modify: `internal/obs/catalog.go`, `cmd/aura/serve_observability.go`, `observability/prometheus/rules/aura-alerts.yml`, `observability/prometheus/tests/aura-rules.test.yml`, `scripts/coverage_package_policy.json`

**Interfaces:**
- Consumes: `dockerClientFromEnv()` (`cmd/aura/serve_dispatch.go:364`), `dockerfind.FindByName`.
- Produces:
  - `stackhealth.NewObserver(cfg stackhealth.Config) (*stackhealth.Observer, error)`, with `Config{Docker stackhealth.Docker; Interval time.Duration; Logger *slog.Logger}`;
  - `(*Observer).Run(ctx)` and `(*Observer).Close() error`, on the `retention.DiskObserver` pattern: a ticker, an observable gauge callback, and an atomic snapshot;
  - `stackhealth.FoldService(name string) string`, which returns the name when it is in the fixed list, else `"other"`.
  - The interval is 30 s.

- [x] **Step 1: Failing tests.**
  - `TestServicesListMatchesCompose`: the fixed list equals the `services:` keys of `compose.yaml`.
  - `TestFoldServiceFoldsUnknownNamesToOther`.
  - `TestContainerObserverExportsHealthAndStart`: with a fake Docker of three containers (`healthy`, no health, `exited`), the gauges read `state="healthy"`, `state="none"` and `state="stopped"`, each with the container's `StartedAt` as Unix seconds.
  - `TestContainerObserverWithoutDockerExportsNothing`: a Docker error leaves no series and logs once.
  - `TestContainerObserverIgnoresOtherProjects`.
  - Catalog tests for the new instruments and values.
  - Promtool cases:
    - `restart_loop_fires_above_five_an_hour`;
    - `update_restarts_stay_below_the_loop_threshold`, with three restarts in an hour;
    - `unhealthy_for_five_minutes_fires`.
- [x] **Step 2: Run them.** Expected: FAIL.
- [x] **Step 3: Implement.**
  - **The project.** The observer finds the container named `aura` and reads its project label.
  - **The listing.** It lists `All: true` with that project filter. It reads health only while a container is running: a stopped container keeps a stale `unhealthy`, measured 2026-12-04 in `internal/localsidecars`. It folds `com.docker.compose.service` through `FoldService`.
  - **The wiring.** It is wired after the disk observer, never on the boot's critical path.
  - **The rules** go in a new group with `severity: ticket`, each with a runbook line. Add the package at the 85% floor.
- [x] **Step 4: Run tests.** Run `GO 'go test -race -count=1 ./internal/stackhealth/ ./internal/obs/'`, the `cmd/aura` observability wiring tests, and `GO 'make observability-check'` (promtool). Expected: PASS.
- [x] **Step 5: Commit** (`feat(obs): aura exports its stack's container health and start times`).
- [x] **Step 6: E2E on the VM.**
  - From Prometheus, check that `aura_container_health` lists every running service, each with one state at 1, and that `aura_container_started_at_seconds` matches `docker inspect`.
  - `docker restart aura-arcadedb-mcp` once; `changes(aura_container_started_at_seconds{container="arcadedb-mcp"}[10m])` becomes 1.
  - Record it, and stop for the operator.

### Task 3: docker-autoheal restarts labelled containers that hang

**Files:**
- Modify: `compose.yaml` (the new `autoheal` service; the labels), `scripts/payload_manifest.txt`, the image-tracking file that covers compose images (`.github/dependabot.yml` or `.github/upstream-watch.tsv`)
- Test: a compose contract test in `cmd/aura`

**Interfaces:**
- Consumes: Task 1's liveness probe on `aura`, and Task 2's metrics as evidence.

- [x] **Step 1: The probe inventory**, written into the task report before any label is set. For `aura-llm`, `aura-llama-decide`, `searxng`, `prometheus`, `aura-pim-mcp`, `whatsapp` and `aura-gofer`, read the probe's source (for the forks, their health handler) and record a verdict on the spec's three conditions.
  - A service labels only on three yeses.
  - `aura`, `arcadedb-mcp` and `aura-llama-embed` are labelled by the spec.
  - The spec's "not labelled" list stays unlabelled.
- [x] **Step 2: Failing test.** `TestAutohealWatchesOnlyTheLabelledServices`, a compose contract test. It asserts:
  - the `autoheal` service has the exact environment, `network_mode: none`, a digest pin and `restart: unless-stopped`;
  - the set of services labelled `autoheal=true` equals the Step 1 list exactly;
  - none of the spec's "not labelled" services carries the label.
- [x] **Step 3: Run it.** Expected: FAIL.
- [x] **Step 4: Implement.**
  - **The image.** Before this step the controller asks the operator for the download. Take autoheal's digest from the registry with `docker buildx imagetools inspect willfarrell/autoheal:1.1.0`; the inspect alone pulls nothing.
  - **The socket.** It is mounted as Aura's is.
  - **The labels** are set, the image is tracked, and `make payload-manifest` is run.
- [x] **Step 5: Run tests.** Run the compose contract tests, `bash scripts/payload_manifest_gate.sh`, and the three updater stub tests if the updater's service list changed. Expected: PASS.
- [x] **Step 6: Commit** (`feat(compose): autoheal restarts the labelled containers that hang`).
- [x] **Step 7: E2E on the VM.** Tell the operator first.
  1. **A hung sidecar.** `docker exec aura-arcadedb-mcp kill -STOP 1`. Within its health window plus 5 s, autoheal restarts it (its log names it), and `aura_container_started_at_seconds{container="arcadedb-mcp"}` changes. Aura re-dials memory as on 2026-12-04, and `/readyz` returns to `ready`.
  2. **A hung Aura.** `docker exec aura kill -STOP 1`. Autoheal restarts `aura`, `/healthz` answers again, and the start time changes.
  3. **Memory down for 180 s** (Review Focus 5): `aura` is not restarted.
  4. **An unlabelled container** (`postgres`) is never touched: its start time is unchanged throughout.
  5. **The restart-loop rule fires live** (spec acceptance 6). Repeat item 1 until arcadedb-mcp has
     been restarted six times within the hour. The restart-loop alert is then pending or firing in
     Prometheus' `/api/v1/alerts`.

  Record it, and stop for the operator.

### Task 4: A missing MCP sidecar is mounted late, and every reconnect is counted

**Files:**
- Create: `cmd/aura/mcp_live_mount_retry.go`, `cmd/aura/mcp_live_mount_retry_test.go`
- Modify: `cmd/aura/mcp_live_mount.go:72-226`, `cmd/aura/main.go` (the "mcp mount failed" branch), `internal/agent/mcptools/bridge_supervisor_redial.go`, `internal/agent/mcptools/mount_retry.go` (stale comments), `internal/obs/catalog.go`

**Interfaces:**
- Produces:
  - `lateMountDelay(attempt int) time.Duration`: attempts 0 to 5 map to 30 s, 1 min, 2 min, 5 min, 10 min, 30 min; then 60 min;
  - `(*liveMCPMount).retryLate(ctx context.Context, name string, server mcp.ManagedServer)`;
  - `obs.FoldMCPServer(name string) string`.

- [x] **Step 1: Failing tests.**
  - `TestLateMountDelaySchedule`, with the exact values above. Attempt 6 and attempt 100 are both 60 min.
  - `TestLateMountMountsWhenTheServerComesUp`: a fake mount fails twice, then succeeds. Mounted becomes true, one closer is recorded, `late_mounted` is counted once, and the loop ends.
  - `TestLateMountStopsWhenTheServerIsDisabled`: the runtime set drops the server between attempts, so no further attempt is made.
  - `TestLateMountAndMountNowLeaveOneMount`: an operator `MountNow` lands while a retry is pending, so the retry sees it mounted and stops. There is one closer, and no session is opened twice.
  - `TestLateMountStopsOnClose`: `Close()` ends the loop with no goroutine leaked (goleak).
  - `TestRedialIsCounted`, in mcptools: a redial after a transport death counts `redialled`, and an exhausted redial counts `failed`.
  - `TestFoldMCPServer`: the four first-party names pass, and anything else becomes `other`.
- [x] **Step 2: Run them.** Expected: FAIL.
- [x] **Step 3: Implement.**
  - `mount` gains a way to report failure, and `StartReconnect` hands each failed server to `retryLate` in its own goroutine, tied to `processCtx`.
  - Before each attempt, `retryLate` checks four things: the mount is not closed, the server is not already mounted, the server is still in `mcpRuntimeSet()`, and its owner context still resolves.
  - The boot loop's failure calls `onMountFailed` when it is set. `aura serve` sets it to hand the server to `liveMCPMount`, which then owns its closer.
  - Fix the stale "immutable registry" comments in `mount_retry.go` on touch.
- [x] **Step 4: Run tests.** Run `GO 'go test -race -count=1 -run "TestLateMount|TestRedialIsCounted|TestFoldMCPServer" ./cmd/aura/ ./internal/agent/mcptools/ ./internal/obs/'`, then `cmd/aura`'s MCP mount tests in full. Expected: PASS.
- [x] **Step 5: Commit** (`feat(mcp): a sidecar missing at start is mounted late, and reconnects are counted`).
- [x] **Step 6: E2E on the VM.** Tell the operator first.
  1. **A late memory sidecar.** `docker stop aura-arcadedb-mcp`, then `docker restart aura`, and wait until `/healthz` answers. With memory down, `/readyz` is not ready. Then `docker start aura-arcadedb-mcp`. Within the schedule, the log shows "mcp live mounted" for memory with no Aura restart (Aura's start time is unchanged), `aura_mcp_reconnect_total{server="memory",outcome="late_mounted"}` is 1, and `/readyz` is `ready`.
  2. **A memory tool is used.** With the operator's go, one cockpit turn asks Aura something that uses a memory tool. The conversation's tool rows show the call succeeded.
  3. **The redial is counted.** `docker restart aura-arcadedb-mcp` makes `outcome="redialled"` count 1.

  Record it, write the plan's verdict, and stop for the operator.
