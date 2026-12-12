# Library counts from the database, at 100,000 documents

Part 1 of [the library page at scale](../specs/2026-12-12-library-page-scale-design.md), by
[its plan](../plans/2026-12-12-library-facets.md). Measured on 2026-12-12 on the development host;
the lab VM's run has its own section below.

**Verdict: the gate passes, with one setting the plan did not have.** Every view gives the same
answer as before, the page opens in 0.51 s instead of 1.36 s, and 20 people at once get an answer
where the code before it failed every request. The setting is ArcadeDB's page cache at 1,024 MB
(`-Darcadedb.maxPageRAM=1024`, approved by the operator the same day), inside the same 3 GB. At
104,000 documents the default cache passes too; at 124,000 it does not.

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
- **The two new arguments took effect.** `TOP 20001` answers 400 and `TOP 20000` does not, and the
  server's `metrics.profiler.cacheMax` reads 1073741824. Its `settings` list does not show them.
- **Memory.** The peaks are the process's high-water mark (`VmHWM`), in GiB, beside a container
  limit of 3 GiB. That mark also counts pages the container's own total does not, so it can pass
  the limit with no kill.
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
documents. Rounds 1 to 3 ran on the used library with the default cache, rounds 4 to 6 on the other
one at 1,024 MB.

| | Without | With |
|---|---|---|
| An edit of 500 documents, the six medians | 961, 973, 523, 960, 487, 847 ms | 663, 1,228, 546, 660, 578, 730 ms |
| Their mean | 792 ms | 734 ms |
| 100 new documents, the six medians | 567, 490, 317, 278, 263, 294 ms | 322, 374, 287, 273, 277, 264 ms |
| One edit | 2.1 to 4.9 ms | 1.9 to 4.8 ms |

The rounds differ among themselves more than the two columns do, so this says "no visible cost",
not "faster". One round alone, the second, was 26% slower with the indexes, just past the plan's 25%. Right after each of six edits of 500 documents, the list was equal to the scan.

## Several people at once, and the page cache

The first run, with the cache at its default, stopped here. With 10 people on the code before this
change, the server ran out of heap (`OutOfMemoryError`).

- **An `-Xmx` does not help.** From 10 people on, at 1 GB and at 1.5 GB, both versions failed most
  requests. One person had no errors.
- **The cause is the page cache.** Unset, it is a quarter of the heap, about 600 MB, and the used
  library's `IndexedDocument` is 704 MB. Each opening then reads the documents from disk again and
  leaves the garbage of it in the heap.
- **Upstream says the same.** ArcadeData/arcadedb#9168 advises 40-50% of the heap when the database
  is larger than the cache. There is one cache per server, not one per database.

The new code on the used library, 124,000 documents:

| Page cache | One person | 10 people | 20 people | Peak memory |
|---|---|---|---|---|
| 600 MB | 2,027 ms | 13.7 s | 17.8 s | 3.13 GiB |
| 900 MB | 613 ms | 5.6 s | 10.6 s | 2.29 GiB |
| 1,200 MB | 575 ms | 5.1 s | 10.3 s | 2.55 GiB |

The same on 104,000 documents, where the documents still fit the default cache, so its size makes
no clear difference (one run each):

| Page cache | One person | 10 people | 20 people | Peak memory |
|---|---|---|---|---|
| 600 MB | 502 ms | 4.3 s | 9.7 s | 1.78 GiB |
| 900 MB | 548 ms | 4.2 s | 7.7 s | 2.29 GiB |
| 1,200 MB | 535 ms | 5.4 s | 12.8 s | 2.55 GiB |

20 people at once, 104,000 documents, cache at 1,024 MB:

| | Result | Peak memory |
|---|---|---|
| Before | 100 requests of 100 failed at 30 s | 3.14 GiB |
| Now | no error, median 11.2 s | 2.56 GiB |
| Now, with the indexes missing at the start | no error, no scan, first page 9.0 s | 2.55 GiB |

The highest peak of the whole run at 1,024 MB was 2.79 GiB, after the write rounds. No container was
killed.

## Backup and restore

The bench database, by then 128,000 documents, backed up (673 MB) and restored under another name in 15 s: on the first read,
totals, counts and rows were equal to the source's, from the index.

## The lab VM, 2026-12-12, 18:55 to 19:05 UTC

Aura `a64ffca9a`, applied from the cockpit by an administrator. The update recreated ArcadeDB with
both arguments, and its `cacheMax` reads 1073741824. Every container came back healthy.

The VM's library held one file, so its answers before and after the update were equal (0 documents,
1 file) and prove little. The check used four small `[aura-misura]` documents, two types and two
tags, through the cockpit's API with the operator's account. Each list answer was compared with
counts recomputed from its own rows.

- **Counters.** A type and two tags given to one document, the tags taken away again, then five
  changes of type in a row, each read at once: every total, count and "unassigned" was right.
- **Views.** One type, documents only, inbox, needs review, no counterparty, name search, content
  search and duplicates: all right.
- **A whole filter.** Clearing the type of everything the filter showed changed its 2 documents and
  no other.
- **The agent.** Asked in chat for the types and tags with their numbers, it called
  `document_search` once and gave the page's numbers.
- **The fallback.** `counted by scan` appears 0 times in the daemon's log since the update.
- **Cleanup.** The conversation, the documents, their trash records and the four labels are deleted,
  and the library is back to its one file.

No approval card was raised.

The same day the cockpit itself was checked in the operator's Chrome, on four new test documents:

- The Type menu read 2 and 2, the Tag menu 2 and 2 unassigned, as the rows did.
- One document went from the first type to the second and took a tag, saved from its page. Back on
  the list the menus read 1 and 3, and 2, 1 and 1 unassigned.
- With the list filtered by the second type, "select all" and "no type" changed the 3 documents
  shown. The menu then read 3 unassigned, 1 and 0, and the fourth document kept its type.
- `counted by scan` was still at 0. The documents and the labels are deleted.

That run found a defect older than this change: in the bar shown while documents are selected, the
Type, Counterparty and Tag buttons turned dark on dark under the pointer. It is fixed in
`web/src/documents/BulkBar.tsx`, and the fix has not been seen on the VM yet.

## What this does not prove

- The opening at 124,000 documents was measured with 900 and 1,200 MB, not with 1,024.
- If the server ever runs out of heap again, its refusal sends Aura to the heavier scan. With the
  shipped settings this never happened, up to 20 people. It is noted for the next change there.
- The documents are synthetic, with few distinct words. The two content rows show where the time
  goes, not what a customer would wait.
- 20 people opening at the same instant still wait about 11 s. Plans 2 and 3 are meant to stop the
  page from reading every document at each opening.
- Beyond about 150,000 to 180,000 documents (an estimate from the sizes, not a run), the documents
  outgrow the 1,024 MB cache too, and the slowdown comes back.
- The effect of the larger cache on long-term memory and ingestion under load was not measured.
- One machine, no browser timing.
