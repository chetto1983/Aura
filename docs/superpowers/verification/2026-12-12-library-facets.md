# Library counts from the database, at 100,000 documents

Part 1 of [the library page at scale](../specs/2026-12-12-library-page-scale-design.md), by
[its plan](../plans/2026-12-12-library-facets.md). Measured on 2026-12-12 on the development host;
the lab VM's run is at the end.

**Verdict: the gate passes, with one setting the plan did not have.** Every view gives the same
answer as before, the page opens in 0.51 s instead of 1.36 s, and 20 people at once get an answer
where the code before it failed every request. It needs ArcadeDB's page cache at 1,024 MB
(`-Darcadedb.maxPageRAM=1024`, approved by the operator the same day), inside the same 3 GB.

## Setup

- **Host.** i7-11850H, 16 logical CPUs, WSL2. Other sessions ran single Go tests at times and the
  lab VM was on, so one timing can be 20-30% off.
- **Server.** The pinned `arcadedb:26.12.1-native`, `--memory 3g`, compose's arguments, no `-Xmx`.
  Its heap may reach 2.40 GB.
- **Library.** Synthetic: 100,000 documents, 5,000 counterparties, 25 types, 200 tags, two passages
  each, vectors stored but not indexed. One ordinary tenant user. The write rounds added documents,
  so the "used" library holds 124,000.
- **Compared.** "Before" is the counts read from every row, plus the page query. "Now" is the real
  `docfields.Store.List`. Both end with the same rows, fields and passages.
- **Client timeout.** 30 s for the runs with several people, as in production.

## The 15 views, 104,000 documents, 1,024 MB cache

Medians of 5. Totals, counts, rows and order were equal in every view, every facet came from the
index, and no list fell back to the scan.

| View | Before | Now |
|---|---|---|
| Opening ("documents") | 1,365 ms | 507 ms |
| All files | 959 ms | 325 ms |
| Sorted by name | 1,653 ms | 493 ms |
| Page in the middle | 2,006 ms | 902 ms |
| Inbox | 3,435 ms | 1,264 ms |
| Needs review | 376 ms | 240 ms |
| No counterparty | 295 ms | 222 ms |
| Duplicates only | 942 ms | 300 ms |
| One type | 286 ms | 146 ms |
| A large counterparty | 270 ms | 115 ms |
| A small counterparty | 177 ms | 95 ms |
| Tag and period | 103 ms | 50 ms |
| Name search | 96 ms | 55 ms |
| Content, a common phrase | 20,036 ms | 13,711 ms |
| Content, a rare code | 12 ms | 8 ms |

## Writes, without and with the three indexes

Six alternating rounds, each 500 single edits, 20 edits of 500 documents, 40 batches of 100 new
documents.

| | Without | With |
|---|---|---|
| An edit of 500 documents, the six medians | 961, 973, 523, 960, 487, 847 ms | 663, 1,228, 546, 660, 578, 730 ms |
| Their mean | 792 ms | 734 ms |
| One edit | 2.1 to 4.9 ms | 1.9 to 4.8 ms |

The rounds differ among themselves more than the two columns do, so this says "no visible cost",
not "faster". Right after each of six edits of 500 documents, the list was equal to the scan.

## Several people at once, and the page cache

The first run, with the cache at its default, stopped here. With 10 people on the code before this
change, the server ran out of heap (`OutOfMemoryError`).

- **An `-Xmx` does not help.** At 1 GB and 1.5 GB both versions failed most requests.
- **The cause is the page cache.** Unset, it is a quarter of the heap, about 600 MB, and the used
  library's `IndexedDocument` is 704 MB. Each opening then reads the documents from disk again and
  leaves the garbage of it in the heap.
- **Upstream says the same.** ArcadeData/arcadedb#9168 advises 40-50% of the heap when the database
  is larger than the cache. There is one cache per server, not one per database.

The new code on the used library, 124,000 documents:

| Page cache | One person | 10 people | 20 people | Peak memory |
|---|---|---|---|---|
| 600 MB | 2,027 ms | 13.7 s | 17.8 s | 3.28 GB |
| 900 MB | 613 ms | 5.6 s | 10.6 s | 2.40 GB |
| 1,200 MB | 575 ms | 5.1 s | 10.3 s | 2.67 GB |

20 people at once, 104,000 documents, cache at 1,024 MB:

| | Result | Peak memory |
|---|---|---|
| Before | 100 requests of 100 failed at 30 s | 3.29 GB |
| Now | no error, median 11.2 s | 2.69 GB |
| Now, with the indexes missing at the start | no error, no scan, first page 9.0 s | 2.67 GB |

The highest peak of the whole run at 1,024 MB was 2.92 GB, after the write rounds. No container was
killed.

## Backup and restore

The bench database, backed up (673 MB) and restored under another name in 15 s: on the first read,
totals, counts and rows were equal to the source's, from the index.

## What this does not prove

- The documents are synthetic, with few distinct words. The two content rows show where the time
  goes, not what a customer would wait.
- 20 people opening at the same instant still wait about 11 s. Plans 2 and 3 are meant to stop the
  page from reading every document at each opening.
- Beyond about 150,000 to 180,000 documents (an estimate from the sizes, not a run), the documents
  outgrow the 1,024 MB cache too, and the slowdown comes back.
- The effect of the larger cache on long-term memory and ingestion under load was not measured.
- One machine, no browser timing.
