# Sidecar and image update tracking — design

**Date:** 2026-11-30. **Status:** approved by the operator on 2026-11-30 (§Operator rulings).
**Plan:** closed on 2026-12-27 ([evidence](../verification/2026-12-01-sidecar-update-tracking.md)); its file is in git.

## Intent

SearXNG stayed on the pin `2026.10.23` from 2026-10-24 until a manual bump on 2026-11-29 (4069f4c14). Nobody noticed until web searches came back empty on the lab VM. The operator wants every sidecar and package that Aura pins to tell them when it moves.

Dependabot already does this for Go, npm, the ingest pip pins, Actions and the Dockerfile bases. Its `docker-compose` entry allows only `chetto1983/aura-whisper-server`, and that path works end to end: PRs #206, #228, #250, #296 and #309, with `dependabot-payload-manifest.yml` refreshing `scripts/payload_manifest.txt` on each one. This design widens that path, and adds a small check for what Dependabot cannot see.

## Inventory (verified 2026-11-30 at 84a8cd308)

| Pin | Where | Watched today | Dependabot can parse it? |
|---|---|---|---|
| `ghcr.io/searxng/searxng:2026.11.29-254cb8159` | compose.yaml | no | **no**: see Q2 |
| `ghcr.io/ggml-org/llama.cpp:server-{cuda-,vulkan-,}b11960` | compose.yaml ×4, compose.cpu.yaml ×2, compose.vulkan.yaml ×2, `.github/compose.ci-cache.yaml` ×2, ci.yml ×7 | no | **no**: see Q2 |
| `postgres:18.6-alpine3.24` | compose.yaml | no | yes, but stalls when Alpine moves (Q2) |
| `arcadedata/arcadedb:26.11.1@sha256` | compose.yaml, literal in `container_artifacts_test.go:151` | no | yes |
| `dxflrs/garage:v2.4.1` | compose.yaml and `docker/aura/Dockerfile:43`, literals in `container_artifacts_test.go:26,116` | no (ignored on purpose) | yes |
| kokoro-fastapi-cpu `v0.9.2`, docker-socket-proxy `v0.5.0` | compose.yaml | no | yes |
| prometheus `v3.13.5`, tempo `3.1.1`, grafana `13.2.5`, all `@sha256` | compose.yaml, prefixes in `scripts/verify-observability.ps1:315-317` (run by CI) | no | yes |
| `chetto1983/aura-whisper-server:<date>@sha256` | compose.yaml | **yes** | yes (`year_month` format) |
| `chetto1983/aura-pim-mcp:<40-hex sha>` | compose.yaml, ci.yml, 4 scripts | no | no (a sha is not a version) |
| `chetto1983/whatsapp-mcp:latest`, `pull_policy: always` | compose.yaml, ci.yml ×2, `install_env.sh:274` writes it into an edge `.env` | moves by itself | only once it is pinned |
| `ghcr.io/astral-sh/uv:0.11.32` (docker/aura), `uv@sha256:df4c…` (box) | `COPY --from=` lines | no | **no**: the docker parser reads `FROM` lines only |
| `openpyxl pandas defusedxml` (unpinned), `playwright==1.62.0` | docker/aura-sandbox `RUN pip install` | no | no file it reads |
| npm 11.21.1, pnpm 12.15.0, parcel 2.16.4, agent-browser 0.38.2, landrun v0.1.17, NodeSource setup_24 | Dockerfile `RUN` lines | no | no |
| Go 1.27.4 (go.mod, .gitlab-ci.yml), golangci-lint v2.14.0, sqlc 1.31.1, govulncheck 1.6.0 | workflows, Makefile | no (the `golang` FROM bases are) | no |

**The forks' upstreams**
- **aura-pim-mcp:** its parent `MarimerLLC/adjutant` has 22 commits the fork does not carry.
  - **Last review:** it covered upstream through `3b2762b` (2026-11-09), and the rename and OAuth-server work were not integrated.
  - **Unreviewed:** upstream head `3f641b803` (2026-11-26).
- **whatsapp-mcp:** its parent `lharries/whatsapp-mcp` has not moved since 2025-07-13.
  - **The upstream that matters** is `go.mau.fi/whatsmeow`. The fork pins `v0.0.0-20261017175727-b2b1e71d45e2`, and upstream head is 2026-11-27.
  - **Measured:** the fork's `.github/dependabot.yml` (uv, gomod, actions) shows no Dependabot PR and no Dependabot update run among the fork's last 100 workflow runs.
  - **Candidate cause:** GitHub does not enable version updates on a fork until its owner clicks Enable ("Enabling version updates on forks", docs.github.com …/configure-version-updates).
