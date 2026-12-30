# The CRM in Go, Part 6: Relaticle Goes. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

> **Changed by the operator on 2026-12-30: "debella relaticle del tutto".** Parts 5 and 6 are published together, in one push. There is no night between them and no way
> back to Relaticle: what speaks of a revert, of a pinned image or of waiting a night no longer holds. A checked copy is still taken before anything is replaced
> (`crm-before-go.dump`, whole, with the volume's files beside it), and it goes too, by their word: once the Go service answers and holds at least the rows counted before.

> Also gone from this plan: the page for the lawyer (Task 2, step 4). The removal of the volume and of the images is done in part 5's updater step.

**Goal:** nothing of Relaticle is left on an installation or in the code: its unused tables, its volume, its image, its name.

**Architecture:** one migration of the service's own drops the tables it does not use, named one by one. The updater takes a last copy first, and removes the volume and the images. The tools that asked Relaticle questions leave the repository; the answers they recorded stay as the tests' ground, under a name of their own.

**Tech Stack:** as in part 5; nothing new.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`, section 9 and "Decided by the operator", point 4.

## Global Constraints

- The spec's "Rules for every part" hold, except the way back, which this plan closes.
- **It starts only when every installation has run on the Go service** for at least one night after part 5, read in its journal, with its lists opened once.
- **No row of the 18 tables the service uses is touched.** The digests of the five lists, the history and the files are the same before and after.
- **The last copy** is `aura_crm-before-relaticle-goes.dump`, whole, checked with `pg_restore --list`, beside the one of the cutover. Both stay on the installation until its administrator deletes them.
- **Tables are dropped by name, in one statement, without `CASCADE`.** A table the list does not know stays and is logged: it may be somebody's.
- **Models:** `opus` for Task 1 with its review and for the final review, `sonnet` for Task 2.

## Review Focus

1. **A table to drop holds something a person put there** (Relaticle's own screens were reachable on a host's loopback): each one with rows is counted and named in the log before it goes, and is in the copy. Task 1.
2. **A foreign key from a table that stays to one that goes:** found by the migration's test on the recorded structure, not on an installation. Task 1.
3. **The service starts twice at once, or dies in the middle:** the drop is one transaction, and a second start finds nothing to do. Task 1.
4. **An installation that skipped part 5** and updates straight to this: the updater does the cutover's copy and swap first, then this. Task 1.
5. **A new installation:** it never had the tables, and nothing is logged. Task 1.

## File structure

- **New:** `internal/crm/crmdb/migrations/000N_drop_unused.up.sql` (the next free number), its test, `scripts/aura_update_relaticle_goes_test.sh`.
- **Changed:** `deploy/aura-crm-cutover.sh`, `compose.yaml` (the volume), `.github/dependabot.yml`, comments and names in `internal/`, `web/src/crm/`, `web/src/i18n/`, `internal/skills/embed/crm-aura/SKILL.md`, `prd.md`.
- **Deleted:** `scripts/crm_oracle.sh`, `internal/crm/oracle/`, `TestTheWayBack`, their lines in the test ledger's allowlist and in `scripts/tagged_tier_compile.sh`.
- **Moved:** `internal/crm/testdata/relaticle/` to `internal/crm/testdata/recorded/`.

---

### Task 1: The tables, the volume, the images

**Interfaces — Consumes:** part 5's `deploy/aura-crm-cutover.sh`, part 1's `crmdb.Migrate` and `structure.json`.

- [ ] **Step 1: the list.** From `structure.json`'s source, the whole schema of 3.17.0: the tables the service does not use, by name. Read on the lab VM and on each installation which of them hold rows, how many, and what they are; anything a person wrote by hand is reported to the operator before the push.
- [ ] **Step 2: failing tests:** `TestDropUnused` (a database with Relaticle's whole schema: the listed tables go, the 18 stay with their rows, keys and indexes, a table of nobody's stays); `TestDropUnusedTwice`; `TestDropUnusedOnANewDatabase`; the updater's: `copy → migrate → volume and images removed`, `copy fails → nothing dropped, the service of the night before keeps running`, `straight from Relaticle → both copies`.
- [ ] **Step 3: implement**, review by `opus`.
- [ ] **Step 4: on the lab VM** as the night does it: digests before and after, the size of `aura_crm`, the volume and the images gone, the cockpit's CRM and three requests to Aura. The copy restored into a throwaway database, and one record read from it.

### Task 2: The name

- [ ] **Step 1: failing test** `TestNobodyNamesRelaticle`: `git grep -il relaticle` finds only `docs/`, `prd.md`'s dated paragraphs, the licence note and the updater's removal step.
- [ ] **Step 2: move and delete** what the file structure lists; comments say what the code does today, not whom it copies. What the CRM is called for a person does not change.
- [ ] **Step 3: run green** the packages touched, the web's CRM specs, the test ledger, the tagged tiers; commit.
- [ ] **Step 4: the licence.** One page in `docs/` for the lawyer: what was written from recorded answers, what was read and by whom and when, which names and starting values were kept. Facts only, no conclusion.
- [ ] **Step 5: close:** the 220 `[aura-misura]` records deleted from the lab VM, push, CI, the other installations read the morning after, PRD §13, the roadmap, the memory notes.
