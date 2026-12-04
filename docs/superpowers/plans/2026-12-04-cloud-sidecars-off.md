# Local model sidecars stop when the cockpit picks the cloud. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `aura-stt` and `aura-tts` run only while the cockpit routes their backend locally. The cockpit shows each one's state, and switching back to local works from the cockpit alone.

**Architecture:**
- **Server:**
  - A new package, `internal/localsidecars`, holds:
    - a pure desired-state table over `*config.Config`;
    - a reconcile loop over an `Engine` interface;
    - the moby-client `Engine`.
  - `cmd/aura` starts the loop at serve boot, in the appliance only (`AURA_IN_CONTAINER=1`), and hands its snapshot to `agui`.
  - `agui` serves `GET /api/admin/sidecars`.
  - In Task 3, the embedding-route preview starts and holds the embed sidecar before it probes a local route.
- **Browser:** one status line per sidecar under the Backends group of the model settings.

**Tech Stack:** Go 1.27; `github.com/moby/moby/client` v0.6.3 (already a dependency); React 19 + TypeScript, vitest, react-i18next (en + it).

**Spec:** [docs/superpowers/specs/2026-12-04-cloud-sidecars-off-design.md](../specs/2026-12-04-cloud-sidecars-off-design.md).

## Global Constraints

**Containers**
- Only the three fixed names `aura-stt`, `aura-tts` and `aura-llama-embed` are ever started or stopped.
- No name comes from a request, a setting or the model.
- No container is ever created, recreated or removed.
- `compose.yaml` services keep their definitions. Only comments change.

**Fail safe**
- A Docker API that does not answer stops nothing. It shows `unknown` and logs once per change of state, never once per tick.
- A sidecar is started at most once per process.
  - A failed start, or a container that is not running again at the next tick, shows `start_failed` until the next boot.
  - An `unhealthy` container stays `running` with health `unhealthy`.
  - A container that ran and was then stopped shows `stopped`.

  (Corrected 2026-12-04 by the final review; Call 5 of the spec and the code agree.)
- The loop never holds the boot. It runs in its own goroutine, ends with serve's context, and leaks nothing (goleak).

**Wire names, exact**
- `GET /api/admin/sidecars` returns `{"sidecars":[{"name","backend","wanted","state","health"}]}`:
  - `backend` ∈ `stt | tts | embed`;
  - `state` ∈ `running | stopped | starting | missing | unknown | start_failed`;
  - `health` ∈ `healthy | starting | unhealthy | none`.
- The route is admin-only, through the parent-mux `RequireCapability(identity.create)` (Decision 1 of Task 1). It answers 403 otherwise, and 503 `{"error":"sidecars not configured"}` when the loop is not wired (a native process).
- Task 3 adds the refusal code `sidecar_starting` to the embedding preview's `refusals`.

**UI rules**
- The status lines live in the Backends group (`web/src/settings/ModelSettingsPanel.tsx`), in a new `SidecarStatus.tsx`, with no new settings section.
- Copy goes in the existing settings i18n resources, in English and Italian. Italian uses the informal "tu".

