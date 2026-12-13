# What a document is, stored on it, at 128,000 documents and on the lab VM

Part 3 of [the library page at scale](../specs/2026-12-12-library-page-scale-design.md), by
[its plan](../plans/2026-12-13-library-stored-fields.md), Tasks 1 and 2. Measured on 2026-12-13: the
bench on the development host, then the lab VM, for each task.

**Verdict: both tasks pass their gates.** Task 2 is [further down](#task-2-the-filters-read-the-stored-values).

**Task 1 on the bench.**
- **The first request no longer waits.** On a library stamped under older triggers it answered in
  3.0 s, as long as a cold opening, against 34 s today.
- **The completion ran in the background:** 4 min 43 s with no error and nothing lost. The page
  answered in 0.6 to 1.7 s meanwhile.
- **The write gates hold.** An edit of 500 costs 17% more, and a review of 500 costs 9% more.
- **The stored values give the same answers as today in every view.**

## Setup

- **Host and server.** As in [part 2](2026-12-13-library-count-once.md): i7-11850H, WSL2,
  `arcadedb:26.12.1-native`, `--memory 3g`, no `-Xmx`, `columnar.topMax=20000`, `maxPageRAM=1024`.
- **Library.** The synthetic library of parts 1 and 2, copied fresh for each run: 128,000
  documents, 97,250 records, 58,237 of them reviewed, stamped under the triggers before this task.
- **Code.** Today is `db1271f14`; after is `919e882c2` and `3813d699a`. The bench tests are outside
  the repo: `D:/tmp/library-bench/zz_bench_plan3_test.go` and `zz_bench_plan3c_test.go`.

## The first request and the completion

`TestPlan3Complete`: one `List`, then `RunPass` once a second, as the asset worker does, until the
mark is read. Meanwhile, every 10 s, a `List` of the default view is timed.

| What | Result |
|---|---|
| First request | 3.0 s. Today's cold first openings in the same session: 2.4 to 4.0 s. Today, after a change of the triggers: 34 s, re-stamping before it answers |
| Completion | 4 min 43 s in 123 passes, no error |
| The opening during the completion | 0.63 to 1.70 s, 25 readings, no error |
| `df_ext` still null afterwards | 0 |
| Documents with `df_reviewed_at` | 58,237, the same number as the reviewed records |
| ArcadeDB peak memory during the completion | 2.82 GB, no out-of-memory error |

## Writes

The medians of 20 edits of 500 records, 500 single edits, 40 batches of 100 new documents and 10
reviews of 500 unreviewed records.

| What | Today | After |
|---|---|---|
| One edit | 2.0 to 2.1 ms | 2.1 to 3.2 ms |
| An edit of 500 | 1,045 and 908 ms | 1,105 and 1,187 ms (+17%) |
| 100 new documents | 315 and 450 ms | 343 and 504 ms |
| A review of 500, rounds alternating on one session | 558, 510, 417 ms | 489, 572, 556 ms (+9%) |

A first pair of review runs, made in two separate sessions, gave 1,115 and 393 ms today against
1,643 and 752 ms after. The same code then gave 417 to 558 ms in the alternating rounds, so that
gap was the host drifting between sessions. A review now writes `df_reviewed_at` on the document,
and nowhere else.

## Reads, today's filters against the stored ones

`TestPlan3Read` on the library the completion filled, medians of 5. Every view gave the same rows,
total and facets in both forms. These are the reads Task 2 switches to.

| View | Today | Stored |
|---|---|---|
| Opening: facets / count / page 2 | 844 / 277 / 316 ms | 569 / 30 / 102 ms |
| Inbox: facets / count / page 2 | 3,317 / 2,459 / 2,214 ms | 322 / 48 / 78 ms |
| Spreadsheets: facets | 379 ms | 108 ms |
| PDF only: facets | 439 ms | 414 ms |
| Neighbours from the own place, default view | 2.3 to 2.6 s | 0.53 to 0.59 s |
| Neighbours from the own place, inbox | 8.8 to 9.1 s | 0.24 to 0.52 s |

Peak memory over this run: 3.11 GB (2.97 GiB), under the container's 3 GiB, no out-of-memory error.
The run also executes today's queries, and the first plan-3 measurement had reached the same peak
before any value was stored.

## On the lab VM

On `c11b8589f`, which contains Task 1. CI was green on `3d2b95164`, the first pushed commit
holding it. The VM's library holds one document of the operator's own, `GemRush.zip`.

**The completion.** The updated process started at 13:41:31. At 13:41:32 it logged
`document library complete` with version `adbb217ae79f1020`, the same version the bench completed
to. At the next restart, 13:44:11, the process read the mark and ran no batch. In the database,
the one document carries `df_ext = "zip"`, and `DocumentFieldsStamp` names that version.

**Ten `[aura-misura]` documents**, uploaded through the cockpit's API and indexed in 40 s:
- **Extensions.** `st-01.md`, `st-02.MD`, `st-07.md`, `st-08.tar.md`, `st-09.md` and `st-10.md`
  stored `md`; `st-03.txt` and `st-04.TXT` stored `txt`; `st-05.csv` and `st-06.Csv` stored `csv`.
- **Review.** Reviewing `st-01.md` put `2026-12-13T14:37:09.111545351Z` in its `df_reviewed_at`
  at once. That is the RFC3339 text `reviewed_at` holds.
- **Rename.** Renaming `st-10.md` to `st-10.XLSX.csv` through the file manager made the document
  carry `csv` 54 s later, once the ingest had seen the new name.
- **The cockpit.** In the operator's Chrome the overview read 10 documents and 9 to examine, and
  the inbox listed the 9 unreviewed ones without `st-01.md`. That is today's filter, unchanged
  until Task 2.
- **Logs.** No warning or error from the completion, the triggers or ArcadeDB during the run.
  ArcadeDB's peak memory was 386 MB.
- **Cleanup.** The ten documents were moved to the bin and purged, which leaves the library at one
  document and no record.

The completion log line carries `version` twice: the logger's own build version, then the
triggers'. It is a minor, to fix on the next touch of `complete.go`.

## What this does not prove

- **One person, synthetic names.** No crowd was measured on the stored form.
- **The host drifts between sessions.** Only rounds that alternate on one session are compared for
  the write gates.
- **A collision with the ingest.** A batch that collides with CocoIndex on the same document fails
  and is retried at the next pass. The implementer's self-test saw it once. Nothing proves that the
  ingest's own write never loses that race.
- **Task 1's reads are a forecast.** Its filters still used today's form; Task 2's section measures
  the switched code.

## Task 2: the filters read the stored values

Once a library's mark is read, the file type filter becomes `df_ext IN (…)` and the inbox
`df_reviewed_at IS NULL`, in the list, the count, the facets and the neighbours. Before the mark,
the code keeps today's forms. Code: `55290eca3`.

### On the bench

One session on a fresh copy of the 128,000-document library: today's binary (`db1271f14`), then
the completion under the new code, then the new code, then today's binary again. Each of the 37
views and 6 neighbour readings ran once per pass.

**The answers.** Every view gave the same total and the same hash of rows and facets in all three
reading passes: 0 differences out of 37. Every neighbour reading found the document at its own
place.

| View | Today (1st and 2nd pass) | After |
|---|---|---|
| Inbox | 1.8 to 2.9 s and 1.5 to 1.9 s | 0.26 to 0.28 s |
| Inbox, one file type | 1.6 to 2.3 s and 1.2 to 1.5 s | 0.05 to 0.19 s |
| Inbox, all files / page 1000 / by name | 2.6 to 2.9 s and 1.3 to 2.0 s | 0.25 to 0.37 s |
| A file type, whole library | 0.18 to 0.41 s and 0.16 to 0.36 s | 0.05 to 0.29 s |
| The code file type, none in the library | 11.1 s and 8.5 s | 0.03 s |
| Content search, a common phrase | 18.5 s and 17.9 s | 9.2 s |
| Neighbours from the own place, default view | 1.24 to 1.30 s and 1.05 to 1.21 s | 0.31 to 0.36 s |
| Neighbours from the own place, inbox | 7.3 to 8.7 s and 5.3 to 8.9 s | 0.22 to 0.25 s |

- **The completion** took 4 min 57 s in 123 passes. Its first request answered in 5.6 s.
- **Peak memory** was 3.12 GB (2.91 GiB) during the completion, under the container's 3 GiB, with
  no out-of-memory error.
- **Today's second first opening took 30.5 s.** Today's binary re-stamps the library under its own
  triggers before answering, as measured in Task 1. That is the cost the mark removes.
- **The common phrase halves without a change of its own.** It filters on the type and the inbox
  as well, which now read stored values. Plan 4 is the work on content search.

### On the lab VM

On `17c532238`, which contains Task 2; the mark there names `adbb217ae79f1020`. 60 `[aura-misura]`
documents were uploaded through the cockpit's API and indexed in 30 s: `aura-misura-p3-01` to `-60`,
with the extensions `md` ×10, `MD`, `txt`, `TXT`, `log`, `csv`, `CSV`, `tsv`, `json`, `py` and
`html` ×5 each. Ten of them were reviewed: 01, 07, 13, 19, 25, 31, 37, 43, 49 and 55.

- **The counts, by the API.** All files 60, inbox 50. Documents 45 and 37, spreadsheets 15 and 12,
  text 30 and 25, code 15 and 13, every other type 0. These are the numbers the extensions give.
- **A rename moves the types.** Renaming `p3-60.html` to `p3-60.html.txt` in the file manager was
  seen 40 s later. Code fell to 14 and its inbox to 12, text rose to 31 and its inbox to 26, and
  documents rose to 46.
- **The cockpit.** In the operator's Chrome the inbox read 38 documents: the 37, plus the renamed
  one. Opening `p3-35.csv` from it asked `/neighbors` once, with the inbox in the query, and got
  200. "Rivisto, salva e avanti" reviewed it and opened `p3-32.csv`, the next one. The inbox then
  read 37.
- **A copied link.** The document's link, opened in a new tab, asked `/neighbors` again and got
  200. Then, for each of the 37 inbox documents, a fresh request to `/neighbors` gave the same
  previous, next and position as the list: 0 differences out of 37.
- **Logs.** No warning or error from the library or ArcadeDB in the 90 minutes of the run. The
  warnings in the log belong to other work: a peer's Maps test and the Calendar token.
- **Cleanup.** The 60 documents were moved to the bin and purged; the search finds none.

### The final review

The whole-branch review found no Critical or Important finding and 13 minors. One of them was a
latent defect. A move on a Store that had completed its library kept the old key's stored values,
because `carry` compared the state with `== schemaReady`. No production Store reached that state on
a move: the file manager's Store never lists. All 13 were fixed in `349ebe029`, with a live test
that moves a reviewed document on a completed Store.

### What Task 2 does not prove

- **A Store remembers a complete library.** If someone deletes the mark by hand, a running process
  keeps the stored form until it restarts. Accepted: only a change of the triggers deletes the
  mark, and a change of the triggers ships in a new binary.
- **The commit body of `55290eca3` quotes Task 1's forecast**, not these numbers. These numbers are
  the ones that count.
- **Neighbours and list are shown equal on the VM's 37 documents and the bench's 6 places.** Their
  equivalence in general rests on the WHERE clause they share in the code.
- **A new extension rule would not reach stored values.** The completion fills only documents
  whose `df_ext` is null. If the expression that derives it ever changes, a document with no record
  keeps its old value, and the mark is written over it anyway. Such a change needs its own walk.
- **The VM compared no before and after.** A peer's push had already updated it when the 60
  documents went in, so the VM shows the counts the extensions give, and the bench shows today's
  and the stored form equal.
- **An uploaded `.XLSX`** was not tried; the rename from `html` to `txt` covered a type that
  changes after upload, and `MD`, `TXT` and `CSV` covered upper-case extensions.
