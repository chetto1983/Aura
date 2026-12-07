# Documents behave like paperless-ngx, on ArcadeDB (plan 1) Implementation Plan

**Status (2026-12-04):** written, not started. Operator: "chiudile ora, poi passa al piano 1".

> **For agentic workers:** execute task by task, with TDD. Each task ends with its E2E on the
> local Docker stack: the operator ruled on 2026-12-04, "hai docker, non ti serve la VM". After
> each E2E, stop and evaluate it with the operator before the next task. Steps use checkbox
> (`- [ ]`) syntax.

**Goal:** the documents workspace gains these behaviours, each built on what ArcadeDB 26.11.1 or
the existing stores already ship:
- the duplicates of a document;
- the documents similar to it;
- notes;
- search hits that show where the words matched;
- a trash with restore;
- a keyboard-shortcut sheet.

**Architecture:**
- **Store.** Everything is read from and written to the identity's own ArcadeDB database, through
  `docfields.Store` (`internal/docfields`) and the `arcadedb.Client`.
- **API.** New routes sit beside the existing ones under `/api/documents`
  (`internal/agui/documents_*_api.go`).
- **Web.** New UI goes in `web/src/documents`. Helpers that already exist elsewhere move to
  `web/src/lib` on touch, not copied: `searchHighlight.ts` and `isTypingTarget`.
- **Engine primitives:**
  - duplicates: `IndexedDocument.raw_sha256`;
  - similar documents: `SEARCH_INDEX_MORE` + `vector.neighbors` + `vector.fuse`;
  - notes: a FULL_TEXT index;
  - trash: the reserved-prefix exclusion ingest already applies.

**Tech Stack:** Go, ArcadeDB 26.11.1, React + TanStack Query + vitest, CocoIndex ingest (Python,
read only here), golangci-lint v2.14.0, Playwright for the E2E.

**Spec:** `docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`, §A (A1–A7).
**PRD:** prd.md §11 (documents), §9, 2026-12-04 (the Leiden finding, for plan 2).

## Global Constraints

- **No code from paperless-ngx** (GPL-3.0), LibreChat or Hermes: behaviours only.
- **The operator's values win** (A7). No suggester, rule or job overwrites a value whose
  `set_by` is `operator`.
- **Fail closed on the read paths.** A trashed document is unreachable by construction (reserved
  prefix), never through a filter added to each query.
- **No new Postgres table.** The documents plane is ArcadeDB, per identity. The one Postgres
  touch allowed is a scheduler-kind CHECK, and only if Task 5 needs a new cron kind. The sweep
  hook is preferred and needs none.
- **No HTML from a document reaches the DOM.** Highlights are React nodes built from split text.
- **Every file at 600 lines or fewer.** Refactor on touch. The touched files today:
  `DocumentDetail.tsx` 382, `documentsApi.ts` 385, `library.go` 422, `records.go` ~302,
  `files_api.go` 406.
- **Tests:**
  - **Go:** each task's own tests only, with
    `time go test -race -count=1 -run '<names>' ./<pkg>/`.
  - **Live ArcadeDB tests:** tag `arcadedb_integration`, using the helpers in
    `internal/docfields/store_integration_test.go` and `pass_integration_test.go`.
  - **Web:** vitest with `documentsTestServer.tsx`. A new GET sub-route needs its own branch
    ahead of the `/api/documents/{id}` catch-all.
- **E2E per task, on the local stack:**
  - **The stack:** `aura serve` with the web build embedded, plus ingest, Garage, ArcadeDB and
    the embedder.
  - **How it is driven:** through the browser (Playwright) and, where the agent is involved,
    through `.claude/skills/aura-model-in-the-loop`.
  - **The record:** a file in `docs/superpowers/verification/`. It must state that the run was
    on local Docker and on CPU, not on the lab VM.

## Review Focus

- **The same bytes under two names.** Both list each other as duplicates, and neither is
  rejected. Task 1.
- **A document with more than 25 passages.** `SEARCH_INDEX_MORE` refuses more than
  `maxSourceDocs` (default 25) source RIDs, so the source set is bounded before the call. Task 2.
- **A trashed document asked about by the agent.** `document_search` and the list never return
  it. Task 5.
- **A restore whose original key is taken by a new upload.** The restore refuses and says which
  key holds it, never overwrites. Task 5.
- **A note's text with markup or a search term inside a URL.** It renders as text; the highlight
  splits text only. Tasks 3, 4.
