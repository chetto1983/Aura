# A document filter counted once, at 128,000 documents and on the lab VM

Part 2 of [the library page at scale](../specs/2026-12-12-library-page-scale-design.md), by
[its plan](../plans/2026-12-12-library-count-once.md), Task 1. Measured on 2026-12-13: the bench on
the development host, then the lab VM on `e93e3a832`.

**Verdict: Task 1 passes its gate.** In every view each `counts` mode answers what the full answer
holds. Turning a page of the default view drops from 0.65 to 0.36 s, under the 0.4 s limit by a
thin margin. On the VM the cockpit asks `counts=none` when it turns a page, changes the sort or the
page size, and counts again on a new filter, after a write and when the whole filter is selected.
Under a crowd no gain was measured: see "20 people" below.

## Setup

- **Host and server.** As in [part 1](2026-12-12-library-facets.md): i7-11850H, WSL2,
  `arcadedb:26.12.1-native`, `--memory 3g`, no `-Xmx`, `columnar.topMax=20000`, `maxPageRAM=1024`.
- **Library.** The synthetic library of part 1 after its write rounds: 128,000 documents in all,
  112,673 in the default view, 5,000 counterparties.
- **Compared.** "Before" is `Store.List` with `CountFacets`: what plan 1 shipped, and what every
  request of the page asked until this task. "After" is the mode the page now asks.
- **Code.** `b99a7dcb7` and `44b658458`; the bench test is outside the repo
  (`D:/tmp/library-bench/zz_bench_count_once_test.go`).

## The 15 views, four modes

For each view of part 1, `total` gave the same rows and total as `facets` and no facets; `none`
gave the same rows and no total; `only` gave the same total and no rows. No list fell back to the
scan, and the server logged no OutOfMemory.

## Times, one person

Medians of 7, page size 50.

| What | Before | After |
|---|---|---|
| Default view, page from 50 | 650 ms | 358 ms |
| Default view, page from 100 | 687 ms | 389 ms |
| Default view, page from 50,000 | 1,216 ms | 740 ms |
| Default view, sorted by name | 626 ms | 263 ms |
| All files, page from 50 | 381 ms | 79 ms |
| All files, sorted by name | 462 ms | 107 ms |
| Inbox, page from 50 | 1,998 ms | 1,659 ms |
| Inbox, page from 50,000 | 2,760 ms | 2,027 ms |
| A large counterparty, page from 50 | 118 ms | 106 ms |
| Total of the default view (`only`) | 612 ms | 242 ms |
| Total of the inbox (`only`) | 1,800 ms | 1,466 ms |
| Total of "needs review" (`only`) | 220 ms | 134 ms |
| Overview's six recent ones (`total`) | 602 ms | 552 ms |

The inbox stays near 2 s: its filter is the slow part, which plan 3 addresses.

## 20 people turning pages

Each person reads five random pages of the default view, on a fresh server.

| Run | Before | After |
|---|---|---|
| Plan order (before, then after) | 10.8 s, 0 errors | 13.1 s, 0 errors |
| After, before, after | 11.7 s | 11.7 s, then 13.2 s |
| Before, after, before | 12.9 s, then 16.4 s with 29 timeouts | 14.7 s |
| 10 people: after, before, after | 13.2 s | 10.8 s, 10.4 s |
| 10 people: before, after, before | 7.1 s, 4.5 s | 5.3 s |

**What this shows:** the new mode got no error in 7 runs. The old request got 29 client timeouts
(30 s) in one run, the third in a row on the same server.

**What it does not show:** any gain or loss under a crowd. Every run on a server is slower than the
one before it, whatever the mode, and two servers with the same code differ by 2x. Under load the
sort of the filtered list dominates, and dropping the facets does not change it. A real number
needs each mode alone on a fresh server, with nothing else running on the host.

## The lab VM

`e93e3a832`, applied by the cockpit's updater. The checks used 60 documents named
`aura-misura-cnt-NN.md`: 30 of type "[aura-misura] Bolla" and 30 "Scheda", with every third one
tagged "[aura-misura] archivio". Two more arrived during the run.

**API, nine views** (mine, its third page, by name, a type, a tag, the default view, the inbox,
"needs review", a search): `none`, `total` and `only` each matched the full answer, `counts=facets`
equalled no `counts`, and `counts=some` was a 400. Each answer took 8 to 30 ms.

**Cockpit, in the operator's Chrome after a fresh load,** reading the requests in the network list:

- **Turning pages, changing the sort or the page size** asked `counts=none`. The heading kept
  "60 documenti", the footer read "51–60 di 60", and the Type menu kept Bolla 30 and Scheda 30.
- **A new filter asked `counts=facets`.** So did going back to an earlier one, whose counts the page
  had dropped.
- **A document uploaded during the run** reached the page by itself: the upload watcher marks the
  list stale, and the next read counted 62.
- **Selecting the whole filter counted again.** After the page had read 62, one document was
  retyped through the API, so the page could not know. "Seleziona tutti i 62 del filtro" sent
  `counts=facets`, and the bulk menu then read Scheda "su 29 di 62". "Nessun tipo" on the 62 left
  all 62 without a type, the retyped one included (checked through the API).
