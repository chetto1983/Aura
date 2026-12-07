# Trash fake contract Implementation Plan

**Status (2026-12-05):** written. Operator: "Poi fai il punto 1".

> **For agentic workers:** execute task by task, with TDD. Steps use checkbox (`- [ ]`) syntax.
> After each task, stop and evaluate it with the operator.

**Goal:** the trash's unit tests run on an in-memory store that a shared contract binds to the
real `docfields.Store`.

**Architecture:** `internal/docfields/docfieldstest` holds `Memory` and `RunTrashContract`. The
contract runs on `Memory` in a unit test, and on the real store under `arcadedb_integration`.
`internal/assets`'s trash tests use `Memory`.

**Tech Stack:** Go, ArcadeDB 26.11.1, golangci-lint v2.14.0.

**Spec:** `docs/superpowers/specs/2026-12-05-docfields-fake-contract-design.md`.

## Global Constraints

- **Test-only.** No production behaviour changes. A real defect the contract finds is fixed on
  touch, in its own commit.
- **The allowlist.** `docfieldstest` is a test-support package: one line in
  `scripts/deadcode_production_allowlist.txt`.
- **Every file at 600 lines or fewer.**
- **Tests:**
  - Go: `time go test -race -count=1 -run '<names>' ./<pkg>/`.
  - Live: tag `arcadedb_integration` against the local ArcadeDB.

## Review Focus

- The contract asserts what the file manager relies on, and nothing the real store does by
  accident.
- `Memory` is safe for concurrent use: the trash tests race a restore against a purge.

## Decisions taken while writing this plan

- **What "E2E" means here.** There is no agent behaviour to drive. The live check is the
  contract on the real store, on the local ArcadeDB and in CI's `docfields` step.

## Task 1: `Memory` and the contract, on both stores

- [x] **Contract.** `RunTrashContract(t, open)`, with the cases of spec decision 2.
- [x] **Memory.** Make the contract pass on `Memory` (unit test in `docfieldstest`).
- [x] **Live.** Run the same contract on `docfields.Store` (`trash_contract_integration_test.go`),
  against the local ArcadeDB.
- [x] **Allowlist** the package, then commit. Stop and evaluate with the operator.

**As built (2026-12-05).**
- **Code.** `docfieldstest.Memory` keeps records per identity and key, each with its trash mark:
  - a move carries the record onto its target and drops the target's own;
  - a copy is a fresh record with no mark.
- **The contract.** `RunTrashContract` runs six cases.
- **Live.** On `docfields.Store`, through `LiveStore` (an export-for-test of `liveStore`), all
  six passed against the local ArcadeDB, in 0.66 s.
- **Gates.**
  - `deadcode`: the package is allowlisted as test support, and the production gate passed.
  - Coverage: the policy classes the package `target`. Its unit test covers 89.3% of
    statements.

## Task 2: the assets trash tests on `Memory`

- [x] **Fixture.** `trashFixture` builds on `Memory`, wrapped by a call-recording spy. `faultyMarks`
  wraps it for the failure paths.
- [x] **Delete** `fakeTrashMarks`, `trashFields` and `purge`. Tests that read the fake's map
  read the store.
- [x] **Run** the whole `internal/assets` suite with `-race`. A red test is either a divergence
  the old fake hid, which is fixed in the code, or a test that relied on the fake, which is
  rewritten with the reason in the commit body.
- [x] **Commit.** Stop and evaluate with the operator.

**As built (2026-12-05).**
- **The spy.** `trashStore` in `filemanager_trash_test.go` wraps `docfieldstest.Memory`:
  - it records the calls the store took, and only those, since a failed call changed nothing;
  - it injects a failing mark, clear or field write, an identity whose expiry list fails, and a
    stale expiry list.
- **What went.** `fakeTrashMarks`, `trashFields` and `faultyMarks` were deleted.
  - Tests that read the fake's map now read `TrashList` and `Trashed`, or the marks and clears
    the store took.
  - The reserved-key restore now marks and moves that key through the store, where it used to
    write into the fake's map.
- **Result.** The whole `internal/assets` suite passed with `-race` at the first run on `Memory`.
  The old fake hid no defect in the trash code.
- **Stronger assertions.**
  - A failed restore must leave the document in `TrashList`, where before the only check was that
    nothing was cleared.
  - A failed purge must leave it in `TrashList` too.
  - A second trash of a gone key must leave exactly one entry.
- **Not moved.** `fakeFields`, the call recorder of the non-trash file-manager tests, stays. It
  holds no state for a contract to compare (spec decision 4).

## Task 3: `document_search` on the real store

Operator (2026-12-05), on the gap spec decision 4 recorded: no automated test wired the real
`docfields.Store` into `document_search`. Only the model-in-the-loop runs did.

- [x] **Test (live).** `TestDocumentSearchOnTheRealFieldsStore`, in `internal/docfields`'s
  `arcadedb_integration` tier, package `docfields_test`. It uses `OfficeLibrary` and `DocID`
  through the export bridge, and a note on `chat/a.pdf`.
  - A type name, in any case, resolves and lists its two documents, newest first. Each carries
    its fields by name, and the noted one carries its note.
  - A type on no list abstains and names the unknown name.
  - `note` with no query lists the noted document, and its report admits 1.
  - `note` with a query scopes the ranking to the noted document.
  - A note matching nothing never reaches the ranking.
- [x] **Watch it fail once.** With the scope taken from `document_ids` instead of the note's
  matches, `theNoteScopesTheRanking` failed; the code was restored.
- [x] **Commit.**

**As built (2026-12-05).**
- **The retrieval.** It is a stand-in that returns the documents it was scoped to: the ranked
  retrieval needs Postgres and the embedder. The test proves the store's side and the tool's,
  not the ranking.
- **Result.** The whole `docfields` live tier passed with `-race` in 17.9 s.

**Mutation, measured on master (2026-12-05).**
- **The drop.** After Task 2, run 47521906471 scored `document_trash` at 94.92%, down from 96.61%.
  Two mutants that discard `resolveStore`'s error survived: one in `Restore`, one in `Purge`.
- **Why.** The "no identity" failure cases had reached the bucket only because the old fake
  ignored the identity. `Memory` refuses an empty identity at the record lookup, as the real
  store does.
- **The fix.** `9deed91` replaces those cases with an owner whose bucket cannot be resolved.
- **The result.** Run 47531297808 scored `document_trash` at 98.31%.