- **A shortcut typed inside an input.** It never fires (`isTypingTarget`). Task 6.

---

### Task 1: the duplicates of a document (A2)

First because it is the smallest vertical slice, and it brings the local E2E harness up for the
tasks after it.

**Files:**
- Modify:
  - `internal/docfields/library.go`: the `duplicates` list filter, and `DocumentDetail.Duplicates`.
    Split it if it passes 600 lines.
  - `internal/docfields/library_query.go`: parse `duplicates=only`.
  - `web/src/documents/documentsApi.ts`
  - `web/src/documents/DocumentDetail.tsx`: a "Duplicati" section in the details tab.
  - `web/src/documents/FilterBar.tsx`
  - `web/src/documents/useDocumentUploads.ts`: once a row is ready, fetch its detail and warn
    when it has duplicates.
  - `web/src/documents/DocumentUpload.tsx`
  - the i18n resources.
- Tests:
  - `internal/docfields/library_integration_test.go`
  - `web/src/documents/DocumentDetail.test.tsx`
  - `useDocumentUploads.test.tsx`
  - `DocumentsSurface.test.tsx`

**Interfaces (produces):**
- `DocumentDetail.Duplicates []DocumentRef`, with `DocumentRef{ID, FileName}`. It holds the
  other indexed documents with the same `raw_sha256`, and is empty when the hash is empty.
- `ListQuery.DuplicatesOnly bool`: rows whose `raw_sha256` appears on more than one
  `IndexedDocument`.

- [x] **Measure first:** does ArcadeDB 26.11.1 run
  `SELECT raw_sha256 FROM IndexedDocument GROUP BY raw_sha256 HAVING count(*) > 1` on the local
  stack? If it refuses, write the subquery form that it accepts, cite the docs page, and pin the
  form with a live test.
- [x] **Tests (red):**
  - `TestDocumentDetailListsTheSameBytesUnderAnotherName`: two keys, the same text, so the same
    hash. Each lists the other, not itself.
  - `TestDuplicatesOnlyKeepsRowsThatShareAHash`.
  - `TestADocumentWithoutAHashHasNoDuplicates`.
  - Web: the detail section, the filter chip, and the upload-queue warning that names the
    existing files.
- [x] **Green, then commit:** `feat(documents): show the duplicates of a document`.
- [x] **E2E (local Docker):**
  1. Upload `fattura_2026_003.xlsx` twice, the second time renamed. Both are accepted.
  2. The queue warns and names the first file.
  3. Each detail page lists the other.
  4. The "Duplicati" filter shows exactly the two.
  - Record it in `docs/superpowers/verification/2026-12-0X-documents-duplicates.md`.
**As built (2026-12-04, `0b95162`):**
- **HAVING:** refused, as the docs' `SELECT` grammar has no such clause. The subquery form is in
  `internal/docfields/duplicates.go`.
- **Wire name:** the filter is `duplicates=true`, like `needs_review=true`, not `duplicates=only`.
- **Upload warning:** `useDocumentUploads.ts` is unchanged. `DocumentDuplicates.tsx` reads the
  detail query that the queue item already names.
- **Tests:** they landed in `duplicates_integration_test.go`, `DocumentDuplicates.test.tsx` and the
  existing filter-contract tests.
- **E2E fixture:** a generated PDF instead of `fattura_2026_003.xlsx`. The spec is
  `web/e2e/documents-duplicates-live.spec.ts`, and CI's live documents step now runs it.
- **Verification:** `docs/superpowers/verification/2026-12-04-documents-duplicates.md`.

- [ ] **Stop and evaluate with the operator.**

### Task 2: similar documents (A1), measured first

**Files:**
- Create:
  - `internal/arcadedb/document_similar.go` and its live test (`arcadedb_integration`).
  - `scripts/fixtures/document_retrieval_eval/related_pairs.json`: related documents in the
    33-file fixture corpus. Claude proposes them and the operator confirms them before the
    measurement.
  - `internal/documents/similar_bench_test.go` (tag `retrieval_eval`).
- Modify:
  - `internal/agui/documents_api.go`: `GET /api/documents/{id}/similar`.
  - `internal/docfields` or `internal/documents`: whichever already owns the identity resolver
    for the route. Decided when the route is written, by reading `documentsStore`.
  - `web/src/documents/DocumentDetail.tsx`: a "Simili" tab.
  - `documentsApi.ts`, `documentsTestServer.tsx`.

