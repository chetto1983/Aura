# The CRM in Go, Part 5: The Cutover. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

> **Changed by the operator on 2026-12-30: "debella relaticle del tutto".** Parts 5 and 6 are published together, in one push. There is no night between them and no way
> back to Relaticle: what speaks of a revert, of a pinned image or of waiting a night no longer holds. A checked copy is still taken before anything is replaced
> (`crm-before-go.dump`, whole, with the volume's files beside it), and it goes too, by their word: once the Go service answers and holds at least the rows counted before.

**Goal:** every installation runs the CRM on the Go service after its next night, with its data as they were, and one commit can bring Relaticle back.

**Architecture:** the list of databases a sidecar owns becomes a package of its own. Then one commit changes everything that must change together: compose, the updater, the image under the name `aura-crm`, the module's containers, the risk table, the days of history, the note about Relaticle. The updater copies the CRM's database before the first swap.

**Tech Stack:** as in part 4; nothing new.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`, sections 1, 6, 9 and 10.

## Global Constraints

- The spec's "Rules for every part" hold.
- **One commit, and it reverts cleanly.** Task 2 is a single commit; nothing that belongs to it lands before or after. The way back is `git revert` of it plus the pin of Relaticle's last image by digest, `ghcr.io/chetto1983/aura-crm@sha256:…`, written in the verification file before the commit is pushed.
- **No customer's record is lost.** The updater writes `crm-before-go.dump` in the backup directory before it starts any container of the new version, and checks that `pg_restore --list` reads it. If that fails, nothing of the CRM is replaced, the update stops for that night, the cockpit says so, and the next night tries again. The copy is not swept with the nightly ones.
- **A module that is off stays off,** through the update, the way back and the way forward.
- **The database role, its password, the port 8098, the address `aura-crm:8080` and the bucket do not change.** No new key in `.env`.
- **The unused tables and the volume `aura-crm-storage` stay** until part 6.
- **Peers are written to before Task 2** is started and before it is pushed: `compose.yaml`, the updater and the payload manifest are everybody's.
- **Models:** `opus` for Task 2 with its review and for the final review, `sonnet` for Tasks 1 and 3.

## Review Focus

1. **The updater dies after the copy and before the swap:** the next tick keeps the good copy and goes on. Task 2.
2. **The disk is full while copying:** the half copy is removed, the update stops, Relaticle keeps running. Task 2.
3. **An installation whose tables are not those of 3.17.0:** the Go service does not start and names the column; the updater reports it, Aura and everything else is updated, and the CRM is down until the way back. Checked on every real installation before the push. Task 3. The same reading looks for a custom field marked as required (`validation_rules`): the Go service does not enforce it, so one that exists is brought up before the switch. It also counts the lists in `json_value` that hold something other than text, which Relaticle could write from a tag sent as a number. And the formatted texts over 200 KB, which can be read but no longer changed.
4. **Aura is already new and the CRM still Relaticle's,** for the minute in between: reads work, and a write asks for a card at worst. Task 2.
5. **An installation that never had the CRM,** or has no `AURA_CRM_DB_PASSWORD`: no copy, no error. Task 2.

## Decisions taken while writing this plan

- **The copy is taken by the new updater, after it has replaced itself and before any `docker compose up`.** The spec says "before it touches the installed files"; it is the old updater that installs those, and it cannot know. The files alone change nothing until the stack is applied again, and an update that stops there is taken up by the next tick (`APPLIED_MANIFEST`).
- **What tells the updater that the swap is the first** is a container named `aura-crm-worker`, running or stopped. After the swap it no longer exists.
- **`docker/aura-crm-go/` takes the place of `docker/aura-crm/`,** whose Relaticle files are deleted in the same commit. A revert brings them back.
- **The recorded answers stay in the repository** as the tests' ground. `scripts/crm_oracle.sh` stays too, on the pinned image, until the way back closes.
- **The files' facts** (part 3, 2026-12-30): two large uploads in base64 at once take about 170 MiB, to count in the container's memory limit; if `/tmp` becomes a
  tmpfs, each upload under way costs up to 10 MiB more; an upload Relaticle left half done (`tmp/<upload>`, no row) is never cleaned by Go; compose gives Relaticle the
  key as `APP_KEY` and Go reads `AURA_CRM_APP_KEY`, without which it logs a warning and keeps no files.
- **Names of Relaticle in comments** are changed only in files this plan touches anyway. The rest goes when the way back closes.

## File structure

- **New:** `internal/sidecardb/{sidecardb,ensure}.go`, `deploy/aura-crm-cutover.sh`, `scripts/aura_update_crm_cutover_test.sh`.
- **Changed:** `internal/db/ensure_crm.go` (gone), `internal/cron/handlers/backup.go`, `compose.yaml`, `deploy/aura-image-update.sh`, `deploy/aura-update-consent.sh`, `internal/modules/modules.go`, `internal/agent/mcptools/{bridge_risk,bridge_hidden,crm_caller}.go`, `web/src/crm/CRMWorkspace.tsx`, `internal/skills/embed/crm-aura/SKILL.md`, `.github/workflows/{ci,publish-aura-edge}.yml`, `.github/dependabot.yml`, `.github/upstream-watch.tsv`, `scripts/{publish_images,mcp_live_integration,install_env}.sh`, the payload manifest.
- **Deleted:** `docker/aura-crm/` as it is today, `internal/agent/mcptools/bridge_risk_crm.go`.

---

### Task 1: The databases of the sidecars, in one place

**Produces:** `type Database struct { Name, PasswordEnv, BackupPrefix string }`; `func All() []Database`; `func Ensure(ctx context.Context, bootstrapURL string, d Database, password string) error`; `(Database).Password() string`.

- [ ] **Step 1: failing tests:** `TestEverySidecarDatabaseIsBackedUp` (a second entry in the list appears among the nightly dumps and is created by the migrate step, without another line of code); the existing tests of `ensure_crm` and of the backup, moved with their assertions.
- [ ] **Step 2: move** `EnsureCRMDatabase` and the backup's own target into it. Same database, same role, same file names of the dumps.
- [ ] **Step 3: switching on in seconds.** Measured on 2026-12-27: 30 s from the switch to the first answer, one of them the Go service's; the rest is
  the first step of `lateMountSchedule` (`cmd/aura/mcp_live_mount_retry.go`). The schedule begins with 5 s and 10 s before its 30. Test:
  `TestLateMountSchedule` with the new steps. On the VM: under 15 s.
- [ ] **Step 4: run green**, commit, deploy `aura` on the VM: the migrate step and one backup by hand write both dumps, and `pg_restore --list` reads them.

### Task 2: One commit

- [ ] **Step 1: failing tests** of the updater, in the manner of `scripts/aura_update_pim_retire_test.sh`: `worker present → copy, checked, then swap`; `copy fails → no compose up, non-zero, half copy removed, words in the cockpit's notice`; `copy already good → kept`; `no database → no copy`; `worker and scheduler removed, no image of aura-crm removed`; `module off → aura-crm created and not started`.
- [ ] **Step 2: failing tests in Go:** `modules.CRM` has one container; `TestCrmNeedsNoTable` without the table; the history asks for no number of days; the hidden list has no email tool of Relaticle's; the nightly sweep of old dumps leaves `crm-before-go.dump` where it is; the cockpit's CRM shows no link to Relaticle's source.
- [ ] **Step 3: implement** the commit. The health check is the Go service's `/health`. The skill changes as the list below says.
- [ ] **Step 4: run** the touched packages, the updater's tests, `scripts/tagged_tier_compile.sh`, the web's CRM specs, and a build of every image the workflow publishes. Review by `opus`. Then `git revert` on a throwaway branch: it applies without conflict and the same tests pass on the other side.

**What the skill `crm-aura` may say only on Go** (left by part 4, 2026-12-30). Relaticle's behaviour makes each of the old sentences necessary.

| Now | At the cutover |
|---|---|
| "The CRM does not stop every duplicate: two companies with the same name are both created." | "An email or a web domain the CRM already has is refused, with whose it is. A name is not: two companies with the same name are both created." |
| "No match: create, with the email in lower case: the CRM may take the same address in other letters for a new one." | "No match: create." (W20: a create compares without letter case) |

The system prompt names neither server and keeps its two sentences on the CRM.

### Task 3: The night, back, and forward again

- [ ] **Step 1: every real installation read first**, without writing: the version of Relaticle, the columns the service needs, free disk against the size of `aura_crm`. One that would be refused gets a step of its own in Task 2: what its tables lack is added before the swap, tested on a copy of its structure.
- [ ] **Step 2: on the lab VM**, on Relaticle with the synthetic records, digests of the five lists, of the history and of the files taken. The update applied as the night does it, from images under a lab tag. Then: digests the same; two containers fewer; the copy there and readable; memory, image and time to switch on, against the spec's table; the cockpit's CRM, an import, a file, five of part 4's requests.
- [ ] **Step 3: the way back** as an update: Relaticle opens what Go wrote in the meantime, and its worker and scheduler run again. **Forward again:** the copy of the first time is kept and a new one stands beside it.
- [ ] **Step 4: with the module off**, the same update: nothing starts; switched on afterwards, it answers.
- [ ] **Step 5: a new installation from nothing**, in a second compose project: the CRM with its Italian fields and stages, a person and a deal created by Aura.
- [ ] **Step 6: push**, CI green. The next night on the VM comes from the published images, read in the morning, and then the other installations one by one.
- [ ] **Step 7: close** as the spec's "Rules for every part" say: PRD §13 describes the CRM as it is now, the roadmap, the memory notes. Part 6 follows once every installation has run a night.
