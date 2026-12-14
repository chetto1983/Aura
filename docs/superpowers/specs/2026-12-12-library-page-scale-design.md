# The document library at 100,000 documents

Proposed on 2026-12-12. The numbers are from the bench described under "Measured"; everything else
is a reading of the code and is marked as expected where it predicts a gain.

## Intent

Aura is sold to companies whose library can hold 100,000 documents and 5,000 counterparties. At that
size the Documenti page is slow: it opens in 1.3 s, the inbox takes 3.8 s, and a content search for
a common phrase took 25 s on the bench. The page has to stay quick at that size, and its counts have
to stay exact.

## Agreed with the operator, 2026-12-12

- The size to design for is 100,000 documents and 5,000 counterparties, not the lab VM.
- ArcadeDB keeps its 3 GB, with no `-Xmx`. Its page cache is set to 1,024 MB (added the same day,
  after plan 1 measured it).
- The content search is part of this work.
- Approach B: the database's own facets first, then the causes, in four small plans, each checked
  live before the next one starts.
- The counterparty list stays complete, and the content search keeps finding the exact phrase.
- After plan 4, the document search is measured for correctness with EnterpriseRAG-Bench
  (arXiv 2605.05253), 10 questions first. These four plans measure only speed.

## Goals

- The same rows, order, totals and counts as today, in every view.
- A filter is counted once. Turning a page or changing the sort does not count again.
- What a document is (its file type, whether it was reviewed) is stored on it, not worked out again
  for every document at every request.
- One content search per page request, not three.

## Non-goals

- Cursor paging. Jumping to the middle of the list stays a page number, at about 0.8 s for its rows.
- Faster filters that are already quick: a small counterparty was 0.15 s and may become 0.21 s.
- Approximate or shortened counts. Clearing a field on a whole filter reads the values to remove
  from the counts (`web/src/documents/bulkModel.ts`, `heldInFacets`), so a shortened list would
  leave values behind and say nothing.
- Retrieval for the agent's `document_search`, which does not use this page's queries. Its listing
  without a query and its note filter do, and change only where this document says so.

## Measured

ArcadeDB 26.12.1 native, 3 GB container, an ordinary tenant user: 100,000 to 104,000 documents,
5,000 counterparties, 200 tags, 25 types, 200,000 passages. Medians, one user, the real
`docfields.Store` against the same store reading `FACETS` in one statement with the rows.

| View | Today | With FACETS |
|---|---|---|
| Opening ("documents") | 1,272 ms | 499 ms |
| All files | 1,227 ms | 373 ms |
| Sorted by name | 1,647 ms | 533 ms |
| Page in the middle | 2,060 ms | 1,006 ms |
| Inbox | 3,764 ms | 2,397 ms |
| Needs review | 462 ms | 216 ms |
| No counterparty | 613 ms | 192 ms |
| Duplicates only | 853 ms | 357 ms |
| One type | 252 ms | 133 ms |
| A large counterparty | 255 ms | 86 ms |
| A small counterparty (2 documents) | 152 ms | 207 ms |
| Tag and period | 196 ms | 96 ms |
| Name search | 104 ms | 48 ms |
| Content, a common phrase (6,478 documents) | 25,484 ms | 17,145 ms |
| Content, a rare code | 11 ms | 7 ms |

Counts, totals and order were identical in every view. On the opening, reading the rows alone takes
263 ms, and 126 ms without the file-type filter. Creating the three indexes over the 100,000
documents took about 2 s.

**What this does not prove:**

- The content figures come from texts with about 52 distinct words, so nearly every passage holds
  every word. They show where the time goes, not what a customer would wait.
- Writes with the indexes in place, 20 people at once and reads while an index is built were
  measured later the same day, with plan 1:
  [the verification file](../verification/2026-12-12-library-facets.md).
- No browser was measured, only the store.

## Where the time goes today

- **Counting reads every match.** `libraryCounts` (`internal/docfields/library.go`) fetches three
  properties of every document the filter admits and counts them in Go, at every page.
- **Opening the page is two full lists.** `DocumentsWorkspace.tsx` runs a second one, with its own
  counts, only for the number beside "Suggerimenti". `DocumentsOverview.tsx` and `ListsPage.tsx` do
  the same for a total.
- **Opening a document reads the list again** to find the previous and the next one
  (`documentNeighbors.ts`). From a copied link it reads every page until it finds the document: up
  to 2,000 lists at 50 documents a page.
- **The file type is worked out from the name**: 37 `LIKE '%.ext'` for each document under the
  default filter, "documents".
- **The inbox is a `NOT IN`** over every reviewed record, twice per page.
- **A content search runs three times**: for the counts, for the rows and for the passages shown.
  ArcadeDB's index keeps no word positions, so it checks a phrase by re-reading every passage that
  holds all its words (arcadedb-docs, full-text-index).

