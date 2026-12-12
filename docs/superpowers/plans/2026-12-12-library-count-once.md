# Count once per filter: implementation plan (part 2 of 4)

> **For agentic workers:** REQUIRED SUB-SKILL: use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** the Documenti page counts a filter once and then only reads rows, and opening a document
finds the previous and the next one without paging through the list.

**Architecture:** `GET /api/documents` takes `counts`, which says how much of the counting the
caller needs. The page keeps the counts of the current filter in its query cache and asks for rows
alone while the operator turns pages or changes the sort. `GET /api/documents/{id}/neighbors` reads
the list page the document was opened from, and only when the document is not there looks it up by
its own place in the order.

**Tech Stack:** Go (`internal/docfields`, `internal/agui`, `internal/agent/tools`), React with
TanStack Query, ArcadeDB 26.12.1 native.

**Spec:** [`specs/2026-12-12-library-page-scale-design.md`](../specs/2026-12-12-library-page-scale-design.md),
"Plan 2: count once per filter" and "Acceptance". Plan 3 is written after this one has run on the VM.

## Global Constraints

- The same rows, order, total and counts as today, in every view. A count that is not complete is
  never shown.
- `counts` has four values, exactly: `facets` (the default when it is absent, so a tab still open on
  the old page works), `total`, `only`, `none`. Anything else is a 400.
- The counterparty list stays complete: no shortened menu and no shortened count.
- Nothing changes in `compose.yaml`, in the database's indexes or in the triggers.
- Logs and error messages carry no search text, document, label or person.
- Files ≤600 LOC. Go runs in WSL, only the touched packages. Web commands run on Windows from
  `D:\Aura\web` (capital `D`), on the touched spec files.
- Text the person reads goes through i18n, in Italian and English.

## Review Focus

1. The whole filter is selected after pages were turned for a while, and "no type" is applied: the
   values to remove come from counts read at the moment of the selection, not from old ones
   (Task 1, step 6).
2. The server says the number changed (409) and the operator confirms the new one: the values to
   remove are read again before the second confirmation (Task 1, step 6).
3. "Reviewed, save and next" in the inbox: each document leaves the list, so the next one sits one
   place earlier than its address says, also on the edge of a page (Task 2, steps 1 and 3).
4. Documents with the same name, the same date or no date, and names with accents, capitals or
   emoji: the position agrees with the list (Task 2, step 1).
5. The database has no memory left: the person gets an error to retry, not a heavier request on top
   (Task 1, step 2).

## Measured before writing

On the bench of plan 1, 2026-12-12: 128,000 synthetic documents, the shipped settings, medians.

| What | Time |
|---|---|
| Opening, rows and facets | 670 ms |
| Opening, `count(*)` alone | 290 ms |
| Opening, rows alone (50, or 1) | 546 ms, 487 ms |
| Inbox: rows and facets, `count(*)` alone, 1 row alone | 2,467 ms, 1,492 ms, 2,280 ms |
| All files: rows and facets, `count(*)` alone, rows alone | 475 ms, 0.6 ms, 93 ms |
| Neighbours from the list's page, near the top | 0.3 s (one list today: 0.8 s) |
| Neighbours from the list's page, in the middle | 1.6 s (one list today: 1.7 s) |
| Neighbours from the document's own place, three reads | 0.8 to 1.0 s anywhere; inbox 4.4 to 5.7 s |
| 20 people finding neighbours at once, from the page | 6.1 s, no error (one list today: 10.3 s) |
| 20 people finding neighbours at once, from the own place | 31 s, no error |

Three forms were tried and dropped:

- **The plain "comes before this one" condition on `indexed_at`.** The planner turns
  `indexed_at > x OR (indexed_at = x AND source_key < k)`, next to the file-type filter's 37
  alternatives, into one read of the date index per combination. The count alone took 28 s in the
  middle of the list. With `indexed_at.format('yyyy-MM-dd HH:mm:ss.SSS')` in place of the column it
  does not use that index, and takes 0.3 s.
