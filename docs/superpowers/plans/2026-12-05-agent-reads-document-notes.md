# The agent reads document notes Implementation Plan

**Status (2026-12-05):** written. Operator: "Fai il punto 2: note leggibili dall'agente".

> **For agentic workers:** execute task by task, with TDD. Each task ends with its E2E on the
> local stack, with Claude as the model (`aura-model-in-the-loop`). After each E2E, stop and
> evaluate it with the operator before the next task. Steps use checkbox (`- [ ]`) syntax.

**Goal:** `document_search` shows the model each returned document's notes, and searches the
notes when asked.

**Architecture:** `docfields.Store.DocumentFields` adds each document's newest notes to the
`FieldNames` it returns. `document_search` gains a `note` argument, answered through
`ListQuery.Note`, the cockpit's own note search.

**Tech Stack:** Go, ArcadeDB 26.11.1, golangci-lint v2.14.0.

**Spec:** `docs/superpowers/specs/2026-12-05-agent-reads-document-notes-design.md`.
**PRD:** prd.md §11 (documents).

## Global Constraints

- **Read only.** No path of this plan writes to ArcadeDB. `noteRecord` and `documentRecords`
  insert records, so they are not used.
- **Bounded output.** At most 5 notes per document, each cut at 600 characters (spec decision 2).
- **Every file at 600 lines or fewer.** Today: `document_search.go` 226,
  `document_search_fields.go` 195, `document_names.go` ~110, `notes.go` 117.
- **Tests:**
  - Go: `time go test -race -count=1 -run '<names>' ./<pkg>/`.
  - Live ArcadeDB tests: tag `arcadedb_integration`.

## Review Focus

- The note query reads only the records of documents the identity holds.
- A failure to read the notes leaves them out, as a failure to read the fields does: the search
  still answers.

## Decisions taken while writing this plan

- `DocumentFields` already resolves each `record_id`, so no new interface method is needed for
  Task 1.
- The note search reuses `ListQuery.Note` rather than a second full-text query.

## File structure

- `internal/docfields/document_names.go`: `FieldNames.Notes` and `NotesTotal`, read in
  `DocumentFields`.
- `internal/docfields/notes.go`: `latestNotes`, the batch read.
- `internal/agent/tools/document_search.go` and `document_search_note.go`: the `note` argument.

## Task 1: the notes of every returned document

- [x] **Test (live).** In `notes_integration_test.go`:
  - a document with 7 notes, one of 700 characters, yields `notes` = the 5 newest, the long one
    cut with `truncated: true`, and `notes_total` = 7;
  - a document with no notes has no `notes`;
  - reading the notes wrote no `DocumentFields` record.
- [x] **Implement** `latestNotes(ctx, c, recordIDs)` and the `FieldNames` fields.
- [x] **Test (unit).** `document_search` passes `notes` through in `document_fields`.
- [x] **Describe it** in the tool's description, one sentence.
- [x] **E2E (model in the loop).** Add a note to `contratto_ACME_2026.txt` through the API. A
  turn's `document_search` shows it, and the model answers from it.
- [x] **Commit**, then stop and evaluate with the operator.

**As built (2026-12-05).**
- **Code.** `latestNotes` in `notes.go` reads every returned record's notes in one query. It
  shares `decodeNote` and `newestFirst` with `Notes`.
- **E2E.** A note `[aura-misura] Pagata il 3/12 con bonifico, riferimento 4471.` was added to
  `contratto_ACME_2026.txt` through the API. The model asked "è già stato pagato?" and called
  `document_search`. The result carried the note in `document_fields` with `notes_total` 1, and
  the model answered from it.
  - The `document_search` result was 12,463 bytes (ledger `result_bytes`), and the note added
    about 120 of them.
  - The turn ended `success`.

## Task 2: searching the notes

- [x] **Test (unit).**
  - `note` with no query lists through `ListQuery.Note`.
  - `note` with a query narrows the retrieval to the matching ids.
  - A `note` that matches nothing abstains, with a `note` filter report of 0.
- [x] **Implement** `document_search_note.go`.
- [x] **E2E (model in the loop).** "Quali documenti ho segnato come pagati?" makes the model use
  `note`, and the answer names the noted document.
- [x] **Commit**, write the verification file, amend prd.md §11, then stop and evaluate with the
  operator.

**As built (2026-12-05).**
- **Code.** `noteFilter` in `document_search_note.go` lists the note's matches once:
  - the total is the `note` filter's report;
  - with a query, the matches' ids, cut to `document_ids` when those are given, scope the
    retrieval.
- **Abstention.** An empty scope abstains, because an empty `DocumentIDs` would search the whole
  library.
- **The bound.** A note matching more than `documents.DefaultMaxDocumentIDs` (100) refuses a
  query rather than rank a cut.
- **E2E.** See `docs/superpowers/verification/2026-12-05-agent-reads-document-notes.md`.