- **The selection bar's buttons** keep light text on a dark background under the pointer: the
  plan-1 fix `a81ebbc32` holds.

**The agent,** asked how many documents' names contain "aura-misura-cnt", answered 62 and checked
the gaps by hand: it has no filter by name, and said so. Asked for the documents with a note about
"conteggio unico", it called `document_search {"note": "conteggio unico"}` and named the only one.
It then called `document_search` with the archivio tag.

**One extra turn** was sent by mistake with the text "x". It was deleted with the others.

**Cleanup.** The test conversations, the 62 documents and the six labels were deleted.
The library's total is back to 1. After the purge, six of the documents stayed in the list for a
few minutes while the server already answered "gone" for them. That lag predates this task and is
not measured here.

## Task 2: previous and next without paging through the list

`GET /api/documents/{id}/neighbors` answers with a document's position and the ids beside it. It
reads the page the document was opened from first, and looks for the document's own place in the
list only when it is not there. Code: `97b8ef027`.

### On the bench, twice

`TestNeighborsBench` checks positions 0, 49, 50, the middle and the last in the default view, all
files and the inbox, opened from their page and from a page far away. Each answer is compared with
the list. `TestNeighborsSorts` checks four places in six orders, and `TestNeighborsCrowd` has 20
people opening documents at once. The library is the 128,000-document one of the earlier runs.

**First, on `97b8ef027` alone (2026-12-13):** every position was right, but two of the plan's
gates were missed.
- **From its page,** the top of the list cost 0.30 to 0.34 s against 0.65 to 0.82 s for one list,
  but the middle cost 1.39 s against 1.29, and the last 1.18 s against 0.99.
- **The own place alone took 1.08 to 1.52 s** in the default view, over the 1.2 s gate. In the inbox
  it took 5 to 9 s.
- **20 people at once:** median 9.2 s, no error, no wrong answer.

The operator then had plan 3 done first, which stores a document's extension and review date. The
task was not reverted.

**Again, on `abe113698`, with plan 3's stored values (2026-12-13, a fresh copy, completed first):**
- **Every answer is right:** the 15 positions and the 24 places in six orders.
- **From its page:** 57 to 487 ms, against 360 to 931 ms for one list on the same code. The page's
  way is now cheaper everywhere.
- **The own place alone:** 0.31 to 0.36 s in the default view, and 0.09 to 0.36 s in the six orders.
- **From far away:** 0.27 to 0.97 s.
- **20 people at once:** median 2.1 s, p95 2.5 s, no error, no wrong answer.

**After the fix wave (`a8959dc06`), on the same completed copy:** every answer is still right. The
own place takes 0.33 to 0.52 s in the default view and 0.11 to 0.41 s in the other orders; from its
page 44 to 674 ms. The fix wave compares `indexed_at` in an explicit UTC zone. This run is not a
clean comparison with the one above: the first opening took 5.4 s, and the container reached its
memory limit 4,356 times in the first test, with no process killed.

During the completion before these readings, the container reached its memory limit 523 times. The
kernel reclaimed memory each time, and no process was killed. The earlier runs of plan 3 did not
record this counter.

**How many requests.** From its page, a document's neighbours take one request to the database, and
from far away five. A content search adds one: it reads the database's types first, so it takes
two and six.

### On the lab VM

On `17c532238`, which holds this task and plan 3. 60 `[aura-misura]` documents were indexed in
48 s, and 10 of them were reviewed.
- **Crossing a page's edge.** In the operator's Chrome, sorted by name, `p3-51` was opened from page
  2 of all files. ← led to `p3-50`, on page 1, then → to 51 and 52. The buttons went from 52 back to
  49 and forward again to 51.
- **Three reviews in a row.** In the inbox, "Rivisto, salva e avanti" on `p3-02` led to 03, then 04,
  then 05. Each reviewed document left the list.
- **A copied link whose sort was changed by hand.** `p3-05`'s link with `sort=-file_name`, opened in
  a new tab, asked `/neighbors` once and got 200. ← led to `p3-06`, the next one up, since 01 to 04
  were reviewed.
- **Every document against the list, by the API.** Four views (all files, all files in the inbox,
  documents, text in the inbox), in three orders each (name both ways, newest first). For each
  document, the neighbours were asked with no page, so past position 50 they came from far away.
  That made 522 checks with 0 differences. The inbox held 47 and its text 22, as the reviews make.
- **A cleared field is null.** `p3-06` got a counterparty through the document's own edit, and
  `p3-07` through the bulk edit. Both were then cleared the same ways. `counterparty`,
  `counterparty_ok` and their `df_` copies on the document went back to null, not `""`. In the whole
  VM database no type, counterparty or document date, nor their `_ok` and `df_` copies, holds `""`.
  The code writes null for an empty value (`orNil`, `internal/docfields/script.go`).
