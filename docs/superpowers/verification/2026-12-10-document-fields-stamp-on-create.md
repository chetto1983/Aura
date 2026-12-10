# Document fields: a CREATE stamp beside the UPDATE stamp (Task 0, development host)

Date: 2026-12-10. This is Task 0 of the [phase A plan](../plans/2026-12-10-arcadedb-26-12-1-phase-a.md):
the development-host measurement behind commit `71e356ef2`, then the lab VM's E2E on that build
(last section but one). The cause is in
[2026-12-10-arcadedb-26-12-1-phase-a.md](2026-12-10-arcadedb-26-12-1-phase-a.md),
"The cause: MERGE on a new node fires CREATE only".

**Verdict.** `df_stamp_created_passage` and `df_stamp_created_document`, AFTER CREATE twins with
the body of the UPDATE stamps, stamp a node CocoIndex creates on 26.11.1 and on 26.12.1, stamp a
plain `INSERT`, and never stamp twice. The four tests red on 26.12.1 alone are green on both
servers, the new test is green on both, and nothing else moved.

## Setup

- **Servers.** Two throwaway ArcadeDB servers on the development host, Docker driven from WSL,
  with the settings of the phase A file's Setup (compose's `arcadedb` service, a throwaway root
  password): 26.11.1 (`arcadedata/arcadedb:26.11.1@sha256:22a04989…`) on 2490/7690 and 26.12.1
  (`…:26.12.1@sha256:6d1f6651…`) on 2491/7691. Named `adbt0-*` and removed afterwards, as are
  their volumes. `aura-arcadedb` was not touched.
- **Embedder.** A throwaway EmbeddingGemma on the CI CPU image, model volume read-only, on
  `127.0.0.1:8082`, `AURA_EMBED_BASE_URL` set: no embedder test skipped (0 skipped on both).
- **Bolt statement.** CocoIndex's own, ``MERGE (n:`Passage` {passage_key: $key_0}) SET n += $props``,
  sent through the neo4j driver of `ghcr.io/chetto1983/aura-ingest:edge`. That image was not
  rebuilt from HEAD, so its cocoindex is not the 1.3.1 the phase A file used; what it contributes
  here is the driver and the statement text, which are the same.