## LibreChat / Hermes

- **LibreChat** (`0587a819`), `packages/data-schemas/src/methods/file.ts`, `listFilesPage`:
  `includeFacets = !cursor` and `includeTotal = !cursor`. Counts come with the first page only.
  Aura takes this. Its tag counters kept by `$inc` (`conversationTag.ts`) are not taken: they cannot
  answer under a filter, and nothing corrects one that drifts.
- **Hermes** (`0f229601e3`), `apps/desktop/src/app/capabilities/catalog/catalog-query.ts`: counts
  about 100,000 entries in the client, memoized, and shows the most used values only. Not taken:
  the bulk clear needs every value, and the library lives on the server.

## Approaches

| | What | For | Against |
|---|---|---|---|
| A. FACETS only | the database counts, nothing else changes | one small plan, gain already measured | inbox and content search stay slow, every page still counts |
| **B. FACETS, then the causes (chosen)** | four small plans | each cause is removed where it arises | more work, and three of the four gains are expected, not measured |
| C. Counters kept by Aura | a stored number per label | instant on the whole library | no answer under a filter, and they drift |

## Design

### Plan 1: the database counts

- `compose.yaml` starts ArcadeDB with `-Darcadedb.columnar.topMax=20000`. The default of 1,000 would
  need five statements for 5,000 counterparties, which measured slower than today.
- `df_type`, `df_counterparty` and `df_tags` are declared on `IndexedDocument` and get a `COLUMNAR`
  index each (`df_tags BY ITEM`), where the triggers' indexes are already created
  (`internal/arcadedb/document_fields_triggers.go`).
- The rows and the three facets come from one statement. The order the server accepts is
  `ORDER BY … FACETS … SKIP … LIMIT`; the manual shows `FACETS` before `ORDER BY`, which answers 400.
- The total is a single-valued facet's buckets, plus its `otherCount`, plus its `missing`. `missing`
  is also the "unassigned" count. The `MISSING` keyword is not used: it would count those twice.
- **An incomplete answer is never shown.** If the statement is refused, or a facet says it is
  unavailable, not exact, or holds an `otherCount` above zero, Aura counts as it does today and
  logs why. This covers an index still being built, more than 20,000 values of one field, and a
  server still running without the new argument.
- `LibraryLists`, which tells the agent the types and tags in use, reads the same counts.

### Plan 2: count once per filter

- `GET /api/documents` takes `counts`: `facets` (the default, so an open tab on the old page keeps
  working), `total`, `only` (the total and no rows), or `none`. Anything else is a 400. `ListQuery`
  carries the same choice. `only` was added while writing plan 2: one row cost more than the count.
- The page asks for `facets` when it does not hold the counts of the current filter, and for `none`
  otherwise. A write from the cockpit, a retry, or coming back to the page counts again. While the
  operator only turns pages, documents the ingest adds meanwhile show up in the rows before they
  show up in the total. A bulk edit is safe from that: the server already compares the count the
  operator confirmed with its own and asks again when they differ. The values to clear come from the
  counts, so selecting the whole filter counts again, and so does that second question.
- The "Suggerimenti" number, the overview's inbox number and the custom-field counts ask for `only`.
  The overview's recent list, the agent's listing and its note filter ask for `total`. Both are a
  `count(*)` under the same filter: it needs no facet, so it has no incomplete answer to handle.
