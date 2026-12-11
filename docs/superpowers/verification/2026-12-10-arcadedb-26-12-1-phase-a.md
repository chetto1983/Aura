# ArcadeDB 26.12.1: phase A (Task 1 on the JVM, Task 2 native)

Dates: 2026-12-10 (the measurement) and 2026-12-11 (the live tiers again, after Task 0). The
operator chose 26.12.1 as Aura's minimum ArcadeDB version ("26.12.1, procedi con la fase A"). This
file records Task 1's "Measure first" of
[the phase A plan](../plans/2026-12-10-arcadedb-26-12-1-phase-a.md), on throwaway servers on the
development host. It is not an acceptance run: the lab VM's E2E is Task 1's last step, still to
come.

**Verdict: the pin and the floor move to 26.12.1.** On 2026-12-10 Aura's live tiers were red on
26.12.1 alone, in four tests: 26.12.1 folds `MERGE … SET n += $props` on a new node into its
creation, so the node fires CREATE but no UPDATE, and the AFTER UPDATE triggers that stamp a
document's fields on its passages never ran for a node CocoIndex creates. Task 0 resolved it with
AFTER CREATE twins of the two stamps (`71e356ef2`,
[its verification](2026-12-10-document-fields-stamp-on-create.md)). On 2026-12-11, with the twins
in place, the live tiers give the same result test by test on both versions ("Live tiers, after
Task 0"). The second question, a fresh fact missing from one vector top-10 list after a restart,
is settled: it is not a 26.12.1 regression. 26.11.1 alone loses that fact in every run, before any
restart, and 26.12.1 alone loses it in 2 of 5 graph builds. Both are the approximate graph walk
missing a near neighbour on a small index, upstream issue #14272 (open), where this case is posted
([the case](https://github.com/ArcadeData/arcadedb/issues/14272#issuecomment-7584405043),
[a standalone reproduction](https://github.com/ArcadeData/arcadedb/issues/14272#issuecomment-7586998822)).
It stays an open ledger item. See "The way back", step 9. The rest:
- the way back by renaming the dictionary opens the volume on 26.11.1 with the same counts,
  full-text answers and indexes, and the records 26.12.1 wrote read back whole; the vector lists
  match a restart of 26.12.1 itself, not the snapshot taken before any restart;
- the phrase senders now honour word order and adjacency, with the costs listed below;
- `where` with a bound parameter returns only the requested space;
- Trivy reports no HIGH or CRITICAL finding, and netty-handler is now 4.1.139.Final.

## Setup

- **Host.** The development host, Docker driven from WSL. Nothing of Aura's stack was touched: the
  running `aura-arcadedb` and its volumes were only read, to copy one archive out.
- **Images.**
  - 26.11.1: `arcadedata/arcadedb:26.11.1@sha256:22a049898f34f01c256b56a1ba95fb01d32e5e14755d3c4367415c8e55ae5035`,
    which reports build `a3a5d124572608412aa187f9c4b290e071699473`.
  - 26.12.1: `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`,
    which reports build `c55540759ba455cde88f8232567779a6142e9984`.
- **Settings.** Compose's, as on the `arcadedb` service: root password, `defaultDatabases=aura_memory[]`,
  `restoreImportAllowLocalUrls=true` and the Bolt plugin in `JAVA_OPTS`;
  `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`; `--memory 3g`; `docker/arcadedb/backup.json` mounted.
  The root password was a throwaway one, not the live server's.
- **Embedder.** A throwaway EmbeddingGemma on CI's CPU image
  (`ghcr.io/ggml-org/llama.cpp:server-v1.1.1@sha256:274fd901…`), with the model volume mounted
  read-only, on `127.0.0.1:8081`. So the embedder tests ran on both servers, and none skipped.
- **The code.** The live tiers ran on `master` at `7aad7fa72` plus a peer session's uncommitted
  Gofer and Caddy work, which it committed as `868aee3a0` during the run and which touches no
  package the tiers test. The ingest image was built from `868aee3a0`. `CI` unset. The rerun of
  2026-12-11 ran on `af1a67d78`, which holds Task 0 (`71e356ef2`), with a clean tree in the
  packages tested.

## Live tiers, after Task 0 (2026-12-11)

The same command as below, `go test -tags arcadedb_integration -p 1 -count=1 -json
./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`, one server at a time, each
fresh (`adbt1b-*` containers and volumes, removed afterwards), with the Setup's settings and
embedder. Env: `ARCADEDB_URL`, `ARCADEDB_PASSWORD`, `ARCADEDB_DATABASE=aura_memory`,
`AURA_ARCADEDB_TENANT_SECRET` and `AURA_EMBED_BASE_URL`; no `AURA_DB_URL`. Without
`ARCADEDB_DATABASE` the memory tests look for `aura_memory_it`, which the server does not create,
and 15 of them fail on both versions (Task 0's file).

| | 26.11.1 | 26.12.1 |
|---|---|---|
| Tests and subtests | 1762 passed, 1 failed | 1762 passed, 1 failed |
| Skipped | 0 | 0 |
| Wall time | 193 s | 161 s |
| `SEVERE` lines in the server log | 0 | 0 |
| `WARNING` lines | 5 | 5 |

- **Test by test, the same.** The (package, test, result) lists of the two `-json` outputs are
  identical (`diff` empty).
- **The one failure** is `TestMemoryCrossDenyThroughTheMCPBoundary` (`cmd/arcadedb-mcp`), on both:
  `AURA_DB_URL is not set`. Postgres was left out, as on 2026-12-10.
- **The four tests red on 26.12.1 alone on 2026-12-10 pass on it**, and so does Task 0's
  `TestDocumentFieldsTriggersStampARowInsertedWithItsKey`.
- **The server logs.** Both servers log the same 68 "Type with name '…' was not found" errors,
  the tests' own probes of absent types. 26.11.1 prints each with its stack trace; 26.12.1 prints
  each as one `INFO` line from `PostCommandHandler`.

### The phrase tests and the floor, live (2026-12-11)

Two live tests pin the phrase semantics below, on Aura's own senders:
- `TestExactTermsMatchThePhraseAsWritten` (`internal/arcadedb`) asks the engine for the phrase on
  a StandardAnalyzer `Passage[text]` and on an EnglishAnalyzer index. It also runs
  `ExactTermDocuments` and `ExactTerm.CarriedBy` on what the engine returns.
- `TestLibraryContentSearchMatchesThePhraseAsWritten` (`internal/docfields`) runs the library's
  content search.

Both ran before `admin.go` changed, on fresh throwaway servers of each version:

| | 26.11.1 | 26.12.1 |
|---|---|---|
| Engine, Standard, `"pump feeds"` | in order, upper, reversed, gap | in order, upper |
| Engine, Standard, `"feeds pump"` | in order, upper, reversed, gap | reversed |
| Engine, English, `"pump feeds"` | in order, stemmed, reversed | in order, stemmed |
| Engine, English, `"machine of learning"` | `of`, `the`, adjacent | `of`, `the` |
| Library content search, `"pump feeds"` and `"feeds pump"` | in order, reversed, gap, both times | in order; reversed |
| Result | both FAIL | both PASS |

- **`ExactTermDocuments`** kept the in-order carriers on both versions. Behind the engine, the Go
  check agrees with it on the Standard index, where it keeps every passage the engine found.
- **On the English index** the check drops the stemmed `pumps feeding water` and the stop-word
  hole `machine the learning`, which 26.12.1 still returns. So the check is not redundant, and it
  stays.

Then the floor moved. With `admin.go` at 26.12.1, `TestTenantCredentialReadsTheServerVersionLive`
on 26.11.1 is refused with `arcadedb 26.11.1 (build a3a5d124…) is older than 26.12.1, the oldest
release Aura's memory is safe on: …`.

The whole live tier then ran again on a fresh 26.12.1 with the final tree:
- 1769 passed, 1 failed (the same Postgres-bound test), 0 skipped, 0 `SEVERE`, 161 s;
- against the rerun above, the only new lines are the 7 new tests and subtests, all passing.

## Live tiers, before Task 0 (2026-12-10)

`go test -tags arcadedb_integration -p 1 -count=1 -json ./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`,
with `AURA_ARCADEDB_TENANT_SECRET` set and no `AURA_DB_URL`.

| | 26.11.1 | 26.12.1 |
|---|---|---|
| Tests and subtests | 1761 passed, 1 failed | 1752 passed, 10 failed |
| Skipped | 0 | 0 |
| Wall time | 271 s | 180 s |
| `SEVERE` lines in the server log | 0 | 0 |

- **The same on both:** `TestMemoryCrossDenyThroughTheMCPBoundary` (`cmd/arcadedb-mcp`) fails for
  `AURA_DB_URL is not set`. It needs Postgres, which was left out so that the live dev database was
  not written to.
- **Red on 26.12.1 only,** green on 26.11.1:
  - `TestDocumentFieldsTriggersStampCocoIndexWrites`: passage `a#1` has `df_type` null, want
    `lbl-fattura`.
  - `TestDocumentFieldsTriggersConverge`: passage `c#0` has `df_type` null, want `lbl-x`.
  - `TestIncludeUnreviewedFalseMatchesOperatorValuesOnly` and its 5 subtests: `Passage admits []`.
  - `TestDocfieldsWritesReachThePassages` (`internal/docfields`): passage `e#0` carries
    `<nil> <nil> <nil>`.
- `TestTenantCredentialReadsTheServerVersionLive` passed on both: a tenant user still reads the
  server version on 26.12.1, which the floor's check needs when there is no admin.

### The cause: MERGE on a new node fires CREATE only

Logging triggers (BEFORE and AFTER, CREATE and UPDATE) on a `Passage` vertex type, on both
servers:

| Statement | 26.11.1 fires | 26.12.1 fires |
|---|---|---|
| `MERGE (n:Passage {passage_key: 'p1'}) SET n += {source_key: 'k1'}`, new node | CREATE (`source_key` null), then UPDATE (`k1`) | CREATE only (`source_key` already `k1`) |
| The same on an existing node | UPDATE | UPDATE |
| `MERGE (n:Passage {passage_key: 'p3'}) SET n.source_key = 'k3'`, new node | CREATE only | CREATE only |
| `UNWIND [...] AS r MERGE (n:Passage {passage_key: r.k}) SET n += r.props`, new node | CREATE, then UPDATE | CREATE, then UPDATE |
| CocoIndex's own statement over Bolt (neo4j driver 6.4.1): ``MERGE (n:`Passage` {passage_key: $key_0}) SET n += $props``, new node | CREATE, then UPDATE | CREATE only |

- **CocoIndex writes exactly that.** cocoindex 1.3.1, the version HEAD pins, builds
  ``MERGE (n:`Label` {pk: $key_0}) SET n += $props`` record by record
  (`connectors/neo4j/_cypher.py`, `build_node_upsert`), with no `UNWIND`.
- **What stops working.** `df_stamp_passage` and `df_stamp_document`
  (`internal/arcadedb/document_fields_triggers.go`) are AFTER UPDATE triggers on `Passage` and
  `IndexedDocument`. On 26.12.1 they never run for a node CocoIndex creates, so a new node whose
  `DocumentFields` record already exists keeps `df_*` null. The SQL `UPDATE` path, which the
  record-side triggers use, still fires on both versions. These are the only triggers Aura or the
  ingest creates.
- **Who is hit.** A document whose record exists before its nodes are written. A brand-new
  document is not: its record is created after the ingest, and the record's own SQL triggers
  stamp its nodes. `df_stamped` is read by the stamp trigger alone, no gate.
  - Measured: a document moved or renamed in the library. `Store.Move` moves the record, then the
    ingest writes the passages under the new key (`TestDocfieldsWritesReachThePassages`).
  - Inferred, not measured: a modified document that gains passages, and any node CocoIndex
    writes again from scratch.

  A type- or tag-filtered document search then misses that document. Nothing stamps it later:
  `restampDocumentFields` walks only records whose `stamp_version` is older than the trigger
  bodies, and an edit of the record's own fields is the only other path.
- **Resolved by Task 0.** An AFTER CREATE twin of each stamp trigger, with the same body, stamps
  CocoIndex's MERGE of a new node on both versions, leaves an unlabelled node with `df_type` null,
  and also stamps a plain SQL `INSERT`. Task 0 landed it for `Passage` and `IndexedDocument`
  (`71e356ef2`) and measured the four tests, the restamp and the lab VM on 26.11.1:
  [2026-12-10-document-fields-stamp-on-create.md](2026-12-10-document-fields-stamp-on-create.md).
  The rerun above is the four tests on 26.12.1 again, with the twins in place.

## Ingest suite

`make ingest-test`'s `docker run` line, not the target (it would act on the live stack), with:
- `aura-ingest:local` built from HEAD (cocoindex 1.3.1);
- `ARCADE_HTTP` and `ARCADE_BOLT` pointed at each throwaway server on a private network;
- the throwaway embedder;
- a scratch copy of `services/ingest` whose `tests/disposable.py` saves each database's types,
  indexes (bucket suffix masked) and per-type counts before it drops it, as step 4 of
  [2026-11-11-cocoindex-1-1-1.md](2026-11-11-cocoindex-1-1-1.md) describes.

| | 26.11.1 | 26.12.1 |
|---|---|---|
| Result | 273 passed, 3 warnings, 81 s | 273 passed, 3 warnings, 70 s |
| Databases snapshotted before their drop | 11 | 11 |
| Types, properties, indexes (up to 22 per database) and counts (20,260 records in all) | — | identical, file by file |

The suite does not exercise `internal/arcadedb`'s document-fields triggers, so it stays green on
the defect above.

## Phrase semantics

`SEARCH_INDEX('<Type>[text]', '"<phrase>"')` on records holding `pump feeds water` (in order),
`water feeds pump` (reversed), `pump quickly feeds water` (a gap), `machine of learning`,
`machine the learning`, `machine learning`, `pumps feeding water` and `PUMP FEEDS water`. The three
analyzers are those Aura's indexes use: StandardAnalyzer on `Passage.text`, `IndexedDocument.card`
and `file_name_words`; EnglishAnalyzer on `FACT.statement`, `ConversationTurn.content` and
`ReasoningTrace.provider_summary`; the default on `DocumentNote.text`.

| Phrase | 26.11.1, every analyzer | 26.12.1, Standard and default | 26.12.1, English |
|---|---|---|---|
| `"pump feeds"` | in order, reversed, gap, upper (English adds stemmed) | in order, upper | in order, upper, stemmed |
| `"feeds pump"` | the same four (English adds stemmed) | reversed | reversed |
| `"machine of learning"` | Standard and default: `of`. English: `of`, `the`, adjacent | `of` | `of`, `the` |
| `"machine the learning"` | Standard and default: `the`. English: `of`, `the`, adjacent | `the` | `of`, `the` |
| `"machine learning"` | adjacent, `of`, `the` | adjacent | adjacent |
| `"pumps feeding"` | Standard and default: stemmed. English: all five pump records | stemmed | in order, upper, stemmed |

- **26.11.1 matched every word of a phrase in any order and at any distance.** 26.12.1 matches
  the words in order and adjacent.
- **A stop word is a one-position hole** under EnglishAnalyzer: `"machine of learning"` matches
  `machine the learning` but no longer `machine learning`.
- **Stemming still applies inside a phrase** under EnglishAnalyzer: `"pump feeds"` matches
  `pumps feeding`. StandardAnalyzer and the default neither stem nor drop stop words.
- **A phrase no longer spans two properties.** On a two-property full-text index `(a, b)` with
  `a = 'alpha pump'` and `b = 'feeds omega'`, `"pump feeds"` matched on 26.11.1 and does not on
  26.12.1. Aura has no multi-property full-text index.
- **The Go-side check stays.** `ExactTerm.CarriedBy` (whole tokens, in order, no stemming, no stop
  words, split on `.`) still rejects records the engine returns on 26.12.1: a stemmed or
  stop-word-hole match under EnglishAnalyzer, which memory's indexes use, and the card trailer
  `document_exact.go` strips. The engine now returns a subset of what 26.11.1 returned, so the
  check rejects fewer records.
- **What a quoted query loses.** A record that holds the words out of order or apart is no longer
  a candidate, where on 26.11.1 it reached the Go check, which dropped it anyway. The library's
  content search had no Go check, so its answers narrow: `"feeds pump"` no longer lists a
  document that says `pump feeds`.

### Cost, on 1,000 and 10,000 records

A scratch test (not committed) seeded, per size and seed 42, as many `IndexedDocument` cards,
`Passage` records (Aura's document DDL, StandardAnalyzer) and `FACT` edges (EnglishAnalyzer), each
text 40 words long. 1 in 50 carries `pump feeds`, 1 in 50 `feeds pump`, 1 in 50 `pump quickly
feeds`, and 30% of the rest carry both words apart, so the engine's candidate set is wide.

- **Documents:** `DocumentIndex.ExactTermDocuments` itself, limit 10 (a candidate pool of 40).
- **Memory:** the exact lane's statement shape alone, `SELECT @rid, $score FROM FACT WHERE
  SEARCH_INDEX('FACT[statement]', :query) = true AND $score >= 0 LIMIT 200`, without the
  validity conditions and exclusions `exactMemoryRIDs` adds.

Median of 7 runs, on the development host, one server at a time:

| Records | Query | `ExactTermDocuments` 26.11.1 | 26.12.1 | Memory statement 26.11.1 | 26.12.1 |
|---|---|---|---|---|---|
| 1,000 | `"pump feeds"` | 8.9 ms, 3 passages | 8.2 ms, 20 passages | 4.2 ms, 200 rows | 10.6 ms, 20 rows |
| 1,000 | `"feeds pump"` | 8.7 ms, 3 passages | 12.4 ms, 20 passages | 3.4 ms, 200 rows | 7.5 ms, 20 rows |
| 10,000 | `"pump feeds"` | 29.0 ms, 3 passages | 28.1 ms, 40 passages | 10.4 ms, 200 rows | 42.7 ms, 200 rows |
| 10,000 | `"feeds pump"` | 36.9 ms, 3 passages | 27.2 ms, 40 passages | 7.7 ms, 200 rows | 34.5 ms, 200 rows |

- **Documents: the same time, and more carriers found.** On 26.11.1 the pool of 40 filled with
  records holding the words apart, which the Go check then dropped: 3 carriers reached the agent
  where 20 (at 1,000) exist. On 26.12.1 the pool holds carriers only, up to its cap of 40.
- **Memory: the phrase check costs time.** The exact lane's statement is 2.2 to 4.5 times slower,
  up to 43 ms at 10,000 edges, because 26.12.1 checks the positions of every candidate (#12476).
  It returns carriers only, where 26.11.1 filled its 200 rows with any record holding both words.

## Saved views

- **The dev host.** Its ArcadeDB holds `aura_memory` alone, with no types at all, so there is no
  `DocumentSavedView`. The lab VM's views are read separately (the controller's step).
- **The test fixtures.** The only multi-word phrase in `internal/docfields`' tests is
  `penale giornaliera`, and its fixture passages hold the two words in order and adjacent. Its
  meaning does not change.

## The way back, measured

1. **The dev host's archive.** The newest `aura_memory-backup-20261210-093156064.zip` (979 bytes,
   SHA-256 `63e04881…`) was copied out of `aura_aura-arcadedb-backups` through a read-only mount.
   The dev host's `aura_memory` is empty, so the archive holds only its configuration, schema and
   a `dictionary.0.65536.v1.dict`.
2. **Restore on 26.11.1.** `drop database aura_memory`, then `restore database aura_memory
   file:///home/arcadedb/backups/<archive>`, as `scripts/restore_drill.sh` does: `ok`, 0 types.
3. **Seed on 26.11.1, through Aura's code.** `TenantClients.For` provisioned a tenant database
   (`mem_30000000_…aaaa`) with the full memory schema (68 indexes). `UpsertFact` wrote 150 facts
   and `ApplyConversationProjection` 60 turns in 3 conversations, all embedded by EmbeddingGemma
   at 768 dimensions.
4. **26.12.1 opens the volume.**
   - It logs, for each database, that its dictionary "is relabelled format version 2, so a build
     before this one refuses to open the database instead of reading those arrays as null
     (issue #12234)", and `dictionary.0.65536.v1.dict` becomes `.v2.dict`.
   - Counts, full-text counts, index names and validity, and the top-10 neighbours on both vector
     indexes are the same as on 26.11.1. Two distances differ in the sixth decimal.
5. **26.12.1 writes** one fact and one turn through the same Go calls, each with a 768-d
   embedding. Each is its own nearest neighbour at distance 0.
6. **Control.** 26.11.1 on a copy of that volume, not renamed, exits 1 at boot:
   `Dictionary '…/aura_memory/dictionary.0.65536.v2.dict' was written with format version 2, which
   this version of ArcadeDB cannot read (latest known is 1)`.
7. **The rename.** With the server stopped, every `databases/*/dictionary.*.v2.dict` was renamed to
   `.v1.dict`, as UID 1000, and 26.11.1 started.
   - It was ready in 2.1 s, with 0 `SEVERE` lines and 0 exceptions in its log.
   - Its counts (151 facts, 61 turns, 162 entities, 4 conversations, every record embedded),
     full-text counts and 68 valid indexes are those 26.12.1 left.
   - Both records 26.12.1 wrote read back at 768 floats, and each is still its own nearest
     neighbour at distance 0.
   - Of the 8 top-10 lists, 7 are the same as before the stop. In the eighth, the 26.12.1 turn's
     vector over `FACT[embedding]`, the 26.12.1 fact is missing, though it ranked first at
     distance 0.115 and every other candidate is at 0.75 or more. Three repeats on 26.11.1, and
     a 26.11.1 restart, gave the same lists.
   - 26.12.1 started again on the same volume, after 26.11.1 had opened it, gives the same lists
     as 26.11.1, the miss included. So the miss follows a reload of the vector graph that 26.12.1
     wrote, not the version that reads it. Step 9 measures each version alone.
8. **A 26.12.1 archive on 26.11.1.** `trigger backup` on 26.12.1 wrote a 751,851-byte archive
   holding a `.v2.dict`.
   - `restore database` on 26.11.1 answers 500 with the same `DatabaseMetadataException`.
   - The restore still leaves the extracted directory in `databases/`, and the next 26.11.1 boot
     exits 1 on it. A failed restore must be removed by hand before a restart.
   - Renamed to `.v1.dict` inside that directory, the copy opens on 26.11.1 with 151 facts, 61
     turns, every record embedded, the marker found by full-text, and 0 `SEVERE` lines.
9. **Restart controls, one version per volume.**
   - **Setup.** Each run gets a fresh volume. On it, one version seeds the tenant of step 3
     (150 facts, 60 turns), waits 20 s, and writes the marker fact and turn through `UpsertFact`
     and `ApplyConversationProjection`. It then optionally waits 30 s, reads the 8 top-10 lists of
     step 7, stops with `docker stop -t 120` (1 to 2 s), starts the same image, and reads the
     lists again.
   - **What a list shows.** The table gives the marker fact's place in the list of step 7 (the
     marker turn's vector over `FACT[embedding]`). When the fact is there, it is #1 at 0.115, and
     every other candidate is at 0.747 or more. The other 7 lists are the same before and after
     every restart.
   - **The run left out.** One more 26.12.1 run without a wait is not counted: its seed wrote
     nothing, and the index held 1 vector.

   | Version alone | Wait before the stop | Before the stop | After the restart |
   |---|---|---|---|
   | 26.12.1 | none, 3 runs | #1, #1, #1 | absent, #1, #1 |
   | 26.12.1 | 30 s, 2 runs | absent, #1 | absent, #1 |
   | 26.11.1 | none, 2 runs | absent, absent | absent, absent |
   | 26.11.1 | 30 s, 2 runs | absent, absent | absent, absent |

   The stats are from ``SELECT FROM schema:index:`FACT[embedding]` ``; `schema:indexes` returns
   them as null. The engine exposes `graphRebuildCount`, which counts per session, but no time of
   the last rebuild.
   - **26.12.1, no wait.** Before the lists, `deltaVectorsCount` is 1, `graphNodeCount` 150 and
     `graphRebuildCount` 1 (the rebuild after the seed). The 8 lists leave the delta at 1, so no
     search rebuilds the graph, and the delta buffer is scanned exactly, which is why the fresh
     fact is always found before the stop.
   - **26.12.1, at the stop.** The server builds and writes a 151-node graph ("Built graph for
     index"). After the restart it loads that graph from disk ("Loaded graph from disk: 151
     nodes"), with `deltaVectorsCount` 0 and `graphRebuildCount` 0.
     - In one run the build left 1 of the 151 vectors unreachable. The engine serves such a
       vector from the delta scan and records it in the graph manifest (its log cites #7190).
       `unreachableGraphNodes` is 1 after that restart, and that run kept the fact.
   - **26.11.1, no wait.** Before the lists the stats are the same as 26.12.1's (delta 1, 150
     nodes, 1 rebuild). After the lists the delta is 0, there are 151 nodes and
     `graphRebuildCount` is 2: the first search rebuilt the graph, and its walk misses the fact
     from then on, before any restart.
   - **A 30 s wait, either version.** Before any list: delta 0, 151 nodes, `graphRebuildCount` 2.
     The inactivity rebuild has run, so the fact is served by the graph on both versions. On
     26.12.1 the wait makes no difference to the outcome; on 26.11.1 it only moves the rebuild
     earlier.

   - **Reading.** The miss follows a graph build that contains the fresh fact, not the version.
     - 26.11.1 builds that graph at the first search after a write, and lost the fact in 4 of 4
       builds.
     - 26.12.1 keeps a fresh write in the exactly scanned delta until the inactivity rebuild or
       the build at the stop, and lost the fact in 2 of 5 builds.
     - So the behaviour predates 26.12.1. Upstream it is
       [#14272](https://github.com/ArcadeData/arcadedb/issues/14272), open (bug, vector,
       severity:minor, reproduced on 26.12.1-SNAPSHOT): `vector.neighbors` on a small LSM_VECTOR
       index leaves exact copies or the nearest vectors out of the top-k. This case is posted
       there ([the case](https://github.com/ArcadeData/arcadedb/issues/14272#issuecomment-7584405043),
       [a standalone reproduction](https://github.com/ArcadeData/arcadedb/issues/14272#issuecomment-7586998822)),
       and it stays an open ledger item.
     - [#7190](https://github.com/ArcadeData/arcadedb/issues/7190) (closed), an unreachable
       vector lost after a reopen, is the case 26.12.1 now serves from the delta scan.

## Time to healthy

26.12.1's first boot on the 26.11.1 volume of step 4, the relabel of two dictionaries included,
answered `/api/v1/ready` 204 in 4.3 s, against compose's 160 s window (40 s start period, then
12 checks 10 s apart).

## `where` with a bound parameter

`vector.neighbors('Doc[embedding]', :v, 40, { where: { embed_space: :space } })`, grouped by
`embed_space`, on 60 rows (20 in `b`, 40 in `a`), identical on 26.11.1 and 26.12.1:

| `params.space` | Rows |
|---|---|
| `b` | 20, all `b` |
| `a` | 40, all `a` |
| `zzz` (no rows) | 0 |
| The literal `'b'` | 20, all `b` |

## Trivy

`aquasec/trivy` 0.76.2, `image --severity HIGH,CRITICAL` on the 26.12.1 digest: 0 findings in 87
targets (Alpine 3.24.4 and 86 jars). `arcadedb-ha-raft-26.12.1-shaded.jar` now shades
netty-handler 4.1.139.Final (its `pom.properties`), not 4.1.136.Final, so the
`.trivyignore.yaml` entry for CVE-2026-75595 can go when the pin moves.

## The lab VM's restore point (2026-12-11, before the push)

A declared one-time safety step over SSH, on the operator's go-ahead, with the VM still on
`arcadedata/arcadedb:26.11.1@sha256:22a04989…`. Each of the server's three databases got a fresh
`trigger backup <db>` at 12:46Z, copied out of its rotating directory into
`/home/arcadedb/backups/pre-26-12-1/` (volume `aura_aura-arcadedb-backups`):

| Database | Archive bytes | SHA-256 |
|---|---|---|
| `mem_448ddbe1_…` (the operator) | 6,537,736 | `bd2055d37ef9e86a…` |
| `mem_00000000_…_000000000039` | 63,501 | `21b70154353fbeca…` |
| `aura_memory` | 957 | `54c6d9a9f6698988…` |

**Proved once on a copy.** A throwaway container of the VM's own 26.11.1 image, the backups volume
mounted read-only and `arcadedb.server.restoreImportAllowLocalUrls=true` (a `file://` restore is
refused without it), restored the operator's archive with `restore database … file:///…`. Its counts
equal the live database's: `FACT` 43, `Entity` 37, `Conversation` 127, `ConversationTurn` 710,
`IndexedDocument` 1, `Passage` 0, `DocumentFields` 0. The container was removed.

**The dev host**, the same day: `trigger backup aura_memory` (979 bytes, its only database) copied
into its own `backups/pre-26-12-1/`, then `docker compose up -d --no-deps arcadedb` on the pin:
healthy in 6 s, `/api/v1/ready` 204, 0 `SEVERE` or exception lines; the boot log relabels
`aura_memory`'s dictionary to format version 2 (issue #12234), the one-way step the way back above
undoes.

The mini-PC 192.168.1.225, the other edge host, was unreachable from the development host: it has
no restore point of its own beyond its rotating hourly backups, and it takes the pin at its next
idle apply.

## E2E on the lab VM (2026-12-11, 26.12.1 on the JVM)

The operator applied `45be85d25` from the cockpit. The updater pulled the images at 13:32Z, started
`arcadedata/arcadedb:26.12.1@sha256:6d1f6651…` at 13:34:16Z, healthy in about 4 s, with the three
databases' dictionaries relabelled to format version 2, then `aura` (no floor refusal), and at
13:36:10Z restarted `aura` a second time and reported "the appliance is healthy" at 13:36:29Z. It
also removed the 26.11.1 image as superseded by its pin: the way back starts by pulling it again.
`SEVERE` lines: 0. The agent was the VM's own model, driven through `/agent/run` with the
operator's account; the test document was a project one (`aura-misura-fase-a-task1.md`, a pump
sentence with the code `ZEFIRO-2612` and this file's phrase section).

| Scenario | What the agent did | Result |
|---|---|---|
| Document search with citations | `document_search`, `document_open`, `search_files` | "linea tre", the file and its sentence quoted |
| Exact name in documents | `document_search` `"\"ZEFIRO-2612\""`, `exact_terms` set | the one file and the sentence |
| Memory write | `memory_upsert_fact`, linked to the existing ArcadeDB entity | stored |
| Recall from a new conversation | `memory_recall` | "Ottavio Brambilla", with the fact's time |
| Exact name in memory | `memory_recall` `"\"Ottavio Brambilla\""`, entity set | the one fact |
| Period recall of the day | `memory_recall` mode `period`, the local day | **1 of 7 conversations** (see below) |
| ArcadeDB restart mid-session | `docker restart aura-arcadedb`: healthy in 5 s, 0 `SEVERE` | recall again correct |
| Period recall after the restart | the same call | all 8 conversations, with times and topics |
| Forget | `memory_forget` behind its approval card, approved once | 1 entity, 1 fact; nothing else touched |

**The library's content search** (`/api/documents?search_mode=content`): `pompa alimenta la linea`
finds the document, `linea alimenta la pompa` finds nothing. 26.12.1's phrase semantics, live.

**The first period recall.** Asked at 13:37:22Z, it returned one conversation (3,003 bytes, the
12:08Z digest), though the 12:18Z conversation and five of the test's were already written: their
RIDs (`#44:120833`…`#44:120844`) precede the call's own turn. The same statement run by hand a
minute later, with and without the active-conversation exclusion, returned all of them, and so did
every run after. A throwaway 26.12.1 on the VM, fed the pre-upgrade archive, returned 8 turns in 2
conversations for the previous day on its first boot and after a restart, with and without the
exclusion. The miss is not reproduced and its cause is not isolated.

**Cleanup.** The fact and its entity were forgotten through the agent (the only card approved:
`memory__memory_forget`, once). The nine conversations and the document (trashed, then purged) were
deleted. ArcadeDB then held 0 `Passage`, 0 `IndexedDocument`, 0 open `[aura-misura]` facts, no
`Ottavio Brambilla` entity and no turn after 13:30Z.

## What this does not show

- **A recall rate.** Step 9 is 9 counted runs on 151 synthetic facts, one query vector per list,
  and the graph builds are nondeterministic. "4 of 4" against "2 of 5" says the miss is older
  than 26.12.1, not that 26.12.1 recalls better, nor how often either misses on the VM's data.
  Whether the index stats cover every bucket of the type was not checked.
- **The fix, beyond the live tiers.** Task 0's file holds its own limits; the rerun here adds only
  the four tests on 26.12.1 with the twins in place.
- **The phrase senders beyond their tests.** The live tests above cover the library's content
  search and the documents' exact lane. The memory exact lane's own path (`exactMemoryRIDs`) was
  measured only as its statement, in the cost table.
- **`TestMemoryCrossDenyThroughTheMCPBoundary`** ran on neither version: it needs Postgres.
- **The lab VM beyond its E2E.** The E2E above opened its databases with 26.12.1 and drove the
  agent through them; it did not read its saved views or measure recall on its whole corpus.
- **The document schema across the way back.** The rename was measured on a memory database
  only, with 211 records: not `Passage`, `IndexedDocument`, `DocumentFields` or a large graph.
- **Time to healthy on real data.** 4.3 s was a small volume with two databases.
- **Why the first period recall after the upgrade missed six conversations.** See the E2E.
- **Bolt beyond the probe above and the ingest suite.**
- **Load, arm64, and the native image.**

## Task 2: the native image and the CPU floor (2026-12-11)

This section moved to [2026-12-11-arcadedb-26-12-1-native.md](2026-12-11-arcadedb-26-12-1-native.md)
on 2026-12-11, with the p4 and p5 corrections of the Task 2 review folded in, together with the minors its review raised. Task 3, the unscoped document query's
`where`, is in [2026-12-11-arcadedb-26-12-1-vector-where.md](2026-12-11-arcadedb-26-12-1-vector-where.md).