- **One statement that keeps the filtered list in a `LET`.** 0.9 s for one person and 2 s in the
  inbox, but with 10 and 20 people the server ran out of memory and answered nobody.
- **The own place for every document.** Correct everywhere, but three times the work of today's
  request when many people open documents.

The position counted this way was right for each of 20 documents with hard names, ties and missing
dates, in all six orders.

## Decisions taken while writing this plan

- **`only` is added to the spec's three values:** the total and no rows. The number beside
  "Suggerimenti", the inbox number of the overview and the custom-field counts use no row, and one
  row costs more than the count.
- **`none` leaves `total` and `facets` out of the answer.** A zero there would be a false count.
- **Every page change stays one request.** The first page of a filter brings its counts with it.
- **What makes the page count again** is the query cache's own mark: every write in the cockpit
  already invalidates `['documents', identity]`. Leaving the page drops the counts.
- **Selecting the whole filter counts again.** Counts now live longer than one page, and clearing a
  field on a whole filter removes exactly the values the counts name.
- **Only a 400 falls back to the scan.** It is how the server refuses a `FACETS` it cannot serve. A
  500 or a 503 is returned as an error: on the bench they meant "no memory left", and the scan needs
  more. This replaces "any `ServerError` falls back" of plan 1.
- **A neighbour is taken from the list's page only when its own neighbours are in view too.** The
  page is read two documents wider on each side; a document on the very edge goes to the second way.
- **Neighbours reach 0.6 s from the own place only with plan 3**, which makes the filter cheap.
  Until then a copied link costs about 1 s, and 5 s in the inbox. Today it costs a list for every
  page before the document.
- **Cursor paging was already excluded by the spec.** Neighbours in the middle of the list keep
  costing what that page costs.
- **LibreChat / Hermes** (`0587a819`, `0f229601e3`): both draw long lists with
  `@tanstack/react-virtual` (MIT, released 2026-12-10). If Task 3 needs one, it is that.

## File structure

| File | Responsibility |
|---|---|
| `internal/docfields/library_page.go` (new) | what one list request reads, by its `Counts` |
| `internal/docfields/library_counts.go` | the fallback only on a 400, and `countOnly` |
| `internal/docfields/neighbors.go` (new) | a document's position and the ids beside it |
| `internal/docfields/library.go`, `library_query.go` | `ListQuery.Counts`, its parsing; `List` moves out |
| `internal/agui/documents_api.go` | the answer by `counts`, the neighbours route |
| `internal/agent/tools/document_search_list.go`, `document_search_note.go` | ask for `total` |
| `web/src/documents/useLibraryPage.ts` (new) | the rows of a page and the counts of its filter |
| `web/src/documents/documentsApi.ts` | `counts` in the request, `fetchTotal`, `fetchNeighbors` |
| `web/src/documents/documentNeighbors.ts` | from the position to each neighbour's page |
| `web/src/documents/DocumentsWorkspace.tsx`, `DocumentsOverview.tsx`, `ListsPage.tsx`, `useBulkEdit.ts`, `DocumentDetail.tsx` | call them |

Each task ends live: its own bench check, push, the VM, then a stop with the operator.

---

### Task 1: A filter is counted once

**Model:** `opus` for the implementer and for the review: a wrong count is silent, and a bulk edit
removes what the counts name.

**Files:**
- Create: `internal/docfields/library_page.go`, `internal/docfields/library_page_integration_test.go`,
  `web/src/documents/useLibraryPage.ts`, `web/src/documents/useLibraryPage.test.tsx`
- Modify: `internal/docfields/library.go`, `library_query.go`, `library_counts.go`,
  `internal/agui/documents_api.go`, `internal/agent/tools/document_search_list.go`,
  `document_search_note.go`, `web/src/documents/documentsApi.ts`, `DocumentsWorkspace.tsx`,
  `DocumentsOverview.tsx`, `ListsPage.tsx`, `useBulkEdit.ts`
