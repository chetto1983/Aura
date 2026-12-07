# The trash seen by the agent, with Claude as its model (2026-12-05)

**What was measured.** The real agent, running on the `single_user_hardened` profile, looked for
a document before, during and after its stay in the trash. The plan's other behaviours (notes,
snippets, similar documents, shortcuts) are UI and API only: no agent tool reaches them, and the
plan changed none.

## Tree and stack

- **Tree.** `11a9b23` plus two fixes that the run found and then measured (below). Every
  `/healthz` reported `build_commit` `11a9b23…`, marked `+dirty` while the fixes were uncommitted.
- **Stack.** The local stack of the documents E2E: Postgres, ArcadeDB, Garage, `aura-ingest`
  (local image, 10 s scan), EmbeddingGemma and `aura-stt`.
  - **The box.** `ghcr.io/chetto1983/aura-sandbox:edge` and `aura-egress:edge`, the images an
    appliance pulls.
  - **The database.** `aura`, not `aura_e2e`. In this container `aura` is the disposable
    database of the E2E stack, seeded by `scripts/web_e2e_documents_seed.sh`. The ingest sidecar
    serves the identity that database holds, `beecb482-…`.
  - **The object store key.** A fresh Garage key, `aura-e2e-daemon`. The hardened profile
    refuses the sample keys, which is correct.

## Method

The skill `aura-model-in-the-loop`. `aura serve` sent every completion to `hand_llm.py`, and
Claude answered each one by hand. The turns ran in one cockpit thread, `01a245e0-…`, through
`cockpit.py`. The operator's trash and restore went through `POST /api/documents/{id}/trash` and
`POST /api/documents/trash/{record}/restore`.

## What was measured

The document is `contratto_ACME_2026.txt`, id `doc_78c56ba1…`, under the key
`chat/01945caf-….txt`.

| Step | Call | Result | Ledger row |
|---|---|---|---|
| 1. In the library | `document_search "contratto ACME 2026 pagamenti"` (c1) | the contract ranked 1st of 5 | c1 ok |
| Trash (API) | `POST …/trash` at 11:04:40 | out of `/api/documents` at 11:04:50, one scan | — |
| 2. In the trash | knowledge base of the new turn | the contract not listed | — |
| | `document_search` (c2) | not returned; `note_pagamenti.txt` ranked 1st | c2 ok |
| Restore (API) | `POST …/restore` at 11:09:37 | back at 11:09:42, same `document_id` | — |
| 3. Restored | knowledge base | the contract listed again | — |
| | `document_search` (c4) | the contract ranked 1st | c4 ok |
| | `document_open` (c5), then `read_file` (c6) | opened in the box as `contratto_ACME_2026.txt`, 389 bytes, the payment terms read | c5 ok, c6 ok |
| 4. In the trash again | `document_open` on the old id (c7) | `arcadedb: document … not found` | c7 error |

Two checks follow from the table:
- **The name survives.** The restored document kept its real name: the copy to the trash and
  back keeps the object's `filename` metadata (S3's default `COPY` directive).
- **The model can be told.** Its reply in turn 4 said the document was in the trash and could be
  restored there.

## Two defects the run found, fixed and measured again

**1. The trash named a chat upload by its asset id.**
- **The defect.** A chat upload's key is `chat/<asset-id>.txt`, and the trash took its name from
  the key. The trash list, the undo toast and the purge dialog said `01945caf-….txt`. The live
  spec uploads files whose key carries their name, so it could not see this.
- **The fix.** `TrashKey` already HEADs the object. It now reads the object's `filename`
  metadata, the channel the ingest reads, and `MarkTrashed` stores it as `trashed_name`. An
  object without one falls back to the key's last part.
- **Measured again.** With the fixed daemon, the trash answered
  `"file_name":"contratto_ACME_2026.txt"`.
- **Tests.**
  - Unit: `TestTheTrashNamesAChatUploadByItsFileName`.
  - Live ArcadeDB: `TestTheTrashMarkTravelsWithTheRecordAndClears` and
    `TestATrashedDocumentWithoutANameShowsItsKeys`.

**2. A box that could not be reached was recorded as a success.**
- **The defect.** Before the sandbox image was pulled, `document_open` (c3) answered
  `sandbox_unavailable`, and `aura.tool_invocations` recorded `status=ok`, with no error.
  - `sandboxUnavailableResult` hands the denial to the model inline, so the ledger saw no error.
  - The gateway's reservation for an unobserved run (a scheduled job, a swarm worker) read the
    same `ok`.
- **The fix.** The denial now carries `MetaToolError`, the mechanism `web_fetch` already uses
  for inline failures. Both the ledger and the reservation read it.
- **Measured again.** With the fixed daemon and `AURA_SANDBOX_IMAGE=aura-sandbox:missing`, the
  same call (c8) was recorded as `error`, with `sandbox_unavailable: resolve: … pull image
  "aura-sandbox:missing" …`.
- **Test.** `TestTheSandboxDenyIsRecordedAsAFailure`.

## What this does not prove

- **No real model.** Claude played the model. The run shows what Aura did with each reply, not
  what DeepSeek would have answered.
- **Not the lab VM.**
  - The daemon was built from the tree, and the ingest image locally.
  - The run did not exercise the appliance's own updater, its edge `aura` image or the
    operator's real documents.
- **Only part of the plan.** One document and one identity. The notes, snippets, similar
  documents and shortcuts were not driven by the agent: none of the agent's tools reaches them.
- **Documents trashed before the fix.** They keep no `trashed_name`, so they still show their
  key's last part, as the ACME contract did before its restore.
