# Sidecar and image update tracking. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every pinned third-party image, the whatsapp-mcp fork, the box's Python packages and its uv binary either get Dependabot PRs that land green, or turn the weekly security scan red until someone reviews them.

**Architecture:**
- **Dependabot's `docker-compose` entry** goes from an allow-list of one image to "everything except" an ignore list.
- **Re-pinning.** Pins the parser cannot move are re-pinned to a form it can: SearXNG as `latest@sha256`, Postgres as `18.N-alpine@sha256`, uv as a `FROM … AS uv` stage, and the box's pip packages as a `requirements.txt`.
- **Shape tests.** Tests that hard-code a tag become shape or lockstep checks, so a bump PR goes red only when it is really wrong.
- **What Dependabot cannot parse** (llama.cpp releases, the forks' upstream commits) becomes one more job of `.github/workflows/security-scan.yml`. A red scheduled run of that workflow already opens or updates the `security-scan` issue (`scripts/security_scan/report.sh`).

**Tech Stack:** Dependabot (`.github/dependabot.yml` v2), GitHub Actions, bash + `gh`, Go 1.27.4 tests in `cmd/aura`, PowerShell 7 (`scripts/verify-observability*.ps1`).

**Spec:** [docs/superpowers/specs/2026-11-30-sidecar-update-tracking-design.md](../specs/2026-11-30-sidecar-update-tracking-design.md). On 2026-11-30 the operator accepted the spec's recommended answers (§Operator rulings), including the mid-plan pushes in Tasks 1 and 2. Enabling Dependabot in the two forks is the operator's own switch and has no task here.

## Global Constraints

**Git**
- Stay on `master`, with one atomic commit per task, staged by pathspec only. A peer session commits in this tree.
- From WSL, commit with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -m "<msg>" -- <paths>`. Never amend, never `--no-verify`.
- Push with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks push origin master`. Save the log to a file.

**Payload and manifest**
- Any byte change to `compose.yaml`, `compose.cpu.yaml` or `compose.vulkan.yaml` needs `make payload-manifest` in the same task.
- `make payload-manifest` refuses uncommitted bytes. So commit the payload first, then the manifest, in a second commit of the same task.
- `docker/aura-sandbox/**` is not payload (0 lines in `scripts/payload_manifest.txt`).

**Pins**
- Digests and versions are resolved at landing (`docker buildx imagetools inspect <ref>` in WSL), never copied from this plan or the spec.
- A re-pin of a third-party image keeps its image: the new reference's digest equals the old one's.
- A re-pin of the WhatsApp fork keeps its source: both images carry the same `org.opencontainers.image.revision` label. Its two tags are separate builds with different digests.

**Commands**
- `GO <cmd>` = `wsl -e bash -lc 'export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH; cd /mnt/d/Aura && <cmd>'`.
- Per task, run only that task's tests (`go test -race -count=1 -run '<names>' ./cmd/aura/`), then commit and read the pre-commit hook. No repo-wide sweep per task.
- The tests in `image_pin_artifacts_test.go` have no "Artifact" in their names, so run them by name.

**Pushes**
- Tasks 1 and 2 each end with a push. Dependabot reads only the default branch, so the live measurement the efficiency rule asks for cannot happen before it.
- Before a push mid-plan, `git log origin/master..HEAD --format='%h %s'` must list only this plan's commits, or a peer's that the peer has finished. Otherwise wait for the peer.
- The other tasks push once, at Task 6.

**Execution rules** (operator's rule, 2026-11-30)
- **Reviews.** One review per task. A fix round opens only for Critical, Important or spec ❌. Minors go to the ledger and are fixed in Task 6.
- **Adversarial self-test before commit:**
  - fail closed: a `gh` call that fails is an error row, never "unchanged";
  - boundary inputs: an empty TSV, a row with 4 columns, an upstream with no releases;
  - a scheduled run repeated in one week comments on the open issue, and never opens a second one. `report.sh` already does this, so keep it.
- **E2E cards:** none. This plan raises no approval card.

## Review Focus

1. **A Dependabot PR that only moves compose.yaml for garage or whatsapp-mcp.** Expected: a lockstep test fails, and its message names the other file to move in the same PR. → Tasks 2 and 3.
2. **A SearXNG or Postgres pin hand-edited back to a date-hash or `alpine3.NN` tag.** Expected: `TestComposePinsDependabotCanMove` fails. → Task 2.
3. **An edge appliance whose `.env` still says `AURA_WHATSAPP_MCP_IMAGE=…:latest` after the update.** Expected: the timer deletes the key (`RETIRED_ENV_KEYS`), and compose's pin wins. → Task 3.
4. **`gh` rate-limited, or a watched repo renamed, during the scan.** Expected: an error row and a red job, which opens or comments on the `security-scan` issue. It never reads as "nothing moved". → Task 5, case "lookup fails".
5. **The pip entry's run title changes** once Task 4 adds a directory, so `dependabot_fresh.sh` expects a title with no run yet. Expected: the run that the config commit triggers carries the new title. Task 6 dispatches the scan after the push to prove it.

## Decisions taken while writing this plan

1. **No `allow`, explicit `ignore`.** The allow-list was the root cause. Ignored:
   - the repo-built images (`aura`, `aura-caddy`, `aura-cloudflared`, `aura-arcadedb-mcp`, `aura-ingest`), which Dependabot would look up on Docker Hub;
   - `ggml-org/llama.cpp` (no comparable form, watched by Task 5);
   - `chetto1983/aura-pim-mcp` (a sha is not a version);
   - `postgres` majors only: a major needs `pg_upgrade` of the volume.
2. **Individual PRs, no compose group.** Each sidecar carries its own risk, and one red bump in a group blocks the rest. `open-pull-requests-limit: 10`.
3. **Schedule `weekly`, `day: monday`** for compose, the same as every other entry. SearXNG's `latest` moves several times a day, so `daily` would open a PR a day.
   - **Lag:** the worst case is about 10 days on Docker Hub (3-day default cooldown + 7) and 7 on GHCR. The 2026-11-30 compose run logged "No verified registry publication date source for ghcr.io; skipping cooldown".
   - **Readiness check:** `dependabot_fresh.sh` wants a run every eight days, and a weekly run meets it.
4. **No `cooldown` key.**
   - **Ingest pip:** the default delayed cocoindex 1.3.0 and 1.3.1 (run 46347019211); Monday's run proposes them. That ingest pin is deliberate.
5. **Garage: compose only, plus a lockstep test.** The `docker` entry keeps `dxflrs/garage` ignored. `multi-ecosystem-groups` would pull the whole `docker` entry into the group, because entries of one ecosystem cannot share a directory.
6. **SearXNG `latest@sha256:<digest>`.** It lands in Task 1, so the first run measures it. A digest-refresh PR names no date, but it opens. The date tag opens nothing 10 times in 16 (spec Q2).
7. **whatsapp-mcp follows the PIM pin commit 1dced6f3c.**
   - Compose reads `AURA_WHATSAPP_MCP_DEV_IMAGE`, and `AURA_WHATSAPP_MCP_IMAGE` joins `RETIRED_ENV_KEYS`.
   - `pull_policy` defaults to `missing`.
   - The pin is the fork's release tag `0.3.0@sha256`, so Dependabot proposes the next release.
   - On 2026-11-30, `latest` and `0.3.0` were different digests of the same revision, `0ad30d0ef`, read anonymously from GHCR.
   - The updater's sidecar code (`SIDECARS`, `runs_superseded_image`) is generic, so it stays: caddy, cloudflared and ingest still ride moving tags.
   - `publish_images.sh` keeps `FORK_MOVING_TAGS` for the GitLab bridge.
8. **Upstreams go in the weekly security scan, not in a new workflow.**
   - **Mechanism:** `security-scan.yml` already turns a scheduled run red on "findings to act on", and `report.sh` opens or comments on the one `security-scan` issue (prd.md §18). An unreviewed upstream is such a finding.
   - **Acknowledging:** bump the row's `reviewed` value in `.github/upstream-watch.tsv` in a commit, as `.trivyignore.yaml` accepts a CVE.
   - **Hermes:** this follows `catalog-dead-repos.yml`'s shape, one weekly reviewable artifact.
9. **The tools outside Dependabot** get a manual checklist in `docs/dependency-updates.md`, read at each release cut: npm, pnpm, parcel, agent-browser, landrun, NodeSource, golangci-lint, sqlc, govulncheck and the Go directive. A placeholder manifest that only feeds Dependabot would be a second, unused source of each pin.

## File structure

| File | Change | Task |
|---|---|---|
| `.github/dependabot.yml` | compose entry widened; pip gains `/docker/aura-sandbox` | 1, 4 |
| `compose.yaml`, `searxng/settings.yml` | searxng and postgres re-pinned | 1 |
| `compose.yaml` | whatsapp pinned | 3 |
| `cmd/aura/container_artifacts_test.go` | literals → shape; whatsapp and uv contract | 2, 3, 4 |
| `cmd/aura/image_pin_artifacts_test.go` | `TestComposePinsDependabotCanMove`, `TestGarageBootstrapCLIMatchesTheServerPin`, `TestTheWhatsAppImageIsPinnedEverywhere` | 2, 3 |
| `scripts/verify-observability.ps1`, `.Tests.ps1` | prefixes → shape | 2 |
| `deploy/aura-image-update.sh`, `.service`, `scripts/install_env.sh`, `.env.example`, `.github/workflows/ci.yml`, `scripts/mcp_live_integration.sh` | whatsapp pin | 3 |
| `docker/aura/Dockerfile`, `docker/aura-sandbox/Dockerfile`, `docker/aura-sandbox/requirements.txt` (new) | uv stage, pip pins | 4 |
| `.github/upstream-watch.tsv`, `scripts/security_scan/upstreams.sh`, `scripts/security_scan/upstreams_test.sh` (new), `.github/workflows/security-scan.yml` | upstream job | 5 |
| `docs/dependency-updates.md` (new), `CHANGELOG.md`, `prd.md` §18, `docs/superpowers/verification/2026-12-NN-sidecar-update-tracking.md` | docs | 6 |

## Tasks

### Task 1: Widen Dependabot's compose entry, re-pin SearXNG and Postgres, and measure the first run

**Files:**
- Modify: `.github/dependabot.yml` (the `docker-compose` entry and its comment);
- Modify: `compose.yaml` (searxng ~1184, postgres ~559, their comments), `searxng/settings.yml:10`;
- Regenerate: `scripts/payload_manifest.txt`.

**What breaks if wrong:**
- **An ignore name that does not match:** an ignored image opens PRs. That costs noise.
- **A re-pin that changes the image:** a silent SearXNG or Postgres upgrade on every appliance.
- **A dropped whisper entry:** STT goes stale again.

- [ ] **Step 1: Rewrite the entry.** Keep `directory: "/"` and the `build(deps)` prefix. Delete `allow`. Set:
  - `schedule: {interval: weekly, day: monday}`;
  - `open-pull-requests-limit: 10`;
  - `ignore` = `aura`, `aura-caddy`, `aura-cloudflared`, `aura-arcadedb-mcp`, `aura-ingest`, `ggml-org/llama.cpp`, `chetto1983/aura-pim-mcp`, each as a bare `dependency-name`;
  - `{dependency-name: postgres, update-types: ["version-update:semver-major"]}`.
  - Garage is **not** ignored here.
  - **The comment** says why each ignore exists, and that llama.cpp and the PIM are watched by the security scan's upstream job. It also cites dependabot-core `docker/lib/dependabot/docker/tag.rb` at `198c21e0d` for the parser limits.
- [ ] **Step 2: Re-pin.**
  - **Digests:** resolve the digests of `ghcr.io/searxng/searxng:2026.11.29-254cb8159`, `postgres:18.6-alpine3.24` and `postgres:18.6-alpine`. **Stop and ask** if the two Postgres digests differ.
  - **SearXNG:** write `ghcr.io/searxng/searxng:latest@sha256:<digest of 2026.11.29-254cb8159>`. Compose runs the same image, and Dependabot proposes `latest`'s current digest.
  - **Postgres:** write `postgres:18.6-alpine@sha256:<digest>`.
  - **Comments:** update the settings.yml comment and the compose comments.
  - **Pin test:** `GO 'go test -race -count=1 -run TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem ./cmd/aura/'` → PASS.
- [ ] **Step 3: Commit, then the manifest commit.** Subject: `build(deps): let Dependabot watch every third-party compose image`. The body names the SearXNG month and the parser limits.
- [ ] **Step 4: Push**, after the peer check in Global Constraints.
- [ ] **Step 5: Read the triggered run.**
  - **Trigger:** the configure-version-updates doc says a checked-in file starts a check.
    - **Fallback** if no `docker_compose in /.` run appears within an hour: ask the operator to press "Check for updates" (Insights → Dependency graph → Dependabot), or read Monday's run.
  - **Find it:** `gh run list --event dynamic --limit 10`.
  - **Read it:** `gh run view <id> --log | sed 's/.*INFO <job_[0-9]*> //' | grep -E "Checking if|Latest version is|Updating .* from|No verified registry publication date|cooldown|rror"`. These phrases are verified on run 46346981157.
  - **Expected:**
    - a `Checking if` line for every third-party image except the ignored ones;
    - `Latest version is` for arcadedb, postgres, garage, kokoro, docker-socket-proxy, prometheus, tempo, grafana and whisper;
    - a digest update for searxng;
    - no line for llama.cpp or the PIM.
  - **No config error** appears in the run, and the Dependabot tab shows none either. There is no local validator.
- [ ] **Step 6: Record the measurement.** Start `docs/superpowers/verification/2026-12-NN-sidecar-update-tracking.md` with:
  - the run id, and per image what the log said;
  - the PR numbers opened, which are expected red until Task 2;
  - what it does not prove: a PR's CI; a later weekly run.
  - **If the log contradicts the spec's Q2**, the measurement wins: fix the spec in this task, before Task 2.

### Task 2: Make the widened PRs land green

**Files:**
- Modify: `cmd/aura/container_artifacts_test.go` (lines 26, 116, 151), `cmd/aura/image_pin_artifacts_test.go`;
- Modify: `scripts/verify-observability.ps1:315-317`, `scripts/verify-observability.Tests.ps1:197`.

**What breaks if wrong:** a lockstep test that is too loose lets the garage CLI and server drift, and Garage refuses mismatched RPC (`docker/aura/Dockerfile:41`).

**Justification** (for the never-modify-tests rule): the literals duplicate the pin, so every correct bump fails them. The contract they protect is "pinned" and "CLI = server", which the new assertions keep.

- [ ] **Step 1: Write the new tests** in `image_pin_artifacts_test.go`.
  - `TestComposePinsDependabotCanMove`:
    - the searxng `image:` default matches `^ghcr\.io/searxng/searxng:latest@sha256:[0-9a-f]{64}$`;
    - the postgres one matches `^postgres:\d+\.\d+-alpine@sha256:[0-9a-f]{64}$`;
    - each message names spec Q2.
  - `TestGarageBootstrapCLIMatchesTheServerPin`:
    - the tag in `docker/aura/Dockerfile`'s `FROM dxflrs/garage:(\S+) AS garagebin` equals the tag in compose's `${AURA_GARAGE_IMAGE:-dxflrs/garage:(\S+)}`;
    - both are non-empty;
    - the message reads `garage server is %s in compose.yaml but the bootstrap CLI is %s in docker/aura/Dockerfile: move both in this PR`.
- [ ] **Step 2: Watch them fail.** Run `GO 'go test -race -count=1 -run "TestComposePinsDependabotCanMove|TestGarageBootstrapCLIMatchesTheServerPin" ./cmd/aura/'`. Both pass against Task 1's pins.
  - **Revert by hand:** revert the searxng line once (the one revert CLAUDE.md allows) and see `TestComposePinsDependabotCanMove` fail. Do the same with a garage tag for the lockstep test.
  - Restore both.
- [ ] **Step 3: Literals to shape.**
  - `container_artifacts_test.go:26` → `"FROM dxflrs/garage:"` plus `" AS garagebin"`.
  - `:116` → `"image: ${AURA_GARAGE_IMAGE:-dxflrs/garage:"`.
  - `:151` → a regexp `image: arcadedata/arcadedb:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}`.
  - **verify-observability.ps1:** each `Prefix` becomes a `Pattern`: `^prom/prometheus:v\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$`, `^grafana/tempo:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$` and `^grafana/grafana:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$`. Make `.Tests.ps1:197` match it.
- [ ] **Step 4: Run the tests.**
  - `GO 'go test -race -count=1 -run "TestComposePinsDependabotCanMove|TestGarageBootstrapCLIMatchesTheServerPin|TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem|TestProductionContainerArtifactsMatchFatImageContract" ./cmd/aura/'` → PASS.
  - On the host (pwsh is allowed there), `pwsh -NoProfile -File scripts/verify-observability.Tests.ps1` and `pwsh -NoProfile -File scripts/verify-observability.ps1 -StaticOnly` → PASS.
- [ ] **Step 5: Commit**, with the justification in the body.
- [ ] **Step 6: Push**, after the peer check, then check that CI is green on the SHA.
  - **Rebase:** Dependabot rebases the Task 1 PRs (`@dependabot rebase` if one does not).
  - **Garage:** a garage PR stays red on the lockstep test. Move `docker/aura/Dockerfile:43` in that PR.
  - **Record:** each PR's CI result goes in the verification file. **Merge nothing** without the operator.

### Task 3: Pin whatsapp-mcp like the PIM

**Files:**
- Modify: `compose.yaml` (whatsapp service ~1101-1110, its comment);
- Modify: `cmd/aura/container_artifacts_test.go:95-99`, `cmd/aura/image_pin_artifacts_test.go`;
- Modify: `deploy/aura-image-update.sh:43`, `deploy/aura-image-update.service:16`, `scripts/install_env.sh:270-275`, `.env.example`, `.github/workflows/ci.yml:1496,2256`, `scripts/mcp_live_integration.sh:80`;
- Regenerate: the manifest.

**What breaks if wrong:**
- **A `.env` key that outranks the pin:** edge appliances keep `:latest`.
- **An unpullable reference:** the WhatsApp channel dies on the next update.
- **`always` kept:** a re-pull on every tick.

- [ ] **Step 1: Write the failing test** `TestTheWhatsAppImageIsPinnedEverywhere`. It is shaped like `TestThePIMImageIsPinnedEverywhere`:
  - the compose default matches `^ghcr\.io/chetto1983/whatsapp-mcp:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$`;
  - every `ghcr.io/chetto1983/whatsapp-mcp[:@]…` in `ci.yml` and `scripts/mcp_live_integration.sh` equals it. The message reads `move %s to the compose pin %s in this PR`, because a Dependabot bump of compose alone goes red here by design, like garage;
  - none contains `whatsapp-mcp:latest` or `whatsapp-mcp:sidecar`;
  - `install_env.sh` has no `AURA_WHATSAPP_MCP_IMAGE`.
- [ ] **Step 2: Run it.** `GO 'go test -race -count=1 -run TestTheWhatsAppImageIsPinnedEverywhere ./cmd/aura/'` → FAIL on the compose default.
- [ ] **Step 3: Resolve the pin.**
  - Read the `org.opencontainers.image.revision` label of `ghcr.io/chetto1983/whatsapp-mcp:latest` and of the newest semver tag. Use `docker buildx imagetools inspect --format '{{json .Image}}'`, or the anonymous registry API.
  - **Same revision:** pin `<semver>@sha256:<index digest>`.
  - **Different:** stop and ask. A fork release would be needed first.
- [ ] **Step 4: Implement, copying 1dced6f3c's file list.**
  - **Compose:** `image: ${AURA_WHATSAPP_MCP_DEV_IMAGE:-<pin>}` and `pull_policy: ${AURA_WHATSAPP_MCP_PULL_POLICY:-missing}`. The comment says why the moving tag left: the PIM incident of 2026-11-23, and spec Q3.
  - **Retired key:** `AURA_WHATSAPP_MCP_IMAGE` is appended to `RETIRED_ENV_KEYS`.
  - **Installer and service:** the `ensure_env_default AURA_WHATSAPP_MCP_IMAGE` line and the `.service` comment line are deleted. The comment above `ensure_edge_channel_env` changes to "the PIM and WhatsApp ride their compose pins".
  - **`.env.example`** documents `AURA_WHATSAPP_MCP_DEV_IMAGE` like `AURA_PIM_MCP_DEV_IMAGE`.
  - **ci.yml and the live script** name the pin.
  - **`container_artifacts_test.go`:** the moving-tag contract becomes the dev-image prefix plus `pull_policy: ${AURA_WHATSAPP_MCP_PULL_POLICY:-missing}`.
- [ ] **Step 5: Run the tests.**
  - `GO 'go test -race -count=1 -run "TestTheWhatsAppImageIsPinnedEverywhere|TestRetiredEnvKeysStayRetired|TestProductionContainerArtifactsMatchFatImageContract|TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem" ./cmd/aura/'` → PASS.
  - `GO 'bash scripts/install_lib_test.sh && bash scripts/aura_image_update_test.sh && bash scripts/aura_update_consent_test.sh'` → PASS. The consent test's `ghcr.io/example/whatsapp-mcp:latest` is a fixture for the generic code, so it stays.
- [ ] **Step 6: Commit, then the manifest commit.**

### Task 4: uv as a FROM stage, and the box's pip packages in a file Dependabot reads

**Files:**
- Modify: `docker/aura/Dockerfile:146`, `docker/aura-sandbox/Dockerfile` (header 14-20, line 110, lines 136-147);
- Create: `docker/aura-sandbox/requirements.txt`;
- Modify: `.github/dependabot.yml` (pip `directories`), `cmd/aura/container_artifacts_test.go:28,31`.

**What breaks if wrong:**
- **A different uv:** shell parity breaks.
- **A pip resolution change:** spreadsheet work in the box fails (`sandbox_image_contract_test.sh:143`).

- [ ] **Step 1: Read the installed versions.** In the current box image, run `docker run --rm --entrypoint python3 <current aura-sandbox image> -m pip list --format=freeze | grep -iE '^(openpyxl|pandas|defusedxml|playwright)=='`. These are the pins: no guessed versions.
- [ ] **Step 2: Change the test first.**
  - `container_artifacts_test.go:28,31` assert `FROM ghcr.io/astral-sh/uv:` … `AS uv` and `COPY --from=uv /uv /uvx /usr/local/bin/` for both Dockerfiles, not the literal `0.11.32`.
  - Run `GO 'go test -race -count=1 -run TestProductionContainerArtifactsMatchFatImageContract ./cmd/aura/'` → FAIL.
- [ ] **Step 3: Implement.**
  - **uv stage:** both Dockerfiles get `FROM ghcr.io/astral-sh/uv:<tag>@sha256:<digest> AS uv`. The tag's re-resolved digest must equal the box's current `df4cae8f…`. Each `COPY --from=` reads `uv`.
  - **Requirements file:** holds `playwright==`, `openpyxl==`, `pandas==` and `defusedxml==` with Step 1's versions, under a header comment like ingest's.
  - **Box Dockerfile:**
    - `COPY docker/aura-sandbox/requirements.txt /tmp/requirements.txt` goes before the playwright RUN.
    - That RUN becomes `python3 -m pip install --no-cache-dir -r /tmp/requirements.txt && python3 -m playwright install --with-deps chromium …`. `ENV PIP_BREAK_SYSTEM_PACKAGES=1`, set just above, covers PEP 668 for the whole file.
    - The data-stack RUN keeps only its `__pycache__` cleanup.
    - Delete the "Dependabot does not parse" header paragraph.
  - **Dependabot:** the pip entry takes `directories: ["/docker/aura-ingest", "/docker/aura-sandbox"]`. Its group stays.
- [ ] **Step 4: Run the tests.**
  - The Go test → PASS.
  - `GO 'docker build -f docker/aura-sandbox/Dockerfile -t aura-sandbox:uvstage .'`.
  - `GO 'AURA_SANDBOX_IMAGE=aura-sandbox:uvstage bash scripts/sandbox_image_contract_test.sh'` → PASS.
  - `GO 'docker run --rm --entrypoint uv aura-sandbox:uvstage --version'` → the pinned uv version.
- [ ] **Step 5: Commit.**

### Task 5: Upstreams in the weekly security scan

**Files:**
- Create: `.github/upstream-watch.tsv`, `scripts/security_scan/upstreams.sh`, `scripts/security_scan/upstreams_test.sh`;
- Modify: `.github/workflows/security-scan.yml` (one job, and the report job's `needs`), `scripts/security_scan/report.sh` only if its body text must name the new job.

**What breaks if wrong:** a lookup failure read as "unchanged" tells the operator nothing moved when the check did not run. That is the failure this plan exists to end.

**Interfaces:**
- **TSV columns, tab-separated, `#` comments:** `name repo kind ref reviewed`.
  - `kind` ∈ `commit|release`.
  - `ref` = the branch for `commit`, and `-` for `release`.
  - `reviewed` = a full sha or a release tag.
- **Rows:**
  - `pim-upstream MarimerLLC/adjutant commit main <full sha of 3b2762b>`. That is the last upstream commit already reviewed. Upstream's head, `3f641b803` (2026-11-26), is unreviewed and must show up.
  - `whatsapp-upstream lharries/whatsapp-mcp commit main <its head, unmoved since 2025-07-13>`.
  - `whatsmeow tulir/whatsmeow commit main <the sha the fork's go.mod pins, b2b1e71d45e2…>`.
  - `llama.cpp ggml-org/llama.cpp release - v0.8.0`. That is the release b11960 sits on. `releases/latest` answered `v1.1.0` (2026-11-26) on 2026-11-30: the `bNNNN` builds are prereleases, which that endpoint skips.
- **`upstreams.sh <tsv>`** prints a Markdown table on stdout. It writes one line per moved row, `| name | reviewed | now | https://github.com/<repo>/compare/<reviewed>...<now> |`, and one per failed row, `| name | ERROR | <first stderr line> | |`.
  - **Exit codes:** 0 when no row moved or failed, 1 otherwise. A red job is how this workflow reports.
  - **Lookups:** `gh api repos/<repo>/commits/<ref> --jq .sha` and `gh api repos/<repo>/releases/latest --jq .tag_name`.

- [ ] **Step 1: Write `upstreams_test.sh`.** It puts a stub `gh` on PATH, as `scripts/security_scan/dependabot_fresh_test.sh` and `mirror_whisper_server_test.sh` stub theirs, and asserts these cases:
  - **unchanged:** no output, exit 0;
  - **moved commit:** a compare URL with both shas, exit 1;
  - **moved release:** `v0.8.0...v1.1.0`, exit 1;
  - **lookup fails:** an `ERROR` row, exit 1;
  - **empty TSV** (comments only): no output, exit 0;
  - **4-column row:** an `ERROR` row naming the line number, exit 1.
- [ ] **Step 2: Run it.** `GO 'bash scripts/security_scan/upstreams_test.sh'` → FAIL (no script).
- [ ] **Step 3: Implement the script and the TSV.**
- [ ] **Step 4: Run it again.** `GO 'bash scripts/security_scan/upstreams_test.sh'` → PASS, and `GO 'shellcheck scripts/security_scan/upstreams*.sh'` → clean. CI runs it through `scripts/run_script_tests.sh`, with no list to edit.
- [ ] **Step 5: Add the job.** It is named `Upstreams reviewed` and copies the `dependabot` job's shape: checkout pinned by sha, `GH_TOKEN: ${{ github.token }}`, `bash scripts/security_scan/upstreams.sh .github/upstream-watch.tsv | tee -a "$GITHUB_STEP_SUMMARY"` under the file's `shell: bash` default, so pipefail keeps it red. Add `upstreams` to `report.needs`. The workflow's header comment gains a bullet for it.
- [ ] **Step 6: Commit.**

### Task 6: Docs, PRD, the live check and the push

**Files:** Create `docs/dependency-updates.md`. Modify `CHANGELOG.md` (Unreleased) and `prd.md` §18 (the weekly-scan paragraph). Complete the verification file.

**What breaks if wrong:**
- **A missing manual checklist:** the next tool falls a month behind, the way SearXNG did.
- **A PRD paragraph that claims more than was measured:** a future change trusts a guarantee nobody ran.

- [ ] **Step 1: Write `docs/dependency-updates.md`.**
  - **Watcher table:** what watches each pin: a Dependabot ecosystem, the scan's upstream job, or the manual checklist.
  - **Manual checklist:** npm, pnpm, parcel, agent-browser, landrun, NodeSource, golangci-lint, sqlc, govulncheck, and the Go directive with `.gitlab-ci.yml`.
  - **llama.cpp bump recipe:** move every file in the spec's inventory row, including the seven `ci.yml` lines no test covers, then bump the TSV's `reviewed`.
  - **Fork switch:** the operator-only fork switch (spec Q4).
- [ ] **Step 2: CHANGELOG.** One Unreleased section: the PRs, the scan's upstream finding, and that WhatsApp now moves only with a release.
- [ ] **Step 3: PRD.** In `prd.md` §18, add a dated bold paragraph `(2026-12-NN)` next to the weekly-scan list. It records the upstream job and Task 1's measurement, and what that measurement does not prove.
- [ ] **Step 4: Fix the ledger's Minors.** Then run one final whole-branch review.
- [ ] **Step 5: Push and dispatch.**
  - Push, and check that every CI job is green on the SHA.
  - `gh workflow run security-scan.yml`.
  - **Expected:**
    - the `Upstreams reviewed` job is red, listing pim-upstream (3f641b803), whatsmeow and llama.cpp (v1.1.0);
    - the `Dependabot ran` job is green, including the pip entry's new title.
  - A dispatched run opens no issue (`report` runs on `schedule` only). Read the job summary, and confirm the issue on the next Monday.
- [ ] **Step 6: Lab VM.** After the next release reaches the lab VM, confirm:
  - `docker inspect aura-whatsapp --format '{{.Config.Image}}'` shows the pin;
  - the install directory's `.env` (`INSTALL_DIR` in `deploy/aura-image-update.sh`) has no `AURA_WHATSAPP_MCP_IMAGE` line;
  - the SearXNG container's `.Config.Image` is the digest pin, and a web search through Aura returns results.
  - Write the verdict, and what it does not prove.