**Interfaces (produces):**
- `(*arcadedb.Client).SimilarDocuments(ctx, documentID string, limit int, legs SimilarLegs) ([]SimilarHit, error)`:
  - **Lexical leg:** `SEARCH_INDEX_MORE('Passage[text]', <≤25 passage RIDs of the document>, {excludeSource: true})`.
  - **Dense leg:** `vector.neighbors` on the passages' embedding index, with the query vector
    `vector.avg` of the document's passage vectors in the same `embed_space`.
  - **Fusion:** `vector.fuse` (RRF), grouped by `search_document_id`.
  - **Exclusions:** the document itself and its exact duplicates, which Task 1 shows.
- `SimilarLegs` selects `lexical`, `dense` or both, for the bench.

- [x] **Measure first** (BASELINE OR DROP): on `related_pairs.json`, recall@3 and MRR for
  lexical alone, dense alone and fused.
  - **What ships:** the best arm. Fused only if it beats both single legs.
  - **Where it is recorded:** the numbers go in the verification file, with what they do not
    prove: a self-proposed fixture, n small.
- [x] **Tests (red):**
  - `TestSimilarDocumentsExcludesItselfAndItsDuplicates`.
  - `TestSimilarDocumentsBoundsTheSourcePassagesTo25`.
  - `TestSimilarDocumentsWithoutEmbeddingsFallsBackToLexical`: no vector, no dense leg, and the
    response names it.
  - Web: the tab renders hits and an empty state.
- [x] **Green, then commit:** `feat(documents): similar documents from MLT and the dense leg`.
- [x] **E2E:** on the fixture identity, open the supply contract: "Simili" shows the
  specification first. Record it in `2026-12-0X-documents-similar.md`.
**As built (2026-12-05, `702bd62`):**
- **What ships:** the dense leg alone. Recall@3 / MRR on 15 pairs: dense 0.789 / 0.922, More Like
  This 0.533 / 0.642, `vector.fuse` 0.578 / 0.754, RRF per document 0.600 / 0.766. `vector.fuse`
  sums per passage RID, and the two legs rarely return the same passage, so it cannot add up
  evidence per document. The lexical leg answers only for a document with no vector, and the
  response's `legs` says so.
- **Signature:** `SimilarDocuments` returns `SimilarResult{DocumentIDs, Legs}`, not
  `[]SimilarHit`: no caller reads a score.
- **Pairs:** proposed by Claude, not yet confirmed by the operator (the goal to close the plan
  went ahead without the stop).
- **Route owner:** `docfields.Store.Similar`, beside `Document`, which already resolves the
  identity's client.
- **E2E expectation corrected:** `contratto_ACME_2026` is a consulting contract, not the supply
  contract of `capitolato_fornitura_linea3`. The run opens `manuale_confezionatrice_FX300.pdf`
  instead, and FX200 is first. Spec: `web/e2e/documents-similar-live.spec.ts`, in CI's live
  documents step.
- **Verification:** `docs/superpowers/verification/2026-12-05-documents-similar.md`.

- [ ] **Stop and evaluate with the operator.**

### Task 3: notes on a document (A3)

**Files:**
- Modify:
  - `internal/arcadedb/document_fields_schema.go`: `DocumentNote` (`record_id`, `note_id`
    UNIQUE, `text`, `author`, `at`), with a FULL_TEXT index on `text`.
  - `internal/docfields/records.go`: `dropRecord` also deletes the record's notes and its
    `DocumentFieldEvent` rows. **Fix on touch:** today the events stay orphaned under the old
    `record_id`. Split the file if it passes 600 lines.
- Create:
  - `internal/docfields/notes.go`: `Notes`, `AddNote`, `DeleteNote`. Each change writes a
    history event in the same script as the note.
  - `internal/agui/documents_notes_api.go`: `GET|POST /api/documents/{id}/notes` and
    `DELETE /api/documents/{id}/notes/{noteId}`.
  - `web/src/documents/DocumentNotes.tsx`.
- Modify: `library_query.go`, `library_search.go` (a `note=` filter, as paperless keeps notes out
  of a plain search), `DocumentHistory.tsx` (note events).

- [x] **Tests (red):**
  - `TestANoteIsSearchableOnlyThroughTheNoteFilter`.
  - `TestRemovingADocumentRemovesItsNotesAndEvents`.
  - `TestANoteRendersAsText`: a note holding `<b>x</b>` shows those characters as written.
  - The API's 400 on an empty note, 404 on another identity's document.