- **Logs.** Nothing from the library or ArcadeDB.
- **Cleanup.** The documents and the test counterparty were deleted. The library is back to one
  document, with no record left in the bin.

## Task 3: the counterparty menu with 5,000 names

Measured on 2026-12-13 in headless Chromium on the development host (i7-11850H), with the built
cockpit and its API mocked by Playwright. There were 5,000 counterparties with Italian company
names and their counts. Each case was timed ten times, from the click to the first frame with rows
drawn, and the median is reported. A screenshot of each case shows the rows.

| Case | Before | After `2f270c328` |
|---|---|---|
| Opening the filter's menu | 1,527 ms | 49 ms |
| One letter typed in its search | 120 ms | 23 ms |
| The same menu in the bar shown while documents are selected | 581 ms | 37 ms |
| The Counterparties page of Organizzazione, only reported | 1,491 ms | 2,088 ms, unchanged code |

Two of the first three cases were over the plan's 200 ms, so the menu now draws only the rows in
view: 13 rows in the page instead of 5,001, in both menus. The list stays complete, and so do its
counts. The search finds names that are not drawn, and a ticked name stays ticked after scrolling
away and back. The list is one Tab stop: the arrow keys, Home, End and the page keys reach rows that
are not drawn. Each row tells a screen reader its place and the list's size.

**On the lab VM** (`ff3e2b952`, which holds the fix wave), with 300 `[aura-misura]` counterparties
created through the API:
- **Opening.** In the operator's Chrome the filter's menu opened with 13 rows drawn out of 301, in a
  `role="list"` with one Tab stop.
- **Keys.** End moved the focus to row 301 and Home back to row 1, still with 13 rows drawn.
- **Search.** "cp-250", a name never drawn, gave "Non assegnata" and `cp-250`. Ticking it applied
  the filter: 0 documents, and the chip named it.
- **Scrolling.** With the search cleared, the list scrolled to the bottom and back to row 248. There
  `cp-250` was still ticked, with 20 rows drawn.
- **Cleanup.** The 300 counterparties were deleted. After a reload the menu held "Non assegnata"
  alone.

**Names cut to one line.** The operator saw it on the VM: the menu, 320 px wide, cut "aura-misura-cp-250
Ditta Prova" at "Ditta Pr…". The cut predated Task 3. Both menus are now 384 px wide, never wider than
the screen. A name wraps onto two lines inside the same 44 px row and shows whole under the pointer
(`cba3e8853`, `13742311b`). In the browser two lines take 38.75 px, which leaves a gap between one name
and the next. The filter's menu still opens in 28 ms with 5,000 names.
On the lab VM (`d02e5635f`), with 60 `[aura-misura]` counterparties of short and very long names,
the names read on two lines with a gap between rows. Those over two lines end in "…", and every
row's `title` holds the whole name. The 60 were deleted afterwards.

The selection bar's menu was not opened on the VM: it needs a document selected, and the VM's only
document is the operator's.

The Organizzazione page still draws all 5,000 rows and opens in about 1.5 to 2 s. The spec promises
nothing for it, so the operator decides. Its two medians differ by noise: its code did not change.

## The final review

The whole-plan review found no Critical or Important finding and 20 minors. With the minors left
from the three tasks, all were fixed in `7b89a8c31` (Go) and `a8959dc06` (web). The ones a person
would notice:
- **Error messages no longer carry the database's detail.** A refused query could quote the search
  into the error the page shows and into the agent's log. The list, the neighbours and the bulk
  selection now return the error without its detail.
- **The page no longer re-sends a read the database refused** for lack of memory: "Riprova" is
  there for that.
- **A whole-filter selection that is cleared and made again** while the first count fails no
  longer reverts to the old one.
- **A page turn during select-all** reads the counts again instead of falling back silently.

A scoped re-review approved the fixes. Its one open minor, a test for the error scrubbing on each
of the three paths, goes with plan 4, which changes the list's search.

## Not proven here

- Whether a crowd turns pages faster (see above).
- A page size the menu does not offer: `limit=10` in a copied link makes the page settle on 50,
  and the two first reads both count. This was seen once.
- Step 8's fourth case, a label deleted in another tab while the operator turns pages, was reasoned
  through, not run.
- **Task 2's single list baseline.** The second bench compares against a list on the same code,
  which already reads the stored values. Today's list before plan 3 is in the first bench.
- **A whole-filter edit uses the counts read when the filter was selected.** A value added between
  that moment and Apply is not removed: by the operator in another tab, or by the background pass
  that suggests types. A change in the number of documents is caught (409 and a new read); a change
  of values alone is not. Accepted: the result shows on the page.
- **The menu on a real machine and with a screen reader.** Task 3 was timed in headless Chromium
  with a mocked API, which leaves out the time to fetch the 5,000 names. No screen reader was run:
  only the attributes are tested.
- **The memory limit reached during a run.** Two runs recorded it, and nothing measures whether it
  slows the page.
- **A flaky first test under a full web run.** The fixer saw a cold first test time out about one
  run in two when the whole documents folder ran together. Each file passed alone. CI decides.