- **Code.** The change committed as `71e356ef2`, measured uncommitted on `master` at `2bed42cd2`
  (the plan's Task 0 commit), beside a peer session's uncommitted work in other packages.

## The twin, on both versions

Hand-made triggers (the stamp body, plus a counter `df_n` that rises on each firing of the stamp,
so a double stamp would show as 2), on a database holding records `k1`..`k5` in `DocumentFields`.
Four runs: 26.11.1 and 26.12.1, each without the twin and with it.

| Statement (new node unless said) | 26.11.1, no twin | 26.12.1, no twin | 26.11.1, twin | 26.12.1, twin |
|---|---|---|---|---|
| CocoIndex over Bolt, `Passage` | stamped | **null** | stamped, `df_n` 1 | stamped, `df_n` 1 |
| CocoIndex over Bolt, `IndexedDocument` | stamped | **null** | stamped, 1 | stamped, 1 |
| `MERGE … SET n += {source_key}` (HTTP) | stamped | stamped | stamped, 1 | stamped, 1 |
| `MERGE … SET n.source_key = …` | null | null | stamped, 1 | stamped, 1 |
| `UNWIND … MERGE … SET n += r.props` | stamped | stamped | stamped, 1 | stamped, 1 |
| `INSERT INTO Passage SET … source_key` | null | null | stamped, 1 | stamped, 1 |
| `INSERT INTO IndexedDocument SET … source_key` | null | null | stamped, 1 | stamped, 1 |
| `MERGE … SET n += {text}` (no `source_key`) | null, unstamped | null, unstamped | null, unstamped | null, unstamped |
| `MERGE … SET n += {source_key: 'zz'}` (no record) | `df_type` null | `df_type` null | `df_type` null | `df_type` null |
| Existing node written again (`SET n += {text}`) | UPDATE, `df_n` stays 1 | the same | the same | the same |

- The UNWIND form fires CREATE with `source_key` null (matches nothing), then UPDATE: stamped
  exactly once. The stamp's own UPDATE matches nothing: no row has `df_n` above 1.
- A node with a `source_key` that has no record keeps `df_type` null everywhere. Where a stamp
  fires (26.11.1's MERGE, and the twin on both versions) it also sets `df_stamped = true`: the
  existing UPDATE stamp's behaviour, and the record's own CREATE trigger copies the projection
  later when the record appears. On 26.12.1 without the twin nothing fires, so it stays unstamped.

## The upgrade and the second boot (live, on 26.11.1)

A scratch test (not committed): the 8 triggers of the old set, a record and a passage written
before, then `EnsureDocumentFieldsTriggers`.
- `schema:triggers` listed 8, then 10 after the pass: the 2 new triggers added, the 8 old ones
  untouched.
- The restamp ran once: the passage went from `df_stamped` null to the record's type. Two more
  passes did not run it again (a marker written by hand into `df_type` survived them), and
  `schema:triggers` stayed at 10.
- A passage with no key stayed `df_stamped` null; one with an unknown key stayed `df_type` null.

## The cost of the boot restamp (26.11.1)

`ensureDocumentFieldsTriggers` plus `restampDocumentFields` from the old 8-trigger set, with
`stamp_version` removed from every record, each record having 2 passages and 1 `IndexedDocument`:

| Records | Passages stamped | First boot after the change | Next boot |
|---|---|---|---|
| 1,000 | 2,000 | 495 ms | 34 ms |
| 10,000 | 20,000 | 973 ms | 75 ms |

One run each, on an otherwise idle server and a warm JVM; the 10,000 figure is not 10 times the
1,000 one, so it carries a fixed cost the smaller run pays too.

## Live tiers

`go test -tags arcadedb_integration -p 1 -count=1 -json ./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`,
with `ARCADEDB_URL`, `ARCADEDB_PASSWORD`, `AURA_ARCADEDB_TENANT_SECRET`, `AURA_EMBED_BASE_URL`,
`ARCADEDB_DATABASE=aura_memory` (the default database of Setup; the tests default to
`aura_memory_it`, which the first run did not have: 15 memory tests failed with "Database does
not exist", on both servers, until it was set) and no `AURA_DB_URL`.

| | 26.11.1 | 26.12.1 |
|---|---|---|
| Tests and subtests | 1762 passed, 1 failed | 1762 passed, 1 failed |
| Skipped | 0 | 0 |
| `SEVERE` lines in the server log | 0 | 0 |
| Wall time | 220 s | 216 s |

- The one failure is `TestMemoryCrossDenyThroughTheMCPBoundary`, which needs `AURA_DB_URL`: the
  same on both, as before.
- Against the phase A baseline (26.11.1: 1761 passed, 1 failed; 26.12.1: 1752 passed, 10 failed):
  +1 passed on 26.11.1, the new test; on 26.12.1 the nine failures that were document-fields
  ones (`TestDocumentFieldsTriggersStampCocoIndexWrites`, `TestDocumentFieldsTriggersConverge`,
  `TestIncludeUnreviewedFalseMatchesOperatorValuesOnly` and its 5 subtests,
  `TestDocfieldsWritesReachThePassages`) pass, and the new test too.
- TDD: the unit assertion `reached[target+" CREATE -> "+target] == 1` failed for both targets
  before the change ("Passage has no stamp at its creation", the same for `IndexedDocument`);
  `TestDocumentFieldsTriggersStampARowInsertedWithItsKey` failed on 26.11.1 with the new triggers
  removed (`df_type`, `df_tags`, `df_stamped` all nil), and passes with them on both servers.

## E2E on the lab VM (26.11.1)

The VM .158 ran `ghcr.io/chetto1983/aura:edge` at revision `71e356ef2` (the image's
`org.opencontainers.image.revision` label), started 13:09:53Z after the operator's update, on
`arcadedata/arcadedb:26.11.1`. The agent was the VM's own model, driven through `/agent/run` with
the operator's account; the document and the type were set through the cockpit's API
(`/api/filemanager/upload`, `/api/documents/labels`, `PATCH /api/documents/{id}`,
`PUT /api/filemanager/files/{path}` rename). The document was a project one: the plan's Task 0
text with an `[aura-misura]` heading, `aura-misura-stamp-on-create.md`, 3,967 bytes.

- **The triggers and the restamp.** Before the first document-fields call the operator's tenant
  (`mem_448ddbe1_…`) listed 8 triggers; after it, 10, with `df_stamp_created_document` and
  `df_stamp_created_passage` on CREATE beside the two UPDATE stamps. The pass runs on the first
  document-fields call for an identity, not at boot, and logs nothing, so the plan's "boot log"
  reading has no line to read. The library held 1 `IndexedDocument`, 0 passages and 0
  `DocumentFields` records before the test: the restamp's cost on this library is nil, and the
  1,000/10,000 figures above stay the only measure of it.
- **Upload and type.** Indexed 35 s after the upload. With the type set, its one `Passage` and its
  `IndexedDocument` carried `df_type` = the label id and `df_stamped` = true.
- **Search by type, through the agent.** Asked for the documents of type `[aura-misura] Verifica`,
  the agent called `document_search` with `{"type": ["[aura-misura] Verifica"]}` and named the
  file. Asked a content question within that type, it called `document_search` with a query and
  the type: the filter admitted 1 document; the search abstained (`no_qualified_passage`), and the
  agent opened the document and answered from it, correctly saying the restamp figures were not in
  that file.
- **Rename.** The renamed file was reindexed under its new key in 60 s, with the type moved to the
  new record, no row left under the old name. The new key's `Passage` and `IndexedDocument` carried
  `df_type` = the label id, `df_stamped` = true. The same content question within the type now
  returned the document without abstaining (`abstained: false`), and the agent answered from it.
- **Cleanup.** The three conversations, the document (trashed, then purged) and the label were
  deleted. A minute later the library, the file manager and the trash held nothing named
  `aura-misura`, and ArcadeDB held no `DocumentFields`, `Passage` or `IndexedDocument` under
  either key. The approval cards: none was raised.

One observation, not a defect of this change: a `DocumentFields` record written after the identity's
pass keeps `stamp_version` null (only the pass writes it), so the next process's pass cascades it
once more; the moved record above already carried the current version.

## What this does not show

- **Not 26.12.1 on the VM.** The VM is on 26.11.1, where the UPDATE stamps fire on their own: the
  E2E proves no regression and the trigger set on a real tenant, not the fix. The fix is proved by
  the 26.12.1 live tier above, and again by Task 1's E2E.
- **Not the restamp on a real library.** The operator's library is nearly empty, so its cost on the
  VM is unmeasured.
- **Not why the first content search abstained.** The passage was stamped and the filter admitted
  the document both times; what made the first abstain and the second answer (the vector index
  just after ingest, or the query's qualification) was not isolated.
- **Not CocoIndex 1.3.1's own write in this run.** The Bolt statement is CocoIndex's, text and
  driver, sent by hand through the `edge` ingest image; the ingest suite was not run, and a
  document ingested end to end through CocoIndex's connector was not.
- **Restamp timing is one run per size**, on one warm server, with identical records (one type,
  one tag): it bounds the order of magnitude (about 1 s for 10,000 records), not the variance, and
  not a library whose records carry long tags lists or counterparties.
- **`df_stamped = true` on a node with no matching record** is unchanged behaviour, measured here
  only to say it is unchanged. A search filtered by type still never finds it, and a later record
  fires the record-side trigger.
- **No concurrent writers.** A stamp UPDATE racing the ingest's write on the same node was not
  tried.