- **llama.cpp:** the pin `b11960` is release `v0.8.0` (2026-10-28). `releases/latest` answered `v1.1.0` (2026-11-26) on 2026-11-30, so the stack is a major behind. The `bNNNN` builds are prereleases.

## The four doc questions

Docs read 2026-11-30: "Dependabot options reference" and "Supported ecosystems and repositories". Neither names compose file names or tag grammar, so the answers come from dependabot-core at `198c21e0d`.

1. **Files.** `docker/lib/dependabot/docker_compose/file_fetcher.rb` matches `FILENAME_REGEX = /(docker-)?compose(-[\w]+)?(?>\.[\w-]+)?\.ya?ml/i` against the files of the configured directory. `compose.cpu.yaml` and `compose.vulkan.yaml` match. `.github/compose.ci-cache.yaml` is outside `directory: "/"` and is not read.
2. **Tags.** `docker/lib/dependabot/docker/tag.rb`, ported to Python and run on our tags. This is a regex port, not a Dependabot run.
   - **No comparable form, so `fetch_latest_tag` returns the tag unchanged and no PR ever opens** (`update_checker.rb:305`):
     - `server-cuda-b11960`: the version must start with a digit or `v`, and `b` blocks it.
     - `2026.11.29-254cb8159`: a suffix must start with a letter.
   - **SearXNG's luck:** a hash that starts with a letter (`2026.10.4-d48c4b555`) parses as `sha_suffixed`. So whether SearXNG can be bumped depends on its hash's first character, which is a digit 10 times in 16.
   - **`18.6-alpine3.24`** parses as version `18.6` with suffix `-alpine3.24`. The suffix must match exactly, so `18.7-alpine3.25` is never proposed.
   - **`v3.13.5@sha256:…`:** the compose `IMAGE_REGEX` splits the tag from the digest, and the tag and the digest move together.
   - **Non-comparable tags:** a non-comparable tag pinned with a digest (`latest@sha256:…`) still gets digest-refresh PRs (`update_checker.rb`, `digest_requirement_up_to_date?`).
3. **Several files in one PR.**
   - **Same ecosystem and directory:** every matching file in it is updated in one PR. compose.yaml, compose.cpu.yaml and compose.vulkan.yaml fall in that case.
   - **Two ecosystems:** compose plus a Dockerfile can share a PR only through the top-level `multi-ecosystem-groups`. Each entry then needs `patterns` and a `multi-ecosystem-group` (options reference, "multi-ecosystem-groups", and the "Configuring multi-ecosystem updates" how-to).
   - **Docker-only fallback:** `groups.group-by: dependency-name` crosses directories, but only within one ecosystem.
   - **Overlap:** the docs forbid two entries of one ecosystem with overlapping directories. So garage would pull the whole `docker` entry into the group. That cost has not been measured.
- **Garage decision:** garage is therefore **not** grouped. Dependabot watches it in compose only, and the `docker` entry keeps ignoring it. A new lockstep test turns the one-file PR red, and its message names the Dockerfile line the reviewer moves in the same PR.
4. **"Everything except X".** Yes, with no `allow` (every manifest dependency is in) plus `ignore` entries. "If a dependency is matched by an `allow` and an `ignore` statement, then it is ignored" (options reference, "allow").

**Cooldown** (a peer session measured this: run 46347019211 logged "Filtered out 2 versions due to cooldown" for cocoindex 1.3.0/1.3.1).
- **Default:** 3 days on every version update, even with no `cooldown` key ("cooldown", options reference). Docker and Docker Compose support `default-days`.
- **Registry dates:** the docker README says a date comes only from Docker Hub's `tag_last_pushed`. GHCR has no date, so GHCR images get **no** cooldown (a `cooldown_date_unavailable` warning).
- **GHCR measured:** the 2026-11-30 compose run 46346981157 logged "No verified registry publication date source for ghcr.io; skipping cooldown".
- **Worst-case lag:** about 10 days with a weekly schedule on Docker Hub, and 7 days on GHCR. Neither reaches a month.

## Goals, non-goals, anti-goals

**Goals**
- Every third-party compose image either gets Dependabot PRs or appears in a weekly report.
- The PRs land green: tests check pin *shape* and *lockstep*, not the literal number.
- whatsapp-mcp runs a pinned image that an Aura release moves, like the PIM since 1dced6f3c.
- The box's Python packages are pinned in a file Dependabot reads.

