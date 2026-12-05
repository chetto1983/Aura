# The trash: measurement and E2E (2026-12-05)

Task 5 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A4 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Live spec:
`web/e2e/documents-trash-live.spec.ts`.

## Where it ran

The run used the local Docker stack, as in `2026-12-04-documents-duplicates.md` ("Where it ran"),
with one change: the ingest ran this tree's code, because the trash needs `trash/**` in
`RESERVED_PATTERNS`.

- **Image:** `aura-ingest:local`, built from `docker/aura-ingest/Dockerfile` in this tree.
- **Build workarounds:** Docker Hub answered 429, and the sandbox proxy re-signs TLS. So the base
  images came from `mirror.gcr.io` (the same digests, passed as build contexts). The proxy's CA was
  bind-mounted into the `go mod download` and `pip install` steps only. The image content is the
  Dockerfile's.
- **Containers:** `aura-ingest` was recreated on it with `AURA_INGEST_IMAGE=aura-ingest:local`.
- **Binary:** `aura serve` was built from the working tree, with the web dist embedded.

## The measurement, before any code

The plan's gate: a document moved under `trash/` must leave the index, and come back with its
`df_*` values when moved back. If either failed, the design was wrong. Both held, with a document
moved by hand through the file manager's `Move`:

| Step | Time |
|---|---|
| Upload to indexed | 4065 ms |
| Moved under `trash/`: gone from the name search, the content search (`Passage`) and the `df_type` filter | 10121 ms |
| Moved back: in the name search again, `df_type` restamped | 10120 ms |

Each change took one ingest scan, which is 10 s on this stack.