- **Previous and next** come from `GET /api/documents/{id}/neighbors`, with the list's filter and
  sort. It answers the document's position in that list and the ids on either side, or nothing when
  the filter no longer admits the document. Aura first reads the list page the document was opened
  from. Only when the document is not there does it count the documents before it and read the one on
  either side. The order must agree with the list's for equal names, equal dates and documents with
  no date. (Amended while writing plan 2: "two reads, wherever the document is" was three times
  today's work for the usual case, and 20 people waited 31 s instead of 10.)
  `documentNeighbors.ts` stops paging through the list.
- The counterparty menu draws every label. Plan 2 measures opening it with 5,000 in a real browser.
  If it takes more than 200 ms, it draws only the rows in view; the list and its search stay
  complete.

### Plan 3: store what a document is

- `IndexedDocument` gets two properties: the lower-cased last extension of its file name, and the
  date it was reviewed, copied from `DocumentFields.reviewed_at` as the other `df_*` are.
- The extension is stored, not the category. `fileTypeGroups` in Go stays the only table that says
  what a spreadsheet is, and changing it needs no rewrite of the library. A renamed file gets its
  new extension.
- Aura's triggers write both, not the ingest. Documents already indexed are completed without
  reading their files again, so nothing is billed twice.
- The review date fits the existing projection. The extension does not, for two reasons. It comes
  from the document's own row, and the existing stamp writes a row once, so a rename would leave the
  old extension. It gets a trigger of its own, which writes whenever the stored extension differs
  from the file name's.
- The completion of old documents walks `IndexedDocument`, not only `DocumentFields`: a document
  nobody ever labelled has no record there, and today's re-stamp never reaches it.
- The file-type filter becomes a list of extensions, the inbox "has no review date".
- **The first opening after the update does not wait for old documents to be completed.** Today a
  change of the triggers re-stamps every record before the first request is answered, which at this
  size would be minutes.
- **A library says when it is complete.** The triggers go in first, so a document that arrives or
  changes meanwhile is already right. Then the old ones are completed in batches, and only at the
  end one mark is written in that library's database, naming the version of the triggers. Without
  the mark for the current version, the filters use today's form, so a reviewed document never
  shows up in the inbox and no file goes missing from its type. An interrupted completion resumes.

### Plan 4: one content search per request

- It starts by measuring today's search again on texts with a natural vocabulary.
- The phrase is searched once per request. That one reading gives the matching documents and each
  one's best passage. The rows and the counts are then restricted to those documents.
- Two ways to pass them on are compared on the bench: the list of keys as a parameter, or one
  statement that keeps the matches inside the database. The faster one ships.
- Which documents are found does not change: `library_phrase_integration_test.go` passes untouched.
- If a common phrase still takes more than 2 s on natural texts, the work stops there and the
  operator decides between keeping the exact phrase as the default and matching all the words.

**Measured and decided on 2026-12-14.** The search was measured on 100,000 real documents of
EnterpriseRAG-Bench (110,373 passages; [the verification file](../verification/2026-12-14-library-content-search.md)):

- One search of a common phrase costs 5.6 s ("next steps", 27,331 documents) to 8.5 s ("the
  customer"), and matching all the words instead does not bring it under 2 s either (15 s against 29
  s on the generated text). ArcadeDB 26.12.1 stores no word positions, so it checks a phrase by
  re-reading every passage that holds its words. Asking only for the best matches by relevance does
  not help a phrase (5.5 s for 200 passages), only a single word (12 ms).
- Of the two ways to pass the matches on, the keys as a parameter win: 0.02 to 1.5 s for the page
  and its counts, against 0.4 to 22 s for a `LET` kept inside the statement. Rows, totals and
  counts were the same as today in all eight searches.
- The same reading, ordered by relevance, gives each document's best passage. The page's passages
  are then read by their record id in about 5 ms, the same passages as today, and today's second
  search (0.4 to 11 s) goes.
- The operator kept the exact phrase and the exact counts, and chose the keys as a parameter. Aura
  also keeps a search's matches for a few minutes, so a page turn, the neighbours and the counts do
  not search again. The 2 s target is not met on the first search of a common phrase: that waits
  for ArcadeDB's positional postings (ArcadeData/arcadedb#13972, written by #13976), after 27.2.1.

What this does not establish: the documents are English and synthetic (one software company),
their labels are generated, and passages are cut about as the ingest cuts them; one person was
timed, on the development host. A word found in most of the library stays slow even from memory:
"thanks", 70,550 keys, costs 4.5 s for the page and its counts.

## Acceptance

Measured on the same bench before and after each plan, at 100,000 documents, one user, medians. The
bench is run by hand. CI gets no time limits, because its machines are shared.

| | Today | Target |
|---|---|---|
| Opening the page | 1.3 s, twice | 0.6 s, plus one total |
| Turning a page or changing the sort | 1.3 to 1.6 s | 0.4 s |
| Inbox | 3.8 s | 0.6 s |
| Previous and next | at least one full list | 0.6 s; in the middle of the list, what that page costs (1.6 s at 128,000 documents). From a copied link, 1 s once plan 3 is in |
| Content, a common phrase on natural texts | measured first in plan 4 | half, and under 2 s |

- Every view of the table above gives the same rows, order, total and counts as before the plan.
- Plan 1 also measures at 100,000 documents: one edit, an edit of 500 documents and 100 new
  documents with the indexes in place; 20 people opening the page at once; reads while the indexes
  are built; ArcadeDB's peak memory under 3 GB. An edit of 500 documents may cost at most a quarter
  more than today's 769 ms. If it costs more, or if 20 people wait longer than today, the plan stops
  and the operator is told.
- Each plan has integration tests against a real ArcadeDB, including the case in which Aura has to
  count by itself.
- Each plan ends on the lab VM, driven through the cockpit and, where the agent is affected, through
  the agent, with its file in `docs/superpowers/verification/` and a dated paragraph in prd.md §11.

## Left to the builder

- The names of the new properties and fields, and how the counts are held in the page's cache.
- How plan 3 completes old documents in the background, within the rule above.

## My calls, to check while reading

- The targets in the acceptance table and the 200 ms for the menu.
- A total that may lag the ingest while the operator only turns pages.
- The bench stays outside the repository. Each verification file says how its library was built.
