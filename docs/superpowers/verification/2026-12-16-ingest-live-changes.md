# Ingest live changes: live runs on the lab VM

Plan: [2026-12-16-ingest-live-changes.md](../plans/2026-12-16-ingest-live-changes.md).
Spec: [2026-12-16-ingest-live-changes-design.md](../specs/2026-12-16-ingest-live-changes-design.md).

## Task 1: Aura records every write to an identity bucket (2026-12-16)

### Build under test

- **Aura:** local master `7449fffc9` (Task 1 `64c12ac41`, sqlc `7449fffc9`), not pushed. Put on
  the VM with `bash scripts/lab_vm_deploy.sh aura` (2 min 17 s): image `aura:lab-7449fffc9`,
  `aura-migrate` exited 0, `aura` healthy at 15:52 UTC.
- **Schema:** `aura.schema_migrations` at 174; `aura.object_changes` empty before the run.

### The run

Driven as the operator in the cockpit (Claude in Chrome), identity `448ddbe1-…`. The rows were
read with `psql` on `aura-postgres` after each step. Every row has `value = {}`.

| # | Cockpit action | Rows written | When |
|---|---|---|---|
| 1 | Documenti: upload `[aura-misura] cambi.txt` (presigned PUT, then accept) | `s3:ObjectCreated:Put` `<bucket>/uploads/<id>/[aura-misura] cambi.txt` | 0.4 s after the upload |
| 2 | File / cartelle: rename it to `[aura-misura] cambi rinominato.txt` | `Copy` to the new key, then `Delete` of the old key (191 ms apart) | at the next read |
| 3 | File / cartelle: Elimina | `Copy` to `.aura-trash/<record>/uploads/<id>/…`, then `Delete` of the original | at the next read |
| 4 | Cestino: Elimina per sempre | `Delete` of the `.aura-trash/…` key | at the next read |
| 5 | Chat: attach `[aura-misura] nota cambi.txt` to the composer | `Put` `<bucket>/chat/<uuid>.txt` | at the next read |
| 6 | Chat: remove the attachment from the composer | `Delete` of the same `chat/<uuid>.txt` | at the next read |

"At the next read" means within the few seconds between the click and the query; only the
upload's delay was measured. Eight rows, all under the operator's identity, keys prefixed with the identity's own bucket, in
`seq` order matching the order of the actions.

### What changed from the plan

- **"Ask Aura in chat to save a note in the library."** Aura answered that it has no tool that
  writes to the library, and the code agrees: the agent's writes reach `/workspace` in its box,
  never the bucket. The chat's own write path is the attachment, so rows 5 and 6 cover it
  instead. The turn cost $0.16 (Sonnet 5.5); the conversation was deleted afterwards.
- **The inventory.** Besides `assets.Service`, two other places reach an identity bucket: the
  file manager (`assets.Browser.resolveStore`) and the document opener's save
  (`identityObjectOpener.PutObject`, the cockpit spreadsheet's save). Both resolve through
  `ObjectResolverBundle.ResolveForIdentity`, which calls `resolveObjects` with the bundle's
  `Changes` (`objectstore.NewPgChangeLog(pool)`). The opener's save was read, not driven.
- **A first Elimina did nothing.** The confirm dialog closed and the view went back to the root,
  with no file removed and no row written. The second try sent `DELETE /api/filemanager/files`
  (200) and wrote rows 3. The first attempt's network was not being captured, so whether its
  request was sent is unknown. Without a write, no row is the right outcome.

### Cleanup

The test file was purged from the trash, the chat attachment removed, and the test conversation
deleted. The eight rows stay in `aura.object_changes`: Task 2's ingest reads them (every key is
gone, so each becomes a delete) and prunes them after seven days.

### What this does not prove

- That the ingest reacts to the rows: that is Task 2.
- That a failed write leaves no row, or that racing writes keep their order: the unit and
  `db_integration` tests cover those, not this run.
- Writes from outside Aura (`aws s3 cp`, the `aura objectstore restore` CLI, deprovisioning) are
  not recorded by design; the full pass covers them.
- Volume: six actions, not a bulk move of thousands of files (one transaction per object).

## Task 2: the ingest follows the rows (2026-12-17)

### Build under test

- **Commits:** Task 2 `6f511c893`, fix round `9a96c9247` (the change log takes a per-identity
  advisory lock, so per identity `seq` order is commit order). Local, not pushed.
- **On the VM:** `bash scripts/lab_vm_deploy.sh all` at HEAD `cce504a28` (5 min 15 s):
  `aura-ingest:lab-cce504a28`. At 14:57 a peer session put its own lab build of Aura,
  `aura:lab-f5e62215b`, which contains `9a96c9247`; every Aura-side measurement below ran on it.
- **The library:** the operator's identity `448ddbe1-…`, the only one with an ingest. Its bucket
  holds **20,041 objects** (100 MB, `garage bucket info`), and ArcadeDB indexes 20,040 documents,
  20,034 of them under `aura-misura-rag/`. The spec's "about 160,000" came from the
  `indexing.finished` counter, not from the bucket: every claim here is at 20,041 objects.

