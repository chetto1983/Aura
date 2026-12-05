# Notes on a document: E2E (2026-12-05)

Task 3 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A3 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Code: `1d6231d`,
then the restyle and the live spec in the commit after it. Live spec:
`web/e2e/documents-notes-live.spec.ts`.

The run used the local Docker stack (operator, 2026-12-04: "Hai docker non ti serve la VM"), as
described in `2026-12-04-documents-duplicates.md` ("Where it ran"). `aura serve` was built from
the working tree of the commit after `1d6231d`, with the web dist embedded.

## What it measured

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-notes-live.spec.ts`. Result: 2 passed in 25.0 s, at 1440 px (13.4 s) and at 390 px
(10.9 s).

Each width ran with its own run id:

1. **Upload:** a generated PDF `note-<run>.pdf` was uploaded and indexed.
2. **Add:** in its detail, tab "Notes", the note "Richiamo<run>: richiamare Zanetti per lo sconto
   del 5% sull'ordine di marzo." was typed and added. It is listed first, as a card headed "You ·
   <date>", and the field is emptied.
3. **Note filter:** `GET /api/documents?file_type=all&note=Richiamo<run>` returns exactly this
   document.
4. **No plain search:** the same token in a name search and in a content search returns 0
   documents.
5. **History:** the "History" tab ends with "Note: <text> — set by you".
6. **Delete:** the bin opens "Delete this note?"; confirming it empties the list ("No notes yet."),
   the history ends with "Note: <text> — removed by you", and the note filter returns 0.
7. **Phone width:** at 390 px the six tabs scroll sideways and "Notes" is reached and used.
8. **Clean-up:** the run deletes its file through `DELETE /api/filemanager/files`.

A screenshot of the Notes tab at each width is attached to the run.

Before the run, the same build passed:

- **Go, live:** `arcadedb_integration` for `internal/docfields` with `-race` (13.7 s), against
  ArcadeDB 26.11.1, among them the three tests in `notes_integration_test.go` and the two store
  tests whose expectation changed (a dropped record keeps no history).
- **Go, unit:** the agui documents and notes tests. `golangci-lint` v2.14.0 reported 0 issues, with
  and without the live tag.
- **Web:** the documents vitest suite (94 tests), among them `DocumentNotes.test.tsx`: a note
  holding `<b>x</b>` shows those characters and creates no `<b>` element. Also `tsc`, oxlint and
  the lint contract.

## Runs that failed on the way

- **Looked like raw HTML (operator, 2026-12-05).** The first live spec typed `<b>x</b>` into the
  note to prove markup is not interpreted. On screen that read as a rendering bug, and the note was
  a bare line under a left border. The markup check moved to the vitest test, the live note is now
  a realistic remark, and each note is a card with its author and date. It was a presentation
  issue: the note was never rendered as HTML.

## What it does not prove

- **The lab VM** was not used.
- **Only the operator writes notes.** No agent tool adds one yet, so "You" is the only author.
- **A record's history is now deleted with the record.** A document removed and uploaded again
  under the same key starts with an empty history. The old events were unreachable before too, but
  they were kept, and now they are not.
- **Scale:** the note filter is one `SEARCH_INDEX` subquery over the notes. It was not timed on a
  large library.
- **Concurrent deletes** of one note are serialized by the identity lock in one process only.