**Aura's rules**
- Stay on `master`. Make one atomic commit per task, by pathspec, because a peer session commits in this tree. From WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`. Never amend, never `--no-verify`, never stage a file you did not change.
- Files stay at or under 600 LOC. Comments only for a non-obvious why.
- Go tests run in WSL with `export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH`, as `go test -race -count=1 -run '<names>' ./<pkg>/`. Never the whole suite per task.
- Web tests run in WSL from `/mnt/d/Aura/web`, the same PATH first:
  - `npx vitest run <files>`;
  - `npm run typecheck`;
  - `./node_modules/.bin/oxlint --type-aware --max-warnings=0 <files>`.
- **Coverage.** `internal/localsidecars` is new.
  - Task 1 adds it to `scripts/coverage_package_policy.json` as `{"mode": "target"}`, which is the exact 85% floor.
  - The moby `Engine` is covered daemon-free, against an `httptest` Engine API, so the package needs no docker tier.
- No new env var. The loop interval (60 s), the embed grace (180 s) and the preview hold (15 min) are package constants.

**Live, every task**
- Push, CI green on the SHA, and the VM updated by its updater on the operator's click.
- Then the behaviour driven on the VM through the cockpit, as the operator or headless as the plan's test admin.
- Then the verification file `docs/superpowers/verification/2026-12-04-cloud-sidecars-off.md` is appended, and work stops for evaluation with the operator.

## Review Focus

1. **Docker unreachable at boot or mid-run.** Expected: nothing stopped, `unknown` in the status, one log line per change of state. → Task 1, `TestLoopUnknownStopsNothing`.
2. **A sidecar that cannot start.** Expected: `start_failed`, no second start in this process, and a restart of `aura` tries again. → Task 1, `TestLoopStartsOncePerProcess`.
3. **`docker compose up -d` without recreating `aura`.** Expected: the unwanted sidecar is stopped within one interval. → Task 1, live step.
4. **The embed sidecar right after a route change.** Expected: not stopped inside the 180 s grace, nor while a preview hold is open, and stopped at the first tick after both end. → Task 3, `TestLoopEmbedGraceAndHold`.
5. **A container that does not exist** (the profile-less sidecar renamed, or a bare Compose without it). Expected: `missing`, never created. → Task 1, `TestEngineMissingIs404`.
6. **The typed-nil footgun on the optional status provider in `agui`.** Expected: an unwired loop answers 503, not a panic, as `serve_voice.go` avoids for the voice clients. → Task 1, `TestSidecarsRouteUnwired`.
7. **A stopped container's stale health.** Docker keeps `Health.Status: unhealthy` on an exited container (measured 2026-12-04). Expected: the status says `stopped` with health `none`, never `unhealthy`. → Task 1, `TestEngineDocker` "exited with stale health".
8. **`install.sh` re-run on a cloud-routed host** (found by the final review, 2026-12-04).
   - **Risk:** `compose up -d --wait` fails if the loop stops a sidecar before it is healthy.
   - **Expected:** an unwanted starting container is left to settle, and stopped one settle tick
     later.
   - **Test:** `TestLoopLetsAnUnwantedStartingContainerSettle`, plus the live rerun in the
     verification file.

## Decisions taken while writing this plan

1. **The loop runs only in the appliance** (`AURA_IN_CONTAINER=1`, as `internal/sidecarurl` reads it). A native `aura serve` on a developer machine never stops that machine's containers.
2. **Find by exact name, shared, not duplicated.** `usersandbox.findBox`'s body becomes the exported `FindByName(ctx, lister, name) (id string, err error)` in a new `internal/dockerfind`, and `findBox` calls it. This is refactor-on-touch under REUSABLE CODE. `internal/sandbox/usersandbox`'s own tests must stay green.
3. **One Docker client constructor.** `cmd/aura/serve_dispatch.go` gains `dockerClientFromEnv()`, used by `buildSandboxRouter` and by the loop's wiring, so `client.New(client.FromEnv)` is written once.
4. **Health through inspect, not the list summary.** The summary carries `Health` only since API v1.52, and a client's Docker may be older.
5. **The stop uses the daemon's default timeout.** `ContainerStopOptions{}` leaves the timeout to the container's own `StopTimeout`, then Docker's default.
6. **Two tasks, one per backend.** Each closes live.
   - **Task 3 is dropped** (operator, 2026-12-04, "Parti pure" on the recommendation). The 2026-12-04 measurement gives the embed sidecar about 0.4 GiB against 15–17 ms per turn locally versus 1.4–2.1 s in the cloud.
   - prd.md §17 gets the measured saving in Task 2.

## Decisions taken while implementing Task 1 (2026-12-04)

1. **The admin gate is the parent-mux mount, not `callerIsAdmin`.** Every other `/api/admin/*` route takes `RequireCapability(identity.create)` in `cmd/aura/serve_webui_musr.go`, and `TestDeploymentControlRoutesRequireAnAdmin` lists them. `GET /api/admin/sidecars` joins that list. FOLLOW EXISTING PATTERNS.
2. **`NewLoop` takes no clock.** The clock served only the embed grace and hold of Task 3, which is dropped.
3. **A 5 s settle tick while a sidecar is starting, and the cockpit polls at the same pace.** With a 60 s tick alone, the line would say "avvio in corso" for up to a minute after a 6 s start, and only a reload would show "attivo". The poll runs only while a line is `starting`.
4. **One Docker call budget of 30 s per sidecar and tick.** A hung daemon cannot freeze the loop: the tick ends, and the status says `unknown`.
5. **The `.env.example` sentence sits beside `STT_BASE_URL`.** `AURA_STT_CLOUD_MODEL` is an `aura.settings` row and is not in `.env.example`.
6. **A running `start_failed` container shows its real state.** `start_failed` holds only while the container is not running: if the operator starts it by hand, the line says so.

## File structure

- `internal/dockerfind/find.go` (new) and its test: find by exact name.
- `internal/localsidecars/desired.go`, `loop.go` and `engine_docker.go` (new), with their tests.
- `internal/sandbox/usersandbox/docker_backend_lifecycle.go`: `findBox` calls `dockerfind.FindByName`.
- `cmd/aura/serve_dispatch.go`: `dockerClientFromEnv()`.
- `cmd/aura/serve_sidecars.go` (new): builds the engine and the loop, starts it, and hands the snapshot to `agui`. It is called from `serve_agui.go` beside `wireVoiceProviders`.
- `internal/agui/sidecars_api.go` (new) and its test: `SetSidecars`, the route.
- Task 3: `internal/agui/settings_embedding_route.go`, and `cmd/aura/serve_embedding_route.go` (the start-and-hold seam).
- `web/src/settings/SidecarStatus.tsx` and `sidecarsApi.ts` (new), with their tests; `ModelSettingsPanel.tsx` mounts the status.
- `compose.yaml` and `.env.example`: one comment per sidecar and switch.
- `scripts/coverage_package_policy.json`: the two new packages.
- `prd.md` §17: the measured saving, in Task 3, or in Task 2 if Task 3 is dropped.

### Task 1: STT stops while the cockpit routes it to the cloud

**Files:**
- Create:
  - `internal/dockerfind/find.go` and its test;
  - `internal/localsidecars/desired.go`, `loop.go`, `engine_docker.go` and their tests;
  - `cmd/aura/serve_sidecars.go`;
  - `internal/agui/sidecars_api.go` and its test;
  - `web/src/settings/SidecarStatus.tsx`, `sidecarsApi.ts` and their tests.
- Modify:
  - `internal/sandbox/usersandbox/docker_backend_lifecycle.go` (`findBox`);
  - `cmd/aura/serve_dispatch.go`, `cmd/aura/serve_agui.go`;
  - `web/src/settings/ModelSettingsPanel.tsx` and the settings i18n resources;
  - the `aura-stt` comment in `compose.yaml` and the `AURA_STT_CLOUD_MODEL` comment in `.env.example`;
  - `scripts/coverage_package_policy.json`.

**Interfaces:**
- Produces:
  - `dockerfind.FindByName(ctx context.Context, lister Lister, name string) (string, error)`, where `Lister` is the one-method subset of the moby client that `ContainerList` needs.
  - `localsidecars`:
    - `type Backend string` (`STT`, `TTS`, `Embed`) and `type Sidecar struct{ Name string; Backend Backend }`;
    - `func Wanted(cfg *config.Config) map[Backend]bool`;
    - `type Observed struct{ Exists, Running bool; Health string }`;
    - `type Engine interface{ Observe(ctx, name) (Observed, error); Start(ctx, name) error; Stop(ctx, name) error }`;
    - `NewDockerEngine(cli *client.Client) Engine`;
    - `type Loop`, with `NewLoop(engine Engine, wanted map[Backend]bool, sidecars []Sidecar, now func() time.Time) *Loop`, `(*Loop) Run(ctx)` and `(*Loop) Snapshot() []Status`;
    - `type Status struct{ Name string; Backend Backend; Wanted bool; State, Health string }`.
  - `agui.SidecarStatus` mirrors `Status`. `(*Server) SetSidecars(func() []SidecarStatus)` registers the snapshot, so `agui` does not import `localsidecars`.
  - `sidecarsApi.ts`: `fetchSidecars(): Promise<SidecarStatus[]>`.

- [ ] **Step 1: Measure on the lab VM, before any code.** Still to do: this session cannot reach the VM, and the operator chose to go ahead on the 2026-12-04 CPU figures ("Parti pure"). A CPU host was already measured on 2026-12-04; the verification file's first section has the figures. The VM adds its own:
  - Run `docker stats --no-stream aura-stt aura-tts aura-llama-embed`, plus `nvidia-smi --query-gpu=memory.used --format=csv` if the embed sidecar runs on the GPU there.
  - Record the VM's `docker compose version`, and whether `aura` reaches Docker through the raw socket or the proxy.
  - Record which of the three backends the VM currently routes to the cloud.
  - Write it all to the verification file, then show the operator before Step 2.
- [x] **Step 2: Write the failing tests.**
  - `TestFindByNameExactMatch` (`internal/dockerfind`, a fake lister):
    - exact name → id;
    - a prefix-only match is ignored;
    - none → `""`;
    - a lister error is returned.
  - `TestWantedTable` (`internal/localsidecars`): STT is wanted when the cloud model is empty and the local URL is set, unwanted when the cloud model is set, and unwanted when neither is set.
  - `TestLoopStopsUnwantedRunning`, `TestLoopStartsOncePerProcess` (a failing start → `start_failed`, no second call), `TestLoopMissingNeverCreates`, `TestLoopUnknownStopsNothing`, `TestLoopLeavesWantedRunningAlone`, and `TestLoopEndsWithContext` with goleak. All run over a fake engine and a fake clock.
  - `TestEngineDocker` (an `httptest` Engine API at the client's negotiated version): list by name, inspect running and health, start 204 and 304, stop 204 and 304, list empty → `Exists:false`, a connection refused → error, and an exited container whose inspect still carries `Health.Status: unhealthy` → `Running:false, Health:"none"` ("exited with stale health"). `TestEngineMissingIs404` covers inspect 404 → `Exists:false`.
  - `TestSidecarsRoute` (`internal/agui`): an admin gets the DTO, a non-admin gets 403. `TestSidecarsRouteUnwired` → 503.
  - `SidecarStatus.test.tsx`: one line per sidecar for each state in both languages. A failed fetch shows nothing and does not break the panel.
- [x] **Step 3: Run them.** They fail: no package, no route, no component.
- [x] **Step 4: Implement.**
  - **`dockerfind`:** extract `findBox`'s body; `findBox` becomes a one-line call.
  - **`localsidecars`:** the table holds only `aura-stt` in this task, as `[]Sidecar{{"aura-stt", STT}}`.
  - **The loop:**
    - It ticks at once, then every 60 s.
    - Wanted and not running → `Start`, once. `start_failed` is set on a start error, or when the container is not running at the next tick. A running container that is `unhealthy` stays `running` with that health: a first STT boot on a slow line downloads 1.6 GB past its `start_period` and becomes healthy later (spec, "Calls made here", 5).
    - Health is read only while the container runs. A stopped container keeps a stale `unhealthy` (measured 2026-12-04).
    - Unwanted and running → `Stop`.
    - An `Observe` error → `unknown`, and nothing else is done that tick.
    - `state` is `starting` while running with health `starting`.
  - **The engine:** `Observe` calls `dockerfind.FindByName`, then `ContainerInspect`. `Start` and `Stop` use `ContainerStart` and `ContainerStop(ctx, id, client.ContainerStopOptions{})`. A 304 is success.
  - **`serve_sidecars.go`:** returns early unless `AURA_IN_CONTAINER=1`. It builds the engine from `dockerClientFromEnv()`, passes `localsidecars.Wanted(cfg)`, starts `Run` with serve's root context where serve starts its other background loops, and calls `aguiServer.SetSidecars`.
  - **The web:** `SidecarStatus` fetches on mount and re-fetches when the panel's restart control finishes. It renders "STT: cloud — container locale spento", "STT: locale — attivo", "… — avvio in corso", "… — non partito (riavvia Aura per riprovare)", "… — container assente" and "… — stato sconosciuto".
  - **The comments:** on `aura-stt` in `compose.yaml`, "aura stops this container while the cockpit routes STT to the cloud (internal/localsidecars)"; and the same next to `AURA_STT_CLOUD_MODEL` in `.env.example`.
  - **The policy:** add `internal/dockerfind` and `internal/localsidecars` as `{"mode": "target"}`.
- [x] **Step 5: Run.**
  - `go test -race -count=1 -run 'TestFindByName' ./internal/dockerfind/`
  - `go test -race -count=1 ./internal/localsidecars/`
  - `go test -race -count=1 -run 'TestSidecarsRoute' ./internal/agui/`
  - `usersandbox`'s own unit tests that reach `findBox`.
  - `npx vitest run src/settings/__tests__/SidecarStatus.test.tsx`, then typecheck and oxlint on the touched files.
  - The coverage measure for the two new packages.
- [x] **Step 6: Commit**, with the title `feat(sidecars): aura-stt stops while the cockpit routes STT to the cloud`.
- [ ] **Step 7: Live.** A local run in the cloud dev container passed on 2026-12-04 (verification file, "Task 1, live in the cloud dev container"); the VM run below is still to do.
  - In the cockpit, set `AURA_STT_CLOUD_MODEL` and press restart.
  - Within 60 s `aura-stt` is `exited`, and the cockpit line says "cloud — container locale spento".
  - A Telegram voice note is transcribed while `aura-stt` is `exited`, which proves the cloud route.
  - `docker stats` for `aura-stt` disappears from the running set; record the RAM freed against Step 1.
  - Run `docker compose up -d`, the command the updater and the host's boot (`deploy/aura.service`) both run: `aura-stt` starts, and within 60 s it is `exited` again (Review Focus 3).
  - Back to local: empty the setting and restart. The line shows "avvio in corso", then "attivo", and a voice note is transcribed locally.
  - Verification file, then stop and evaluate with the operator.

### Task 2: TTS follows the same switch

**Files:**
- `internal/localsidecars/desired.go` (the TTS row and the `aura-tts` entry) and its test;
- `SidecarStatus` i18n for TTS;
- the `aura-tts` comment in `compose.yaml` and the `AURA_TTS_MODEL` comment in `.env.example`.

**Interfaces:**
- Consumes: everything from Task 1. Nothing new is produced.

- [x] **Step 1: Write the failing tests.**
  - `TestWantedTable` gains the TTS rows: wanted when `AURA_TTS_MODEL` is empty and `TTS_BASE_URL` is set.
  - `TestDefaultSidecars` lists `aura-stt` and `aura-tts`.
  - `SidecarStatus.test.tsx` covers the TTS lines.
- [x] **Step 2: Run** → fail.
- [x] **Step 3: Implement.** One table row, one entry and the i18n keys. No loop change.
- [x] **Step 4: Run** the package tests, the component test, typecheck and oxlint.
- [x] **Step 5: Commit**, with the title `feat(sidecars): aura-tts stops while the cockpit routes TTS to the cloud`.
- [ ] **Step 6: Live.**
  - TTS to the cloud from the cockpit, then restart: `aura-tts` is `exited` within 60 s.
  - A spoken reply on Telegram and one on the web voice route come through the cloud.
  - Record `docker stats`.
  - Back to local: the line shows "avvio in corso", then "attivo", and a local spoken reply comes through.
  - prd.md §17 gets the measured saving of STT and TTS (the 2026-12-04 host and the VM), dated, with what it does not prove, and the final whole-branch review runs here (Task 3 is dropped).
  - Verification file, then stop.
  - **Run locally on 2026-12-04, in the cloud dev container; the VM run is still to do.**
    - **Passed:**
      - the stop;
      - `docker stats`;
      - the switch back, with a local spoken reply;
      - prd.md §17, with this host's figures.
    - **Not done:**
      - a cloud spoken reply: no OpenRouter key, and the route answered 401 from OpenRouter;
      - Telegram;
      - the VM's figures.
    - See the verification file.

### Task 3: The embedding sidecar, with the grace and the preview hold

**Dropped** (operator, 2026-12-04). On 2026-12-04 the CPU host measured about 0.4 GiB for this sidecar, against a per-turn embedding of 15–17 ms locally and 1.4–2.1 s in the cloud. The task stays here as the design, in case the operator reverses the decision.

**Files:**
- `internal/localsidecars/desired.go` and `loop.go` (the embed row, the grace, `Hold`, `StartAndWait`), with their tests;
- `internal/agui/settings_embedding_route.go` and its test;
- `cmd/aura/serve_embedding_route.go` and `cmd/aura/serve_sidecars.go` (the seam);
- `web/src/settings/EmbeddingRoutePreview.tsx` (the new refusal) and the i18n;
- the `aura-llama-embed` comment in `compose.yaml` and `.env.example`;
- `prd.md` §17.

**Interfaces:**
- Consumes: the `Loop`, from Task 1.
- Produces:
  - `(*Loop) Hold(name string, until time.Time)`;
  - `(*Loop) StartAndWait(ctx context.Context, name string, timeout time.Duration) error`, which starts the container and polls `Observe` until health is `healthy`, the timeout passes, or `ctx` ends;
  - in `agui`, an `EmbeddingRoutes` method or a `SetLocalEmbedStarter(func(ctx) error)` seam, whichever the existing `embeddingRoutes` adapter in `serve_embedding_route.go` makes simpler. The builder reads that adapter first.

- [ ] **Step 1: Decide with the operator where the route switch runs.**
  - Moving the lab VM's embedding route to the cloud re-embeds the operator's corpus. The preview shows the cost, and that space then becomes the VM's.
  - **The alternative:** a disposable stack through `Skill("aura-model-in-the-loop")` for the route switch, and the lab VM only for `docker stats`.
  - Record the choice in the verification file.
- [ ] **Step 2: Write the failing tests.**
  - `TestWantedTable` gains the embed rows, through `config.EmbedRouteKind`.
  - `TestLoopEmbedGraceAndHold` (Review Focus 4, fake clock):
    - not stopped at 0, 60 or 179 s after boot;
    - stopped at the first tick after 180 s;
    - with a hold until T+15 min, not stopped before T and stopped at the first tick after it.
  - `TestStartAndWait`:
    - healthy within the timeout → nil;
    - still `starting` at the timeout → `ErrStillStarting`;
    - `ctx` cancelled → `ctx.Err()`.
  - `TestEmbeddingPreviewStartsLocalSidecar` (`internal/agui`):
    - a local route over a stopped sidecar calls the starter before the probe;
    - `ErrStillStarting` → the refusal `sidecar_starting`, with no probe;
    - a cloud route never calls the starter.
  - `EmbeddingRoutePreview.test.tsx` renders the `sidecar_starting` refusal in both languages.
- [ ] **Step 3: Run** → fail.
- [ ] **Step 4: Implement.**
  - The embed row and the `aura-llama-embed` entry.
  - The loop skips stopping `aura-llama-embed` while `now < boot+180s` or while a hold is open.
  - **The preview starter**, for a local route only:
    - it calls `StartAndWait(ctx, "aura-llama-embed", 300*time.Second)`, the sidecar's `start_period`;
    - it calls `Hold(…, now+15min)` when it started the container;
    - then the existing probe runs.
  - The request context bounds the wait, and the cockpit's preview call must allow it: read `embeddingSpaceApi.ts`'s timeout and raise it for this call if it is shorter than 300 s.
- [ ] **Step 5: Run** the package and `agui` tests, the component test, typecheck and oxlint.
- [ ] **Step 6: Commit**, with the title `feat(sidecars): aura-llama-embed stops while the embedding route is in the cloud`.
- [ ] **Step 7: Live**, where Step 1 decided.
  - Route to the cloud through the preview and the apply. `aura` restarts.
  - `aura-llama-embed` keeps running for 180 s, then is `exited`.
  - `arcadedb-mcp` and `aura-ingest` logs show no call to `aura-llama-embed` after the stop.
  - A memory is recalled through the cloud route, and `docker stats` and VRAM are recorded.
  - **The preview of the local route with the sidecar stopped:**
    - the line shows "avvio in corso";
    - the preview answers with the space once the sidecar is healthy;
    - without an apply, the sidecar is stopped at the first tick after the 15-minute hold.
  - With the apply, `aura` restarts on the local route, and the sidecar stays up.
  - Then prd.md §17 gets the measured saving of all three sidecars, dated, with what it does not prove.
  - Run the final whole-branch review, then stop.

### Task 4: Follow-ups from the final review (operator, 2026-12-04: "Sistema i bachi trovati")

**Minor 2 is withdrawn by measurement.** The review read "`aura-tts` has no volume, so a fresh
container fetches from Hugging Face", and the verification file blamed the 90 s first start of
Task 2's scene 0 on that.

- **Why the premise is false.** The Kokoro model is in the image (335 MB under
  `/app/api/src/models/v1_0`). `download_model.py` only checks that the file is there and asks
  the Hub for two configs, with a 3 s timeout each.
- **Measured 2026-12-04.** Three fresh `aura-tts` containers turned healthy in 15.4, 15.4 and
  16.6 s:
  - a plain fresh start;
  - a fresh start after `drop_caches`;
  - a fresh start beside a cold start of Postgres, ArcadeDB and the embedder.
- **The 90 s did not come back.** Its cause is not known.

No volume is added. The record is corrected in the spec, prd.md §17 and the verification file.

**Minor 6 is fixed: a sidecar runs while the saved settings route to it, too.**
- **The regression.** `aura-media-index` reads `AURA_STT_CLOUD_MODEL` from `aura.settings` on
  each run, while the daemon reads it at boot. Between saving STT back to local and the
  restart, the loop kept `aura-stt` stopped. Ingest's transcriptions failed and the file was
  retried every cycle with no row.
- **Before this design** `aura-stt` always ran, so that window did not exist.
- **The rule.** Wanted = the boot route OR the saved route.
  - **The saved route:** the pre-settings baseline config with the stored speech rows applied,
    which is what a fresh process reads. It is re-read from `aura.settings` at every tick.
  - **An unreadable table** falls back to the boot route; `aura-media-index` cannot read it
    either.
  - **A change of wanted** clears the once-per-process start, so a route switched back and
    forth without a restart can start again.
  - **TTS** follows the same rule. Nothing reads its saved row before the restart, so it only
    starts earlier, and Aura finds it warm when it restarts.

**Files:**
- `internal/localsidecars/loop.go`: `wanted` becomes a per-tick function; the start is reset on a
  change of wanted.
- `cmd/aura/serve_sidecars.go`: the wanted function over the boot config, the baseline and the
  settings store.
- `cmd/aura/chat_boot.go`: keeps the pre-settings baseline.
- Their tests.

- [x] **Step 1: Write the failing tests.**
  - A loop whose wanted changes between ticks starts the container once per change.
  - The wanted function is the union, falls back to the boot route on a read error, and applies
    a deleted row as the baseline.
- [x] **Step 2: Implement**, then run the package tests and the `cmd/aura` sidecar tests.
- [x] **Step 3: Commit.**
- [x] **Step 4: Live.**
  - STT in the cloud at boot.
  - Save STT local in the cockpit without restarting: `aura-stt` starts within one tick.
  - `aura-media-index` transcribes a note before any restart.
  - Save it back to the cloud: the container stops at the next tick.
  - Verification file, then stop.
  - **Done 2026-12-04.** `aura-stt` started 22 s after the save, the note was transcribed at 48 s,
    and the save back to the cloud stopped it 41 s later (verification file, "Task 4").