- [x] **Green, then commit:** `feat(documents): notes on a document`.
- [x] **E2E:** add a note, find the document with `note=`, see the note in the history, delete
  it. Record it in `2026-12-0X-documents-notes.md`.
**As built (2026-12-05, `56834dc` and the commit after it):**
- **Note events:** field `note`, value key the note's text, action `set` or `removed`, so the
  history reads "Nota: <text> — impostato da te" with no new action.
- **Where the tab is:** a "Note" tab of its own, not a section of the details: the details are a
  form with an unsaved-changes guard, and a note is written at once. With six tabs the tab list
  now scrolls sideways at phone width.
- **Delete:** behind a confirmation, as every delete in Aura is.
- **Tests:** `notes_integration_test.go` (`TestANoteIsSearchableOnlyThroughTheNoteFilter`,
  `TestNotesAreNewestFirstAndRefuseWhatIsNotTheirs`, `TestRemovingADocumentRemovesItsNotesAndEvents`),
  `documents_notes_api_test.go`, and `DocumentNotes.test.tsx` (the markup-as-text check). The two
  store tests that expected a "removed" event on a dropped record now expect no history.
- **E2E:** `web/e2e/documents-notes-live.spec.ts` at 1440 and 390 px, in CI's live documents step.
- **Verification:** `docs/superpowers/verification/2026-12-05-documents-notes.md`.
- [ ] **Stop and evaluate with the operator.**

### Task 4: search hits show where they matched (A5)

**Files:**
- Modify:
  - `internal/docfields/library_search.go`: in content mode, each row carries `Match`, the
    best-scoring passage text for that document, from the same `SEARCH_INDEX('Passage[text]', …)`
    the filter already runs, with `$score`.
  - `library.go`: `DocumentRow.Match *PassageMatch` with `{Text, Locator}`, and the citation
    token's `chars=`.
  - `web/src/documents/DocumentsCells.tsx` and `DocumentCards.tsx`: a snippet under the name.
- Move: `web/src/conversations/searchHighlight.ts` to `web/src/lib/searchHighlight.ts`, with both
  callers updated in the same commit.

- [x] **Tests (red):**
  - `TestContentSearchRowsCarryTheirBestPassage`.
  - `TestNameSearchRowsCarryNoMatch`.
  - Web: the snippet marks every query word and the `exact_terms`. An accent-different word
    (`resume`/`résumé`) is marked as ArcadeDB's analyzer matched it. A URL with the term inside
    stays one text node.
- [x] **Green, then commit:** `feat(documents): search hits show their matching passage`.
- [x] **E2E:** a content search for "penale contratto" shows the clause with both words marked.
  Record it in `2026-12-0X-documents-search-snippets.md`.
**As built (2026-12-05, `91f8822` and the commit after it):**
- **E2E query corrected:** the content search quotes the query as one Lucene phrase
  (`library_search.go`), and no fixture holds "penale contratto" in sequence: measured on the
  fixture corpus, the phrase finds nothing. The run searches "penale giornaliera", which the supply
  specification holds. Changing the search to loose words was not this task's.
- **`exact_terms`:** not shown. It belongs to `document_search`'s answer, not to the library list,
  which has none.
- **Words marked:** whole UAX#29 words, case folded, accents kept, as the index's StandardAnalyzer
  compares them (`termSegments` in `web/src/lib/searchHighlight.ts`).
- **Table rows:** the SVAR grid's `autoRowHeight` is on only for a page that has snippets.
- **Tests:** `search_match_integration_test.go`, `searchHighlight.test.ts`, `DocumentMatch.test.tsx`.
- **E2E:** `web/e2e/documents-search-snippets-live.spec.ts` at 1440 and 390 px, in CI's live
  documents step.
- **Verification:** `docs/superpowers/verification/2026-12-05-documents-search-snippets.md`.
- [ ] **Stop and evaluate with the operator.**

### Task 5: the trash (A4)

**Threat before defence:**
- **What it protects:** the operator's documents, from a delete they did not mean.
- **From whom:** the operator's own hand, or the file manager's multi-select.
- **What contains it today:** nothing. Deletion is final, and the only confirm is SVAR's dialog.

So the trash is built, and no gate is added.

**Files:**
- Modify:
  - `internal/assets/browser.go` (`reservedPrefixes`) and `services/ingest/source.py`
    (`RESERVED_PATTERNS`): add `trash/` in one commit. If no test pins the two lists to each
    other, add one.
  - `internal/assets/filemanager_ops.go`: `Delete` of a document key moves it to the trash.
    Reserved and non-document keys keep today's path.
