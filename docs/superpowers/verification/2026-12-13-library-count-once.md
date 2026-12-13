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

## Not proven here

- Whether a crowd turns pages faster (see above).
- A page size the menu does not offer: `limit=10` in a copied link makes the page settle on 50,
  and the two first reads both count. This was seen once.
- Step 8's fourth case, a label deleted in another tab while the operator turns pages, was reasoned
  through, not run.
- Task 2 (previous and next) and Task 3 (the counterparty menu) have not started.
