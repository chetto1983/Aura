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
