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
