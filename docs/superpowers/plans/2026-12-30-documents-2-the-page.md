# Documents 2: The Page. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Documenti is one page: what to check at the top, everything under it, each paper shown by its picture and by who it is from, found with one search, opened with the paper beside its fields, on a computer and on a phone.

**Architecture:** The data, the routes under `/api/documents` and the fields stay as the first plan left them. The server gains one search over name and text, and the rename from the open document. The rest is `web/src/documents`: today's eight destinations become one page, a side column and the open document, and what the page no longer shows is deleted with its words and tests.

**Tech Stack:** Go 1.27, ArcadeDB 26.12.1, React 19 with the React Compiler, TanStack Query, react-router, i18next, the cockpit's own `ui` components.

**Spec:** `docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md`, section 1 (points 1 to 10; point 11, the link, is the third plan's) and "What goes away". Approved with its drawing by the operator on 2026-12-27.

## Global Constraints

- **"Come fa Paperless-ngx, niente di più niente di meno"** (operator). A control that is in neither the spec nor this plan is not added.
- **The words.** Italian: "Corrispondente", "Etichette", "Da controllare", "Tutti". English: "Correspondent", "Tags", "To check", "All". The names in the data (`counterparty`, `tags`), in the API and in the agent's tool stay.
- **No technical word or id on the page:** no "indicizzazione", pipeline figures, `new:`, score, hash or key.
- **On the phone** (360 px and up) every control is at least 44 px and the paper is on the first screen of an open document.
- **A saved view, a bookmark and a link in an old chat keep opening.** `display=compact` reads as the list, `search_mode` is accepted and ignored, `/documents/overview`, `/documents/processing` and `/documents/inbox` lead to the page.
- **Nothing typed is lost:** the guards of the open document (`useBlocker`, the question on leaving) stay as they are.
- **Files at most 600 lines,** text sizes from the tokens (`readabilityTokens` test), both themes, both languages, reduced motion.
- **Models:** `opus` for Tasks 1, 4 and 5 and for the final review, `sonnet` for the rest and for the reviews.
- **Tests:** only the task's own by name, Go in WSL, web on Windows. Each task closes with its E2E on the lab VM, in the operator's Chrome and on their phone, with invented papers marked and deleted after.

- **The approved drawing decides the look** (`.superpowers/sdd/2026-12-27-documents/mock/disegno.png`, "perfetto", 2026-12-27). Where this plan and the drawing differ, the drawing wins; "Invia un link" in it is the third plan's.

## Review Focus

1. **A search that finds by name but not by text, or the reverse,** in a library where one of the two has no hit at all: the answer is the union, never empty because one side is. Task 1.
2. **Selection across pages:** a mode entered, a page turned, a filter changed. What the title counts is what the action touches. Task 2.
3. **A paper that arrives while the page is open:** it enters "Da controllare" without moving what the person is reading or pressing. Task 3.
4. **A rename to a name already taken, to an empty one, to one with a slash, or while the paper is read again.** The fields, the notes and the history are on the renamed paper, and nothing is overwritten. Task 5.
5. **The back button** from an open document, on the phone and on the computer: the same place of the list, with its filters. Tasks 3 and 4.

## Decisions taken while writing this plan

1. **Muse, looked at live on 2026-12-30** (Libreria → Documenti): pictures four in a row with the name and one grey line; one round button holds the order and "Visualizza come griglia / lista", with a tick on the current one; "Seleziona" turns the title into "1 selezionato", dims the cards that are not picked and leaves "Elimina", "Seleziona tutti" and a cross. Taken: the selection as it is, and one button for the order and the rest; the two views stay two buttons in sight, as drawn. Its cards name the file first; ours name who it is from, as Paperless does and the spec says.
2. **One search mode.** The list matches a document when its name contains the words or its text holds the phrase. `search_mode` stays in the API for whoever sends it (`name`, `content`); absent, it is both.
3. **The page shows "Da controllare" as a strip of at most eight papers, newest first,** with its number and "Vedi tutti". When nothing waits the strip is not there. "Tutti" follows, with the filters. The side column's "Da controllare" is the same list without the strip.
4. **A renamed paper changes its id,** because the id is made from its key (`services/ingest/identity.py`). So a new title is saved with the rest, the page then moves to the new address, and until the ingest has read the new key (seconds) it shows the fields it already has.
5. **"Duplicati" and "Suggerimenti" leave the toolbar,** with their filters in the page. A duplicate is said on the open document, as today, and on the row of a file being taken in. The API's `duplicates` and `needs_review` stay only if something else uses them: otherwise they go too.
6. **Views on the phone** are the list with small pictures; on a computer pictures first, then the table. The choice is kept in the browser, and a saved view carries its own.
7. **LibreChat and Hermes** have no such page (spec). Paperless's own page was studied on 2026-12-27.

## File structure

- **New:** `web/src/documents/DocumentsPage.tsx` (the page: strip, list), `ToCheckStrip.tsx`, `DocumentCard.tsx` (one paper as a picture), `DocumentRows.tsx` (the phone's list), `ViewMenu.tsx` (order, view, the rest), `IncomingRows.tsx` (files being taken in), `TitleField.tsx`.
- **Changed:** `DocumentsSurface.tsx`, `DocumentsNavigation.tsx`, `DocumentsWorkspace.tsx`, `FilterBar.tsx`, `DocumentDetail.tsx`, `DetailFields.tsx`, `documentRoute.ts`, `documentsApi.ts`, `useBulkEdit.ts`, `BulkBar.tsx`, `resources.documents.ts`; `internal/docfields/{library,library_search}.go`, `internal/agui/documents_api.go`.
- **Deleted:** `DocumentsOverview.tsx`, `IngestionStatus.tsx`, `DocumentCards.tsx`, and every word, prop and test only they used.

---

### Task 1: One search

**Files:** Modify `internal/docfields/{library,library_search,library_query}.go`, `web/src/documents/{FilterBar.tsx,DocumentSearchBox.tsx,documentsApi.ts,documentRoute.ts}`. Tests beside them.

**Interfaces — Produces:** `ListQuery.SearchMode == ""` means name or text. `DocumentsFilter` has no `searchMode`.

- [ ] **Step 1: Failing tests, ArcadeDB tier.** `TestTheSearchLooksInTheNameAndInTheText`: "zefiro" finds the paper named so and the one that only writes it; a word in no text finds by name alone, and the reverse; `%`, `_`, quotes and a backslash are letters; the match shown under a row is there when the text holds it and absent when only the name does; the counts of the filters equal the list; a second identity finds nothing. `name` and `content` answer as before.
- [ ] **Step 2: Failing tests, web.** No "Contenuto / Nome" choice; an old address with `search_mode=name` opens and searches both; nothing found says "Nessun documento con «…»" with the button "Chiedi ad Aura", which opens the main chat with the question written and not sent.
- [ ] **Step 3: Run.** Expected: FAIL.
- [ ] **Step 4: Implement.** The two sides are one `OR` predicate; **the shape is measured first** on a library of 20,000 living and one of 80 left of 20,000, since an `OR` beside a filter was what took 5 to 7 s in the first plan. Budget: no slower than the content search of today by more than 50 ms at 20,000.
- [ ] **Step 5: Run,** then **commit** "Search a document by its name and its text at once".
- [ ] **Step 6: Live, lab VM.** Ten invented papers: one found by its name, one by a word inside, one by neither.

### Task 2: A paper is its picture

**Files:** Create `DocumentCard.tsx`, `DocumentRows.tsx`, `ViewMenu.tsx`. Modify `DocumentsWorkspace.tsx`, `FilterBar.tsx`, `useBulkEdit.ts`, `BulkBar.tsx`, `documentRoute.ts`, `documentsPrefs.ts`. Delete `DocumentCards.tsx`.

**Interfaces — Consumes:** `useLibraryPage`, `SelectionApi`. **Produces:** `DocumentDisplay = 'cards' | 'table'`; `selecting: boolean`, `startSelecting()`, `stopSelecting()` on `useBulkEdit`.

- [ ] **Step 1: Failing tests.** A card shows the picture with the tags on it, then the correspondent in bold, the title without its ending, "Fattura · 24 marzo 2026"; with no correspondent the title is in bold and the line under it says only what is known. Pictures are the first view; `display=compact` opens the list; on the phone it is the list with small pictures. The toolbar has the search ("Cerca nel titolo e nel testo"), Carica, then Corrispondente, Tipo, Etichette, Data, the two views and one more button; that button has the order, the custom fields, the file type, "Seleziona" and "Salva questa vista", with a tick on what is on. "Seleziona" shows the boxes and turns the title into "3 selezionati"; the cross and Escape leave the mode; a changed filter empties the selection; without the mode there is no box and a tap opens the paper.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** Pages of 50 with the numbers on one line at every width. "Suggerimenti", "Duplicati", "Includi suggerimenti nei filtri", the page size, the direction button and the order "indicizzazione" go; the order offers "Più recenti", "Data del documento", "Titolo".
- [ ] **Step 4: Run, commit** "Show each document by its picture and who it is from".
- [ ] **Step 5: Live, lab VM,** in both themes and on the phone: the twenty papers as pictures, as a table, as the phone's list; three selected and given a tag.

### Task 3: One page

**Files:** Create `DocumentsPage.tsx`, `ToCheckStrip.tsx`, `IncomingRows.tsx`. Modify `DocumentsSurface.tsx`, `DocumentsNavigation.tsx`, `FillNotices.tsx`, `useDocumentUploads.ts`, `documentRoute.ts`. Delete `DocumentsOverview.tsx`, `IngestionStatus.tsx`, the "processing" and "overview" destinations.

**Interfaces — Produces:** `DOCUMENT_DESTINATIONS = ['library', 'inbox', 'lists', 'files', 'trash']`; `/documents` is the page, `/documents/inbox` the papers to check.

- [ ] **Step 1: Failing tests.** `/documents` has the strip over "Tutti"; the strip is absent when nothing waits, or a filter or a search is on. The side column: Tutti, Da controllare with its number, the saved views with theirs, then "Etichette e tipi", "File", "Cestino". The old addresses lead to the page. A file being taken in is a row that says "Lo sto leggendo", then "Fattura · Legnami Valdorsa · 24 marzo", or "Di chi è? Non l'ho riconosciuto" with the way to open it, or that it failed with "Riprova"; a paper already there says so and opens the other. A row goes when it is opened or dismissed, and by itself once the person has seen it understood and leaves the page.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** What arrives while the page is open enters the strip without moving what is under the pointer or the finger. The saved views' own page goes: a view is renamed and deleted from the column.
- [ ] **Step 4: Run, commit** "Make Documenti one page".
- [ ] **Step 5: Live, lab VM.** Five papers dropped on the page: their rows, the strip, the number in the column. The same on the phone, from the camera and from a file.

### Task 4: The open document

**Files:** Modify `DocumentDetail.tsx` (split: `DocumentDetailHeader.tsx`, `DocumentDetailMore.tsx`), `DetailFields.tsx`, `DocumentHistory.tsx`, `DocumentPreview.tsx`.

- [ ] **Step 1: Failing tests.** On a computer the paper is beside the fields; on the phone the paper comes first, the fields under it, and "Va bene, avanti" and "Salta" stay at the bottom within reach of the thumb. The fields are Titolo, Corrispondente, Tipo, Data, Etichette, then the person's own; under the date the other dates of the paper, one tap each. "Salta" opens the next and leaves this one to be checked; at the last one both lead back to the list. The tabs are Dettagli, Testo, Note, Storico, as drawn; the similar papers are behind "…", with nothing lost. The way back says "Da controllare · 1 di 4". Storico says "Tipo: Fattura, riconosciuto da Aura", with no source name, score or key. "Salva" is there only when something changed. The move to the Trash and its undo stay.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement. Step 4: Run, commit** "Open a document with the paper beside its fields".
- [ ] **Step 5: Live, lab VM.** On the phone, from the notice of the page to five papers confirmed, one skipped, one corrected: counted in taps, at most eight for the five.

### Task 5: The title is the file's name

**Files:** Create `TitleField.tsx`. Modify `internal/agui/documents_api.go`, the documents store's interface and its composition in `cmd/aura`, `documentsApi.ts`, `DetailFields.tsx`.

**Interfaces — Produces:** `PUT /api/documents/{id}/title` `{"title": string}` → `{"id": string, "file_name": string}`, over the file operations' `Rename`, which already carries the record (`docfields.Store.Move`).

- [ ] **Step 1: Failing tests, Go.** The title keeps the file's ending; empty, blank, over 200 characters, with `/` or a control character is refused in words; a name already taken is refused and nothing is overwritten; another identity's document is not found; fields, notes, history and the confirmation are on the new key; two renames at once leave one paper.
- [ ] **Step 2: Failing tests, web.** The title is saved with the other fields by "Salva" and by "Va bene, avanti"; when it is refused the rest is not lost and the page says why; the address becomes the new one, and back leads to the list.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Rename a document by its title".
- [ ] **Step 5: Live, lab VM.** A scan called `scan0001.pdf` gets a title, is found by it, keeps its fields, and is not asked to be checked again.

### Task 6: The words, the phone, and what goes

**Files:** `resources.documents.ts`, every string of the area in the cockpit and in Aura's own prompts that says "Controparte" or "Tag" to a person; `docs/superpowers/verification/<date>-documents-2-the-page.md`, `prd.md` §11, `ROADMAP.md`.

- [ ] **Step 1: Failing test.** No string of the area, in either language, has "Controparte", "Counterparty", "indicizzazione", "indexing", "suggeriment", "Inbox"; every key of the area is used.
- [ ] **Step 2: Implement.** Dead files, props, filters, routes and words go in this commit; `knip` and the dead-code gates are green.
- [ ] **Step 3: The phone and the two themes,** screen by screen, beside Muse's: every control at least 44 px, one scroll bar at a time, no line broken in four. Pictures attached to the result, none in the repository.
- [ ] **Step 4: Final review** (opus) of the whole branch, one fix wave, the cockpit rebuilt, the push, the CI green on its SHA.
- [ ] **Step 5: Clean.** The papers and their labels are removed; the plan's row leaves the roadmap with what it owes, and the plan file goes.