- Test: `internal/docfields/workspace_test.go`, `internal/docfields/library_counts_integration_test.go`,
  `internal/agui/documents_api_test.go`, `internal/agent/tools/document_search_list_test.go`,
  `web/src/documents/DocumentsBulk.test.tsx`, `DocumentsQueryFlow.test.tsx`

**Interfaces, produced:**

```go
// internal/docfields/library_page.go

// CountMode is how much of a result a list counts. The zero value is CountFacets.
type CountMode string

const (
	CountFacets CountMode = ""      // rows, total and facets
	CountTotal  CountMode = "total" // rows and total
	CountOnly   CountMode = "only"  // the total, no rows
	CountNone   CountMode = "none"  // rows alone; Total stays zero and means nothing
)

// ListQuery gains: Counts CountMode
```

```ts
// web/src/documents/documentsApi.ts
export type CountMode = 'facets' | 'total' | 'only' | 'none';
/** What a list request brings: total and facets are absent when the request did not ask. */
export interface DocumentsAnswer {
  readonly rows: readonly DocumentRow[];
  readonly total?: number;
  readonly facets?: Facets;
}
export function fetchDocuments(filter: DocumentsFilter, page: DocumentsPageRequest,
  counts: CountMode, signal?: AbortSignal): Promise<DocumentsAnswer>;
/** fetchTotal is how many documents a filter admits, without reading any. */
export function fetchTotal(filter: DocumentsFilter, signal?: AbortSignal): Promise<number>;

// web/src/documents/useLibraryPage.ts
export interface LibraryPage {
  readonly rows: readonly DocumentRow[];
  readonly total: number;
  readonly facets: Facets;
  readonly isPending: boolean; // also while the filter's counts are missing
  readonly isError: boolean;
  /** recount reads the page and its counts again. */
  readonly recount: () => Promise<void>;
}
export function useLibraryPage(filter: DocumentsFilter, request: DocumentsPageRequest): LibraryPage;
```

- [ ] **Step 1: Each mode against the full answer, test first.**
  `library_page_integration_test.go` (tag `arcadedb_integration`), on `countsLibrary`.
  - `TestListReadsWhatItsCountsAsk`: for no filter, `FileType: "all"`, a type, `Inbox`, `Note`,
    `Search: "a"`, a content search, `Sort: "file_name"` with `Offset: 1, Limit: 2`, and a filter
    that admits nothing. With `CountTotal`: rows and total equal `CountFacets`' ones, facets empty.
    With `CountNone`: the same rows. With `CountOnly`: the same total, `len(Rows) == 0`.
  - `TestListOfNothingIngested`: without the `IndexedDocument` type, each mode answers zero
    documents and no error.

- [ ] **Step 2: Only a refusal falls back, test first.** `library_counts_integration_test.go` keeps
  its three fallback tests. Add `TestLibraryCountsReturnAServerFault`, no build tag, in a new
  `library_counts_test.go` with a fake server (`httptest`) whose first answer is, in turn, a 500
  `Garbage-collected heap size exceeded` and a 503 `Query heap budget exceeded`. Assert that
  `readLibrary` returns the `*arcadedb.ServerError`, that the server got one request, and that
  nothing was logged. A 400 still gives two more requests and one warning.