### The run

| Check | Result |
|---|---|
| First start after the old `auto_refresh` app (memo kept at `/reconcile/process_file/<key>`) | Full pass 14:53:41 → about 14:55:30, **0 `[extract]` lines**: no file re-extracted or re-embedded |
| Upload `[aura-misura] cambi live.txt` from Documenti, then poll the content search for its phrase | Found **1.0 s** after the upload started. Row 14 at 15:00:44.211, `[extract]`, embeddings at 44.307 and 44.687 |
| Elimina in the file manager, then poll the same search | Gone **1.0 s** after the click (row 15 Copy into `.aura-trash/`, skipped by the feed; row 16 Delete, applied). The trash mark alone would also hide it, so ArcadeDB was read: `IndexedDocument` has no row for the key, while row 13's key (a positive check) has one |
| A file put into the bucket from outside Aura (botocore inside the ingest container, with the child's own credentials, never printed), `AURA_INGEST_FULL_PASS_SEC=300` for this check only | No change row for it. Put at 15:06:36; the next full pass extracted it at **15:09:06**, about 300 s after the ingest's start |
| CPU between changes, 12 samples over 2 min after a pass | `aura-ingest` 0.00-0.04%; `aura-arcadedb` 9-12%, with one 87% sample at 15:10:33 that came with `aura` at 26% while the ingest stayed at 0% |
| An unrelated write made in the cockpit meanwhile (`dashboard-magazzino.html`, row 13) | Applied by the feed on its own (`[changes] … 1 applied`, `[extract]`) |

The full pass still costs what it did: at its end the ingest reached 89-97% and ArcadeDB
90-119% for about two minutes, the listing plus the audit. It now runs every 30 minutes
instead of every minute.

### Cleanup

Both test files were deleted from the file manager and purged from the Cestino;
`IndexedDocument` has no `[aura-misura]` key. The VM's lab overlay is back to the default full
pass (no `AURA_INGEST_FULL_PASS_SEC` in the container).

### What this does not prove

- The 10 s target at 160,000 objects: the library holds 20,041.
- That `document_search`, the agent's tool, finds the file in the same time: the checks used the
  cockpit's content search (`/api/documents?search_mode=content`), not a model turn.
- Two writes committing out of order, or a slow extraction holding the next change: the
  `db_integration` and feed tests cover those, not this run.
- That the benchmark's `document_search` calls no longer time out: the benchmark was not rerun.
- That the audit and the pruning of 7-day-old rows ran: the audit prints only what is missing or
  orphaned, and no row was old enough to prune.

## Task 3: the status written only when it changes, and the library under load (2026-12-17)

- **On the VM:** `bash scripts/lab_vm_deploy.sh ingest`: `aura-ingest:lab-6bf375b05`, which
  contains `b22143e47` (this task) and `9a96c9247`. Aura was a peer's lab build,
  `aura:lab-9f4cd2d02` from 15:26, which contains the change log's lock. ArcadeDB had been
  running since the Task 2 deploy at 14:45.
- **The library:** the same identity, **20,041 objects**. The brief's "160,000" was not
  reached: every number below is at 20,041.

### Ten minutes with no change

`docker stats` every 10 s from 15:26:32 to 15:38:35, after the start's full pass. No change row
was recorded and no "status not published" line appeared in that window.

| Container | Samples | Mean CPU | Max | Samples ≥ 100 % | Brief's bar (mean < 5 %, none at 100 %) |
|---|---|---|---|---|---|
| `aura-ingest` | 60 | **0.34 %** | 4.40 % | 0 | met |
| `aura-arcadedb` | 60 | **20.38 %** | 104.16 % | 2 (15:35:57, 15:36:46) | **not met** |

ArcadeDB wrote no log line in the window. Aura's memory embed backfill sweep runs every 5
minutes (15:26:42, 15:31:42, 15:36:42, each with `count: 0` over 2 tenants), and two of the three
largest samples (93.5 % at 15:26:44, 104.2 % at 15:36:46) began 2-4 s after it. 102.6 % at
15:35:57 matches nothing logged. A peer's chat turn at 15:28:09-15:28:22 (a browser tool) fell in
the window too. The ingest did no work during this window, so the ingest is not the cause. The
sweep is the likely one, not proven.

### Five benchmark questions through the cockpit

Sonnet 5.5 on the cockpit chat, one new conversation each, $0.59 in all (operator's go). The
durations are `aura.tool_invocations.duration_ms` for `document_search`.

| Question | Searches | Each search (ms) | Answer |
|---|---|---|---|
| qst_0058 (feature-flag renewal, peak burst) | 1 | **21,842** | found it, with source |
| qst_0065 (November 2025 us-east incident), typed from memory, not the benchmark's wording | 12 | 4,622 · 7,996 · 5,417 · 109 · 125 · 2,146 · 2,442 · 4,928 · 4,539 · 3,006 · 6,077 · 3,821 | did not find it; asked for the incident's id |
| qst_0071 (Private VPC storyboard, out of scope) | 1 | 4,029 | found it, with source |
| qst_0091 (per-tenant KEK rotation interval) | 2 | 2,604 · 619 | found it, with source |
| qst_0094 (edge route agent, emergency simplify) | 1 | 2,815 | found it, with source |

All 17 calls returned `ok`; none timed out. One waited more than 10 s: the first, at 15:39:36,
the first vector query since ArcadeDB's restart at 14:45. ArcadeDB's log shows it loading the
persisted graphs of `IndexedDocument` and `Passage` from disk during that call (15:39:45 →
15:39:53, "Loaded graph from disk: 24020 nodes"). The other 16 took 0.1-8.0 s; the single-search
questions took 2.6-4.0 s, against 2.2-3.7 s for the same query on 2026-12-16 (median of that day's
306 calls: 2.6 s). The 4.5-8.0 s ones ran two or three at a time in one turn.

### Upload and delete, timed

| Step | Result |
|---|---|
| Upload `[aura-misura] cambi task3.txt` through the Documenti file field at 15:45:24.321 | Row 22 `Put` at 24.625, `[extract]`, found by the content search **2.2 s** after the upload started |
| Move to the Cestino (`POST …/trash`) at 15:46:11.753 | Rows 23 `Copy` into `.aura-trash/` and 24 `Delete`; gone from the search **0.6 s** later |
| Purge from the Cestino at 15:46:16.772 | Row 25 `Delete` of the trash copy |
| ArcadeDB afterwards | `IndexedDocument` has no row whose key contains `task3`; 20,034 rows under `aura-misura-rag/` (the positive check) |

### Cleanup

The test file was purged as above. The five benchmark conversations were deleted (`DELETE
/api/conversations/<id>`, 204 each).

### What this does not prove

- Anything at 160,000 objects: the library holds 20,041.
- Concurrent uploads, or many changes at once: one file at a time.
- The full pass's own cost under load: it was not measured again (Task 2: about two minutes near
  100 % for the ingest and ArcadeDB, now every 30 minutes).
- That ArcadeDB's idle CPU comes from the memory backfill sweep: timestamps only, two of three.
- That the first search after every ArcadeDB restart takes about 20 s: one restart, one
  measurement.
- The answers' accuracy: qst_0065 was asked in other words and was not graded; the others were
  not checked against the gold documents.

## Plan-end minors sweep (2026-12-17)

Commits `7beed105c`, `8565a604f`, `5ec92fc87`, put on the VM with `bash scripts/lab_vm_deploy.sh all`
at `5ec92fc87` (`aura:lab-5ec92fc87`, `aura-ingest:lab-5ec92fc87`).

| Check | Result |
|---|---|
| First start | **All 20,041 files re-extracted** (16:25 → about 16:36 UTC, ingest near 90 % CPU). The sweep moved two helpers out of `app.py` and changed a call inside `_extract`, a `memo=True` function: CocoIndex re-runs a memoized function for every input when its code changes. The ingest child embeds through OpenRouter (`perplexity/pplx-embed-v1-4b`); whether the unchanged `embed_text` memo spared those calls was not measured |
| After it | Ingest 0-4 % CPU |
| Upload `[aura-misura] cambi sweep.txt` at 16:37:32 | Found by the content search **1.5 s** later |
| Cestino, then purge | Gone from the search **0.6 s** later; `IndexedDocument` has no row for the key; 20,034 rows under `aura-misura-rag/` (positive check) |

What this does not prove: the OpenRouter cost of the re-extraction; the retry of a failed change
at the next poll on the real stack (covered by `test_change_feed.py`, not seen here).

## Final-review minors sweep (2026-12-18)

Commits `07cdb3bc0`, `4e554242c`, `12baef690`, the ingest put on the VM with
`bash scripts/lab_vm_deploy.sh ingest` at `12baef690` (`aura-ingest:lab-12baef690`). The Go side
of the sweep is comments and one helper for the shared-bucket rule, covered by its tests; the aura
container was not redeployed for it.

| Check | Result |
|---|---|
| First start | **No `[extract]` line**: the memoized `_extract` and `process_file` were left unchanged, and the full pass found every file already done |
| Upload `[aura-misura] cambi sweep2b.txt` at 07:53:11.515 UTC | Row 34 `Put` at 11.568, found by the content search **1.1 s** after the upload started |
| Cestino | Rows 35-36 (`Copy` to `.aura-trash/`, `Delete`), gone from the search **0.3 s** later; on an earlier upload of the same kind, **0.6 s** |
| Purge of both test files | Rows 33 and 37; `IndexedDocument` has no row for either key; 20,034 rows under `aura-misura-rag/` (positive check) |
| `[extract]` lines in the whole run | Two, one per test file |

What this does not prove: the bounded retry (three tries, then the next full pass), the cursor
moved to the pass's starting `max_seq`, the once-per-kind "polling" notice and the status row
written again after a pass are covered by `test_change_feed.py`, `test_change_rows_listener.py`
and `test_status_dedup.py`; none was provoked on the VM, and no full pass ran during the check.