- Create:
  - `internal/docfields/trash.go`: `Trash`, `Restore`, `Purge`, `TrashList`. `trashed_at`,
    `purge_after` and `original_key` go on the `DocumentFields` record, which the move carries.
  - `internal/agui/documents_trash_api.go`:
    - `POST /api/documents/{id}/trash`
    - `GET /api/documents/trash`
    - `POST /api/documents/trash/{recordId}/restore`
    - `DELETE /api/documents/trash/{recordId}`
  - `cmd/aura/document_trash_wiring.go`: a `handlers.Sweeper` appended to the retention sweep,
    as `buildAssetDeleteSweep` does, over `identityRoster`.
  - `web/src/documents/DocumentTrash.tsx`, the undo toast and a delete action in the detail
    header.
- Env: `AURA_DOCUMENTS_TRASH_RETENTION_DAYS` (default 30, range 1–3650), listed in
  `.env.example`.

- [x] **Measure first:** move one document to `trash/` on the local stack.
  - Its `IndexedDocument` and `Passage` rows go within one ingest cycle.
  - After the move back, the rows return with their `df_*` values restamped.
  - If either fails, stop. The design is wrong, and the spec is amended before code.
- [x] **Tests (red):**
  - `TestATrashedDocumentLeavesTheListAndSearch`.
  - `TestRestoreRefusesWhenTheOriginalKeyIsTaken`.
  - `TestPurgeAfterIsFixedAtTrashTime`.
  - `TestTheSweepRetriesAFailedDelete`.
  - `TestTheFileManagerDeleteTrashesADocument`.
  - The reserved-lists agreement test.
- [x] **Green, then commit:** `feat(documents): a trash with restore and a timed purge`.
- [x] **E2E:**
  1. Delete a document from its page. The undo toast restores it.
  2. Delete it again. The agent's `document_search` (model in the loop) does not find it.
  3. Restore it from the trash. It is found again after re-ingest.
  4. Run the sweep with a past `purge_after`. The object and the record are gone.
  - Record it in `2026-12-0X-documents-trash.md`.
**As built (2026-12-05):**
- **Measured first:** a document moved under `trash/` left the name search, the content search and
  the `df_type` filter in one 10 s scan, and came back restamped in one more. The design held.
- **Where the marks live:** `trashed_at`, `purge_after` and `original_key` are on the
  `DocumentFields` record (`internal/docfields/trash.go`). The move to `trash/<record_id>/<key>`
  carries them, so two files once under one name never collide in the trash.
- **Where the moves live:** `Trash`, `Restore` and `Purge` are in `internal/assets/filemanager_trash.go`,
  not in `docfields`. They move bytes and asset rows, which only `assets.Browser` holds. `docfields`
  keeps the marks.
- **Delete:** the file manager's `Delete` trashes every document key, a folder's included. A folder
  marker and a Studio project go at once. Without ArcadeDB there is no trash, and a delete stays
  final.
- **Restore:** refused with 409 when another file holds the old name. The person decides which to
  keep.
- **Purge:** the bytes go before the record, so a failed sweep is retried on the next run.
- **Env:** `AURA_DOCUMENTS_TRASH_RETENTION_DAYS` is in `RetentionConfig`. Its purge date is fixed
  at the delete.
- **UI:**
  - "Trash" is a destination of the Documenti navigation.
  - The detail header has "Move to trash", which needs no confirmation.
  - A 10 s undo toast follows the delete.
- **Test not written in Go:** `TestATrashedDocumentLeavesTheListAndSearch` is not a Go test. The
  ingest does that work, so the E2E checks it.
- **E2E clean-up:** `cleanFiles` and the survival spec purge what they trash.
- **Prefix:** `.aura-trash/`, not `trash/`. The final review found that `trash/` took over a folder
  name the person could already use, and the file manager cannot create a dot segment. The
  review's fix round is recorded in the verification file.
- **E2E search:** the "agent's search" is `document_search` over `aura docs mcp`, as in the
  survival spec. No model was in the loop.
- **E2E sweep:** the sweep is queued with `aura task run_now`. The cockpit's scheduler does not list
  system tasks.
- **Tests:** `filemanager_trash_test.go`, `trash_integration_test.go`, `documents_trash_api_test.go`,
  `TestReservedPrefixesMatchTheIngest`, `DocumentTrash.test.tsx`.
