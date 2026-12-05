# One contract for the trash's fake and the real document fields store (design, 2026-12-05)

**Operator's request (2026-12-05):** "Poi fai il punto 1". Point 1 of the same day's review: the
unit tests' hand-written fakes drift from the real store, and a suite that runs on both catches
the drift.

## The gap, measured

- **The drift has already cost a fix.** In the trash plan (2026-12-04),
  `trashFields.Remove` in `internal/assets` dropped the trash mark even when the removal failed.
  The real `docfields.Store` keeps it. Every unit test was green on behaviour that production does
  not have (fixed in `da96607`).
- **The inventory.** `*docfields.Store` backs six interfaces. Their fakes fall into two kinds:

| Interface | Fake | Kind |
|---|---|---|
| `assets.BrowserFields` + `assets.BrowserTrash` | `fakeFields`, `trashFields`, `fakeTrashMarks`, `faultyMarks` | **stateful**: simulates records and marks |
| `tools.DocumentFieldFilters` | `fakeFieldFilters` | canned answers |
| `agui.documentsStore`, `documentsWorkspaceStore` | `fakeDocumentsStore`, `fakeWorkspaceStore`, `previewDocumentsStore` | canned answers |
| `documentFieldsRunner` (`cmd/aura`) | `recordingPass` | canned answers |

- **The trash fake's divergences.** Each one was read in the fake's source and checked against
  `internal/docfields/trash.go` and `records.go`:
  1. **Marking a key twice.** `MarkTrashed` on the same key hands out a new record id, and the
     entry count grows. The real store marks the key's one record.
  2. **Trashed too early.** `Trashed` answers as soon as the mark exists. The real store answers
     `ErrNotFound` until the record's key is under `.aura-trash/`, so before the move and after
     the move back.
  3. **No name fallback.** With an empty name, `MarkTrashed` keeps the empty name. The real store
     falls back to the key's last part.
  4. **ExpiredTrash order and zero times.** The fake lists in map order and counts a zero
     `PurgeAfter` as due. The real store lists newest first and never purges on a zero time.
  5. **Two stores that should be one.** `Move`, `CopyRecord` and `Remove` (on `fakeFields`)
     ignore the marks, which live in a second fake. In the real store the mark is on the record,
     and the move carries it. `trashFields.purge` patches only `Remove`.
- **The canned fakes have no behaviour to drift.** They return what a test put in them. A
  contract cannot compare them with the real store: there is nothing to compare.

## Threat before defence

- **What this protects.** The trash's unit tests: the trash, restore, purge and sweep logic in
  `internal/assets/filemanager_trash.go` passes against a store that behaves as production does.
- **From what.** A fake that answers differently from `docfields.Store`. The tests then pass on
  behaviour production does not have, as `trashFields.Remove` did.
- **What already contains it.**
  - `internal/docfields/trash_integration_test.go` checks the real store, but not the file
    manager's flow on top of it.
  - Web E2E `documents-trash-live.spec.ts` drives that flow end to end, but in CI only, and with
    no failure injection.
  - Neither runs the failure paths: the unit tests are where those are covered. So the build is
    warranted.

## Decisions

1. **One in-memory store, in a test-support package.** `internal/docfields/docfieldstest` gets
   `Memory`, which keeps records by key, with their trash marks, as the real store does.
   - **The methods.** `Move`, `CopyRecord`, `Remove`, `MarkTrashed`, `ClearTrashed`, `Trashed`,
     `TrashList` and `ExpiredTrash`: one state, as in production.
   - **The record ids.** It hands out `r1`, `r2`, … so tests can name keys.
   - **The pattern.** `objectstore.NewFake` and `steertest` are the precedents. The package goes
     on `scripts/deadcode_production_allowlist.txt` like `steertest`.
2. **One contract suite.** `docfieldstest.RunTrashContract(t, open)` runs the behaviours the file
   manager relies on:
   - **Mark.**
     - A mark on a key that has no record creates its record.
     - Marking the same key twice keeps one record.
     - An empty name falls back to the key's last part.
   - **Trashed.** A marked record is not trashed until it moves under its trash key, and stops
     being trashed when it moves back and its mark is cleared.
   - **Move and Remove.**
     - A move carries the record and drops the one on its target.
     - Moving a key onto itself does nothing.
     - A copy gets a record of its own.
     - `Remove` drops the record, and removing a key with no record succeeds.
   - **The trash list.** `TrashList` and `ExpiredTrash` list newest first, and only what is due.

   `open` returns a store and a fresh identity, so the suite runs as-is on both stores:
   - **On the fake.** In `docfieldstest`'s own unit test.
   - **On the real store.** In `internal/docfields`'s `arcadedb_integration` tier, through
     `liveStore`. That tier is already a CI job.
3. **The assets tests move onto `Memory`.**
   - **What goes.** `fakeTrashMarks`, `trashFields` and `fakeTrashMarks.purge` are deleted.
   - **Fault injection and call logging.** These remain as thin wrappers in the assets tests:
     `faultyMarks`, and a spy that records calls. They wrap `Memory` and never replace it.
   - **Tests that read fake state.** A test that read the fake's map now reads the store through
     `TrashList` and `Trashed`, as production code does.
4. **The canned fakes stay as they are.** They return what their test put in them, so they hold
   no behaviour a contract could compare.
   - **What checks the real store behind them.** Its own live tests do (`List`,
     `DocumentFields`, notes, labels in `internal/docfields/*_integration_test.go`).
   - **What checks the consumer and the store together.**
     - For the documents API, the live web specs (`web/e2e/documents-*-live.spec.ts`) drive the
       real daemon in CI.
     - For `document_search`, until 2026-12-05 only the model-in-the-loop runs did:
       `cmd/aura/document_agent_live_test.go` uses no `docfields`. The plan's Task 3 closes the
       gap with `TestDocumentSearchOnTheRealFieldsStore`, in `internal/docfields`'s
       `arcadedb_integration` tier. The ranked retrieval stays a stand-in that returns the
       documents it was scoped to, because it needs Postgres and the embedder. So the test proves
       the store's side and the tool's, not the ranking.

## LibreChat / Hermes

Both were read at `danny-avila/LibreChat@7b580c4` and `NousResearch/hermes-agent@6d31e5c5`.
- **LibreChat** tests its stores against a real in-memory MongoDB (`mongodb-memory-server`, in 154
  spec files under `packages/api/src`), for example `packages/api/src/schedules/service.spec.ts`.
  Only 12 files mock a model. There is no fake store to drift: the engine itself runs in the
  test.
- **Hermes** has fakes in 569 test files under `tests/`, and no suite that runs a fake and the
  real backend side by side.
- **What Aura takes.** LibreChat's principle, that the store the unit test sees behaves as the
  real one does. ArcadeDB has no in-process mode, so Aura cannot run the engine itself in a unit
  test. The fake is therefore bound to the real store by a contract.

## Out of scope

- Contracts for the canned fakes (decision 4).
- Any change to `docfields.Store` itself, unless the contract finds a real defect. Such a defect
  is fixed on touch, in its own commit.
