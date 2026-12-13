# What a document is, stored on it, at 128,000 documents and on the lab VM

Part 3 of [the library page at scale](../specs/2026-12-12-library-page-scale-design.md), by
[its plan](../plans/2026-12-13-library-stored-fields.md), Task 1. Measured on 2026-12-13: the bench
on the development host, then the lab VM.

**Verdict on the bench: Task 1 passes its gates.**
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
- **The filters still use today's form.** Task 2 switches them, so the reads above are a forecast
  for Task 2, measured on the real stored values.