- [ ] **Step 3: Implement.** `List` moves to `library_page.go`. `CountTotal` runs `count(*)` with the
  filter's predicate, then the page's statement, which is skipped when the total is zero.
  `CountOnly` runs the count alone, and `CountNone` the page alone. `withFields` and `withMatches`
  run whenever there are rows. `ParseListQuery` reads `counts`: `facets` and an absent value are
  `CountFacets`; an unknown value is `ErrInvalid`.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestList|TestLibrary|TestWorkspace'
    ./internal/docfields/` against the local stack → PASS.

- [ ] **Step 4: The HTTP answer and the agent, test first.**
  - `documents_api_test.go`: `counts=none` answers an object whose only key is `rows`; `total` has
    `rows` and `total`; `only` has `total` and `rows: []`; no `counts` has the three keys as today;
    `counts=some` is a 400 and the store is not called.
  - `document_search_list_test.go`: the listing and the note filter ask with `CountTotal`, and
    `matching_documents`, `next_offset` and the abstention on zero are unchanged.
  - Run: `time go test -race -count=1 -run 'TestDocuments|TestDocumentSearch' ./internal/agui/
    ./internal/agent/tools/` → PASS.

- [ ] **Step 5: The page's rows and counts, test first.** `useLibraryPage.test.tsx` renders the
  surface with `renderDocuments`, reading the requests from `stubServer().lists`.
  - Opening asks `counts=facets` once. Next page, previous page, another sort and another page size
    ask `counts=none`, and the total, the footer and the filter menus keep their numbers meanwhile.
  - Another filter asks `facets` again, and going back to the first filter too.
  - A saved edit, a review, a label change and an upload ask `facets` again.
  - Leaving for a document and coming back asks `facets`, and the heading never shows zero
    documents in between.
  - A failed page shows the alert, and "Riprova" asks `facets`.
  - "Suggerimenti", the overview's inbox number and the custom-field counts ask `counts=only`; the
    overview's recent list asks `total`.

- [ ] **Step 6: The whole filter counts again, test first.** `DocumentsBulk.test.tsx`:
  - After turning a page, "select all N in the filter" sends a `facets` request. The server now
    holds a value `t-nuovo` that the first count did not have: "no type" then removes it too.
  - A 409 sends a `facets` request before the dialog shows the new number, and confirming removes
    the values of the second count.

- [ ] **Step 7: Implement `useLibraryPage`.** The counts are their own entry,
  `['documents', identity, 'counts', filter]`, with `gcTime: 0` and no request of its own. The page
  keeps its key `['documents', identity, filter, request]`: its request asks `none` when that entry
  has data and is not invalidated, and otherwise `facets`, then writes the entry. Every existing
  `invalidateQueries(['documents', identity])` therefore makes the next read count, with no change
  at those places. `recount` is that same call.
  - Run on Windows, from `D:\Aura\web`: `npx vitest run src/documents`, `npm run typecheck`,
    `npx oxlint --type-aware --max-warnings=0 src/documents` → PASS, then `npm run build`.

- [ ] **Step 8: The adversarial self-test.** By hand, reported with its output: an old page's request
  (no `counts`) against the new server; the new page against a server that ignores `counts` (it
  answers everything, and the page must still work); two quick filter changes where the first answer
  arrives last; a label deleted in another tab while the operator turns pages.

- [ ] **Step 9: Commit** by pathspec, `internal/webui/dist` included: `Count a document filter once`.
  Then the task review, and one fix round if it opens.

- [ ] **Step 10: Measure, ship, prove it on the VM** (the session that holds the plan).
  - Bench at 100,000 documents, before and after: the 15 views equal, turning a page, changing the
    sort, the three totals, 20 people turning pages at once. **Stop without pushing** if an answer
    differs, if turning a page takes more than 0.4 s on the default view, or if anybody gets an error.
  - Push, all jobs green, the VM updated.
  - In the operator's Chrome, with 60 `[aura-misura]` documents: turn pages, sort, filter, edit one,
    select the whole filter after turning a page and clear its type. The numbers are compared with
    the rows, and the requests' `counts` are read in the network list.
  - Ask the agent to list the test documents and to find them by a note.
  - Delete the test data. Write `docs/superpowers/verification/<date>-library-count-once.md`, then
    **stop with the operator**.

---

### Task 2: Previous and next without paging through the list

**Model:** `opus` for the implementer and for the review.

**Files:**
- Create: `internal/docfields/neighbors.go`, `internal/docfields/neighbors_integration_test.go`
- Modify: `internal/agui/documents_api.go`, `web/src/documents/documentsApi.ts`,
  `documentNeighbors.ts`, `DocumentDetail.tsx`, `documentsTestServer.tsx`
- Test: `internal/agui/documents_api_test.go`, `web/src/documents/documentNeighbors.test.ts`,
  `DocumentDetail.workspace.test.tsx`

**Interfaces:**
- Consumes: `Store.libraryScope`, `listOrder`, `sortColumns`, `ParseListQuery` as they are.
- Produces:

```go
// Neighbors is where a document stands in a list, from zero, and the ids beside it. Position is
// nil when the list does not hold the document.
type Neighbors struct {
	Position *int   `json:"position,omitempty"`
	Previous string `json:"previous,omitempty"`
	Next     string `json:"next,omitempty"`
}