## The E2E

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-trash-live.spec.ts`. Result: 1 passed in 1.0 min. A second run, beside the notes and
survival specs, passed in 43.0 s.

1. **Upload:** `cestino-<run>.pdf` is uploaded with a unique token in its text. It is indexed, and
   the agent's own `document_search` (over `aura docs mcp`, the production tool registry) finds it.
2. **Undo:** the detail's "Move to trash" button takes the page back to the library. A toast offers
   the undo: "“cestino-<run>.pdf” moved to the trash." Undo restores the document. It is listed
   again under the same id, and the trash no longer holds it.
3. **Trash:** deleted again from its page. `document_search` stops finding it, and the library's
   name search lists 0 documents.
4. **Restore:** the Trash view lists it, with "From <original key>", its deletion date and its purge
   date. "Restore" takes it off the list, and `document_search` finds it again.
5. **Purge:**
   1. The document is trashed once more, through `POST /api/documents/{id}/trash`.
   2. Its `purge_after` is set to 2026-01-01 through ArcadeDB's root account.
   3. The retention sweep is queued with `aura task run_now`. The sweep is a system task, so the
      cockpit's scheduler does not list it.
   4. Within the poll, the trash no longer lists the record, and ArcadeDB has no `DocumentFields`
      row with its id.
6. **Clean-up:** none was needed after a pass. The two documents that earlier failed runs left in
   the trash, with their dates already moved back, were purged by the same sweep.

Screenshots are attached to the run: the undo toast at 1440 px, and the Trash view at 1440 and
390 px.

Existing specs delete their files through `DELETE /api/filemanager/files`, which now trashes a
document. `cleanFiles` in `web/e2e/paperlessFixtures.ts` therefore purges what it trashed, and so
does the survival spec's own clean-up. The notes spec (both widths) and the survival spec passed
with the new helper. Playwright's ffmpeg was installed for the survival run, which records video.

Before the run, the same tree passed:

- **Go, unit, with `-race`:**
  - `internal/assets`:
    - `TestTheFileManagerDeleteTrashesADocument`, where a folder delete trashes its document and
      deletes its marker and its Studio project at once;
    - `TestADeleteWithoutATrashIsFinal`;
    - `TestPurgeAfterIsFixedAtTrashTime`;
    - `TestRestoreRefusesWhenTheOriginalKeyIsTaken`;
    - `TestTheSweepRetriesAFailedDelete`, where the bytes go before the record;
    - `TestTheTrashIsReservedToTheFileManager`;
    - `TestReservedPrefixesMatchTheIngest`, which reads `source.py`. It was shown failing once by
      removing `trash/**` from the tuple by hand.
  - `internal/agui`: the trash routes, for the principal only, 404 for another identity's
    documents, 409 for a taken name, and 503 without a trash.
  - `internal/config`: `AURA_DOCUMENTS_TRASH_RETENTION_DAYS` defaults to 30 and accepts 1 to 3650.
  - `cmd/aura`: the whole package.
- **Go, live tier `arcadedb_integration`** (`internal/docfields`, 14.2 s, against ArcadeDB
  26.11.1):
  - `TestTheTrashMarkTravelsWithTheRecordAndClears`. It covers the mark carried by `Move`, the
    purge window, and `UPDATE … REMOVE`, which clears the mark and keeps the values.
  - `TestTheTrashListsOnlyMarkedRecords`.
- **Ingest:** the whole pytest suite (273 passed), in the local image against the live ArcadeDB and
  embedder, as `make ingest-test` runs it.
- **Lint:** `golangci-lint` v2.14.0 reported 0 issues, with and without the live tags.
- **Web:**
  - the documents vitest suite (112 tests), among them `DocumentTrash.test.tsx`: the delete hands
    on its entry, the undo restores, the taken name is explained, the purge waits for its
    confirmation, and the undo leaves after 10 s;
  - `tsc`, oxlint, prettier and the lint contract.

## The final review's fix round

The whole-branch review before the merge found two Important issues and eleven Minor ones in this
task. The measurement above used `trash/`; everything below ran on `.aura-trash/`.

- **I1, a trash that only half finished:** the record and the asset row reached the trash, but
  removing the old bytes failed. The mark was then cleared on a record that was already under the
  trash, so no list showed it and no sweep purged it. `relocate` now names that last step
  (`errSourceLeft`). `TrashKey` keeps the entry, and the sweep purges it
  (`TestATrashThatLeavesItsSourceKeepsTheEntry`).
- **I2, a name taken from the person:** before this branch the file manager let a person create a
  top-level `trash` folder. After the deploy that folder would have vanished from listings, the
  index and downloads. The prefix is now `.aura-trash/`. `safeSegment` refuses a segment that starts
  with a dot, so the file manager cannot create it. Go and the ingest changed in the same commit,
  and `TestReservedPrefixesMatchTheIngest` still pins them together.
- **Fixed:**
  - **Concurrency (M1):** trash, restore and purge are serialized per identity, with
    `keylock.Striped`, and the entry is re-read inside the lock. Before the fix, two concurrent
    restores dropped the record. `TestTwoRestoresOfOneEntryRestoreItOnce` failed in 20 runs
    without the lock, and passes with it.
  - **Half-finished restore (M2):** a restore that leaves only the trashed copy behind is a restore.
  - **Reserved restore target (M3):** a restore refuses an original key inside Aura's reserved
    storage.
  - **409 for a held name (M4):** `ErrDestinationHeld` now answers 409.
  - **Gone entries (M4):** the sweep skips an entry that was restored after its list was read. A
    restore whose bytes a half-done purge removed finishes that purge and answers 404.
  - **`note=` kept (M6):** a bulk selection and a saved view keep `note=`.
  - **No empty records (M8):** trashing a library row whose bytes are already gone writes no record.
  - **Stale error (M9):** the Trash view drops an action's error once a later action works.
  - **Search after back/forward (M10):** the search box remembers the values it sent that the route
    has not shown yet. Any other route value, the back button with the focus in the box included,
    replaces its text.
- **Left, with the reason:**
  - **M5, an upload between restore's check and its copy:** closing that gap needs a conditional
    copy, and the object store interface has none. The file manager's move and rename have the same
    gap.
  - **M7, a deleted note's text stays in the history:** the history is the document's audit, as it
    is for every value. The notes E2E asserts that a note's life is in it. Purging the record
    removes the history.
  - **M8, a label added to a trashed row before the next scan:** a library row outlives its bytes
    until the next ingest scan, as it did for a final delete before this branch. The ingest owns
    `IndexedDocument`, and Go does not write it.
  - **M11, a folder trashed one file at a time:** each file costs one HEAD and one LIST. A failure
    stops at the file it names, and what was trashed before it is in the Trash view.
- **After the round:**
  - the ingest image was rebuilt with `.aura-trash/**`, and its pytest suite passed (273);
  - CI's whole live documents step passed: 17 passed in 5.2 min;
  - the `docfields` live tier passed in 15.5 s.

## Not built, and why

- **No confirmation before a delete.** The delete is now reversible, so the undo replaces it.
  "Delete forever" in the trash keeps its confirmation.
- **`TestATrashedDocumentLeavesTheListAndSearch` is not a Go test.** Leaving the index is the
  ingest's work, and no Go test runs the ingest. Step 3 of the E2E checks it on the real pipeline,
  and the measurement above timed it.

## What it does not prove

- **Model in the loop:** the agent's search is the agent's own tool, called over MCP. No model
  chose to call it.
- **One document per step,** on one identity. A folder of many documents was trashed only in the
  unit test.
- **The nightly schedule itself was not waited for.** The sweep ran because `run_now` queued it.
  The cron expression is the one it already had.
- **The object's removal was not read from Garage directly.** `Purge` removes the record only after
  the store's `Delete` succeeds, and the record is gone. `TestTheSweepRetriesAFailedDelete` pins
  that order.
- **Restore over a taken name** was checked in the unit and vitest tests, not on the live stack.
- **The lab VM** was not used.