**Non-goals (this plan)**
- npm, pnpm, parcel, agent-browser, landrun, NodeSource, and the dev/CI tool pins. They stay a manual list in the plan's Task 6 doc, checked at each release cut.
- Go's `go` directive.
- Auto-merge.

**Anti-goals**
- A script that re-implements Dependabot's registry comparison: the operator rejected it.
- Moving tags with `pull_policy: always` on any third-party image.
- Placeholder workflows or submodules that exist only to trick Dependabot into watching a repo (dark code).

## Approaches

- **A. Widen Dependabot, re-pin what it cannot parse, report the rest weekly.** *Chosen.* It is the proven path here, with its manifest workflow, and needs no app install.
- **B. Renovate.**
  - **For:** regex managers would parse `server-cuda-bNNNN` and one PR could move llama.cpp in all files.
  - **Against:** it needs a GitHub App the operator installs, and it duplicates the Dependabot setup that already works.
  - **Status:** the fallback if A's measurement (plan Task 1) shows Dependabot cannot carry the load.
- **C. Bespoke tag comparison.** Rejected by the operator.

What A does per pin:
- **SearXNG:** re-pin as `latest@sha256:<digest>`, which gets weekly digest PRs. The date tag is lost from the compose line.
- **Postgres:** re-pin as `18.6-alpine@sha256:<digest>`, with majors ignored, because a major needs `pg_upgrade` of the volume.
- **uv:** becomes a named `FROM … AS uv` stage.
- **Box pip packages:** move to `docker/aura-sandbox/requirements.txt`.
- **llama.cpp:** stays manual. The repo pins release-backed builds (2c34dc7ff), and Dependabot would take the highest build number anyway.
- **The weekly report** for llama.cpp releases and the forks' upstream commits is one more job of `.github/workflows/security-scan.yml`, not a new workflow.
  - **The issue:** a red scheduled run there already opens or updates the one `security-scan` issue (`scripts/security_scan/report.sh`, prd.md §18).
  - **The record:** what was reviewed lives in `.github/upstream-watch.tsv`. Bumping a row acknowledges it, as `.trivyignore.yaml` accepts a CVE.

## LibreChat / Hermes

- **LibreChat** `D:/tmp/LibreChat` @ `4700c44eb`:
  - no `dependabot.yml`, no Renovate config;
  - third-party images pinned by hand (`docker-compose.mongo-replica.yml` `mongo:8.0.20`, `docker-compose.langfuse-fanout.yml` `redis:7.4-alpine`);
  - nothing watches them.
- **Hermes** `D:/tmp/hermes-agent` @ `0e389af6f`:
  - `.github/dependabot.yml` is github-actions only. Its header says source pins move "deliberately, after review", and that CVE security updates are relied on.
  - Images get no CVE advisories, so that model leaves our gap open.
  - **Taken from Hermes:** `.github/workflows/catalog-dead-repos.yml`, a weekly cron that checks external repos and hands **one** reviewable artifact to a maintainer, never auto-merging. Aura's own `security-scan.yml` already has that shape, with an issue instead of a PR, so the upstream check joins it.
- **Neither tracks container images.** Aura takes Hermes's review-not-schedule stance for the forks, and Dependabot for everything it can parse.

## Left to the builder

- The exact digests and versions at landing: never copied from this spec.
- Confirm on the first live run (plan Task 1) what the parser port predicts: which images get "Latest version is …", and the `ignore` names Dependabot logs for Docker Hub official images (`postgres` vs `library/postgres`).
- `multi-ecosystem-groups` for garage stays unbuilt unless that run shows the hand-moved Dockerfile line is a real burden.

## Operator rulings (2026-11-30)

The operator accepted every recommended answer.
1. **SearXNG:** `latest@sha256`, with weekly digest PRs and no date in compose. No mirror.
2. **llama.cpp:** a row in the weekly report is enough. No Renovate. `v1.1.0` is out against our `v0.8.0`; the report row will show it.
3. **whatsapp-mcp:** pin it like the PIM. A fork change then reaches appliances only after a fork release *and* an Aura PR, and that cadence is accepted. On 2026-11-30 `latest` and `0.3.0` were the same revision `0ad30d0ef`, so the pin itself changes nothing.
4. **The forks' Dependabot:** "Dependabot version updates" will be enabled in both forks' settings. It is an owner-only switch, so the operator does it, not the plan.
5. **Mid-plan pushes:** Tasks 1 and 2 push before the plan ends, because Dependabot reads only the default branch. This is accepted as an exception to "push at job end".