// Neighbors finds the document in the list q asks for. q.Offset and q.Limit name the page it was
// opened from, where it usually still is.
func (s *Store) Neighbors(ctx context.Context, identityID, documentID string, q ListQuery) (Neighbors, error)
```

  Route: `GET /api/documents/{id}/neighbors`, with the list's own query parameters.

- [ ] **Step 1: The position against the list, test first.** `neighbors_integration_test.go`: 20
  documents whose names include `a.pdf` three times, `A.pdf`, `è.pdf`, `é.pdf`, an emoji, `10.pdf`,
  `9.pdf`, `x%.pdf`, `x'.pdf`, with equal `indexed_at` values and a third of them with no date.
  - `TestNeighborsAgreeWithTheList`: for each of the six orders, the default order and the filters
    none, a type and `Inbox`, take the whole list with `Select`'s predicate and the list's order.
    For every document, with `Limit: 5` and `Offset` its own page, then `0`, then a page past the
    end, `Neighbors` equals its index and the ids beside it.
  - `TestNeighborsAfterTheListShrank`: the address says a page the document has left by one place,
    in both directions, also from the first place of that page.
  - `TestNeighborsOfADocumentTheFilterRefuses`: an unknown id, another identity's id, and a document
    reviewed out of the inbox give `Neighbors{}` and no error. So does a library where nothing was
    ingested.

- [ ] **Step 2: Which way answered, test first.** In the same file, count the requests with a
  recording `http.RoundTripper` or the fake the package already has: one request when the document is
  on its page, with its neighbours in view. Five at most when it is not: the page, the document's own
  values under the filter, then the count, the previous and the next one.

- [ ] **Step 3: Implement `Neighbors`.**
  - **The page:** `SELECT search_document_id … SKIP max(offset-2, 0) LIMIT` up to two past the
    page's end. It answers when the document is there and is neither the first row of a window that
    starts after zero, nor the last row of a full window.
  - **The own place:** read `source_key` and the sort column of the document under the list's
    predicate; no row is `Neighbors{}`. Then three reads under the predicate: `count(*)` of the
    documents before it; the first one before it, in the reversed order with `LIMIT 1`; the first one
    after it, in the list's order with `LIMIT 1`.
  - "Before", for a column `c`, its value `v` and the key `k`:

    | Order | `v` is a value | `v` is null |
    |---|---|---|
    | ascending | `c IS NULL OR c < v OR (c = v AND source_key < k)` | `c IS NULL AND source_key < k` |
    | descending | `c > v OR (c = v AND source_key < k)` | `c IS NOT NULL OR (c IS NULL AND source_key < k)` |

    Missing values come first ascending and last descending. "After" is the complement without the
    document. The reversed order is the column's other direction and `source_key DESC`.
  - `indexed_at` is compared, and read, as `indexed_at.format('yyyy-MM-dd HH:mm:ss.SSS')`. The
    comment says why: the plain column makes the planner read the date index once per file extension
    of the filter, 28 s at 128,000 documents.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestNeighbors'
    ./internal/docfields/` → PASS.

- [ ] **Step 4: The route, test first.** `documents_api_test.go`: the identity is the session's, the
  id is the path's, the query reaches the store as the list's does, a bad query is a 400,
  `Neighbors{}` is the body `{}`, and position 0 is written.

- [ ] **Step 5: The page, test first.** `documentNeighbors.test.ts`: one request, whatever the
  position. Position 25 with `limit=25` gives the previous neighbour `offset: 0` and the next one
  `offset: 25`; an answer `{}` gives no neighbours. `DocumentDetail.workspace.test.tsx`: "reviewed,
  save and next" opens the next one and its address holds that neighbour's page.
  `fetchNeighbors` keeps its signature, so `DocumentDetail.tsx` changes only if a test asks for it.

- [ ] **Step 6: The adversarial self-test.** By hand: review ten inbox documents in a row with the
  button and compare the order with the list read before; a content search and a note search as the
  list; a document trashed between the list and its opening.

- [ ] **Step 7: Run both packages** with the tag and the web tests of `src/documents`, build, commit
  by pathspec: `Find a document's neighbours without paging the list`. Then the task review.