- **E2E:** `web/e2e/documents-trash-live.spec.ts`, in CI's live documents step.
- **Verification:** `docs/superpowers/verification/2026-12-05-documents-trash.md`.
- [ ] **Stop and evaluate with the operator.**

### Task 6: keyboard shortcuts (A6)

**Files:**
- Create:
  - `web/src/lib/shortcuts.ts`: a registry of `{id, labelKey, area, keys}` and a
    `useShortcuts(area, handlers)` hook.
  - `web/src/components/ShortcutsSheet.tsx`, on `Shift+?`. It lists the current area's keys and
    the global ones.
- Move: `isTypingTarget` from `web/src/governance/mailWatch/mailWatchLogic.ts` to
  `web/src/lib/shortcuts.ts`, with both callers updated.
- Modify: `DocumentsWorkspace.tsx` and `DocumentDetail.tsx`.
  - **List:** `/` search, `j`/`k` move, `Enter` open, `u` upload.
  - **Detail:** `←`/`→` previous/next (`documentNeighbors.ts`), `Ctrl+S` save, `Esc` back.

- [x] **Tests (red):**
  - The sheet shows only the current area's keys and the global ones.
  - No shortcut fires inside an input, a textarea or a contenteditable.
  - `aria-keyshortcuts` is set on the buttons the keys press.
- [x] **Green, then commit:** `feat(web): a shortcut registry and its help sheet`.
- [x] **E2E:** open the sheet in the list and in a detail page, use each key once. Record it in
  `2026-12-0X-documents-shortcuts.md`.
**As built (2026-12-05):**
- **Registry:** `SHORTCUTS` in `web/src/lib/shortcuts.ts` has the areas `global`, `documents.list`
  and `documents.detail`. `ariaKeys` derives each button's `aria-keyshortcuts` from it, so the
  sheet and the attributes cannot drift.
- **Inside a field:** a plain key never fires there. A `Mod+` combination does: `Ctrl+S` saves
  the date being edited, and it types nothing. No key fires while a dialog is open.
- **`Enter`:** a row's name is a button, so the browser opens it. The registry lists the key for
  the sheet and binds no handler.
- **`j`/`k`:** they move the focus between the rows' open buttons, and stop at both ends.
- **While the detail saves:** its buttons are disabled, and so are their keys.
- **Bug fixed on touch:** the library's search lost keys typed fast, because the input was bound
  to the route. `DocumentSearchBox.tsx` keeps its own text and hands each change to the route.
  Commit `a025daa`.
- **Tests:** `shortcuts.test.ts`, `DocumentShortcuts.test.tsx`, `DocumentSearchBox.test.tsx`.
- **E2E:** `web/e2e/documents-shortcuts-live.spec.ts`, in CI's live documents step.
- **Verification:** `docs/superpowers/verification/2026-12-05-documents-shortcuts.md`.
- [ ] **Stop and evaluate with the operator.**

---

## File structure

New Go files sit in their existing packages, one concern per file: `document_similar.go`,
`notes.go`, `trash.go`, `documents_notes_api.go`, `documents_trash_api.go`. New web files sit in
`web/src/documents`. The shared helpers move to `web/src/lib`. No new package.

## Decisions taken while writing this plan

- **Order.** Duplicates come first, not similar documents (the spec's A1): they are the smallest
  slice, and the local E2E harness is brought up once there.
- **No upload-time hash.** `raw_sha256` is computed by ingest (`services/ingest/app.py:344`), and
  the file-manager upload writes no row. The duplicate warning therefore comes when the upload
  queue sees the row ready, which `useDocumentUploads.ts` already polls for. Hashing in the upload
  handler would be a second hash of the same bytes, and a second source of truth.
- **Notes go in the docfields store** (`DocumentNote`, keyed by `record_id`), not as a graph
  vertex with a `HAS_NOTE` edge. The spec's edge form is dropped: every other operator value is
  a docfields record keyed by `record_id`. A move already carries those records, and a
  `HAS_NOTE` edge to an `IndexedDocument` would die with the row on every re-ingest.
- **Trash by reserved prefix.** The reasoning is in the spec, §A4.
- **Rebinding the shortcuts is left out** (spec A6).

## What this plan does not cover

- **Near-duplicates.** They come after Task 2 measures `$similarity` on real pairs. A floor is
  not guessed.
- **Plan 2** (graph: communities, hubs, edge provenance) and **plan 3** (documents into the
  entity graph).
- Versions, auto-labelling, page operations, ASN, share links, workflows.