- [ ] **Step 8: Measure, ship, prove it on the VM.**
  - Bench: the positions 0, 49, 50, the middle and the last, for the default view, all files and the
    inbox, from their page and from a page far away; 20 people at once. Every answer is compared with
    the list. **Stop without pushing** if one is wrong, if the page's way costs more than one list
    does today, if the own place takes more than 1.2 s on the default view, or if anybody gets an error.
  - Push, all jobs green, the VM updated.
  - In the operator's Chrome, with the test documents: open one from the second page and go through
    the page's edge in both directions, also with the keys; review three inbox documents in a row;
    open a copied link whose sort was changed by hand.
  - Extend the verification file, then **stop with the operator**.

---

### Task 3: Opening the counterparty menu with 5,000 names

**Model:** `sonnet`.

**Files:**
- Modify, only if the measurement asks: `web/src/documents/FieldMenu.tsx`, `BulkBar.tsx`,
  `web/package.json`, `web/package-lock.json`
- Create, only then: `web/src/documents/VirtualRows.tsx`, `VirtualRows.test.tsx`

- [ ] **Step 1: Measure in a real browser.** The built cockpit with its API mocked by Playwright's
  routes, 5,000 counterparties with counts. Ten times each, median, from the click to the first frame
  with the rows drawn (`performance.now()` and two `requestAnimationFrame`): opening the filter's
  menu, typing one letter in its search, opening the same menu in the bar shown while documents are
  selected, opening the Counterparties page of Organizzazione. Report the four numbers.

- [ ] **Step 2: Decide.** At 200 ms or less for the first three, nothing is built: write the numbers
  in the verification file and go to step 5. The Organizzazione page is only reported: the spec
  promises nothing for it, and the operator decides.

- [ ] **Step 3: Draw only the rows in view, test first.** `@tanstack/react-virtual`, pinned like its
  neighbours in `package.json`. One `VirtualRows` for both menus. Tests: with 5,000 labels fewer than
  60 rows are in the page; the search finds a name that was not drawn; a ticked value stays ticked
  after scrolling away and back; Tab and the arrow keys reach rows that were not drawn; each row says
  its place and the list's size to a screen reader (`aria-posinset`, `aria-setsize`).

- [ ] **Step 4: Measure again:** 200 ms or less. Commit by pathspec:
  `Draw only the rows in view of a long label menu`.

- [ ] **Step 5: Close the plan.** Whole-branch review (`opus`), fix wave, push, all jobs green, the
  VM updated and the menu opened there. The verification file gets the final numbers and what they
  do not prove; prd.md §11 its dated paragraph. Then **stop and evaluate with the operator** before
  writing plan 3.
