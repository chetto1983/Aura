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

Task 2's "Measure first" of [the phase A plan](../plans/2026-12-10-arcadedb-26-12-1-phase-a.md),
on throwaway servers and on the development host's own `arcadedb` service. It is not an acceptance
run: the push, CI and the lab VM's E2E are the next steps, and the controller's.

**Verdict: compose moves to the native image of 26.12.1, and the installer refuses an amd64 CPU
below x86-64-v3, with one open concern for the controller before the VM: the heap's floor under
an hour of load.** By upstream #13737's metric it rose a fitted +153 MiB/h (+1.85/h relative,
against the issue's 0.05/h limit), while the process's resident memory stayed flat and nothing
came near the limit ("Memory: the soak"). One hour cannot tell retained memory from a collector
that collects late. The rest:
- Aura's live tiers give the JVM's results test by test, and the ingestion suite passes 273 of 273
  on both runtimes, leaving identical databases.
- A real volume moves native, JVM, native with the same types, indexes, counts and full-text
  answers, and the same vector neighbours in the same order; only a fifth-decimal distance differs
  on the JVM.
- Compose's four settings all take effect as trailing `-D` arguments, and each negative control
  fails without its setting.
- Two findings:
  - **Trivy scans nothing in the native image** (no OS, no jars), so the security scan's gate
    passes on it blind.
  - **The read-only caveat did not reproduce.** 26.12.1 native refuses every nested write tried
    through `/api/v1/query`, as the JVM does; both advisories list 26.11.1 as patched.
- Native is 24% to 59% slower than the JVM on the fused document query here (1.1 to 2.3 ms a
  query), and faster on the memory full-text statement.

### Setup

- **Host.** The development host (i7-11850H, 16 logical CPUs, WSL2), Docker driven from WSL.
- **Images.**
  - Native: `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa4cfd5657d43bd80a0536bbf5344541a3362ae3d9beb513d3e0b035b1`,
    build `137eb41366479e84b2d7233b9114d0989ff39125`, "Substrate VM 25.0.2 (GraalVM CE 25.0.2+10.1)".
  - JVM, the fallback: `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`,
    build `c55540759ba455cde88f8232567779a6142e9984`. The two images report different builds of
    26.12.1, as [the native probe](2026-12-10-arcadedb-26-12-1-native-probe.md) noted.
- **Settings.** Compose's four, as the new `command:` passes them: `rootPassword`,
  `defaultDatabases=aura_memory[]`, `restoreImportAllowLocalUrls=true` and the Bolt plugin, as
  trailing `-D` arguments to the native entrypoint, and in `JAVA_OPTS` (with
  `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`) for the JVM runs. `--memory 3g`, named volumes for
  `databases/`, `config/` and `backups/`, and `docker/arcadedb/backup.json` mounted read-only.
  The root password was a throwaway one. Every container and volume carried the `adbt2-` prefix.
- **Embedder.** A throwaway EmbeddingGemma on CI's CPU image (`ghcr.io/ggml-org/llama.cpp:server-v1.1.1@sha256:274fd901…`,
  `-np 2`), the model volume mounted read-only, on `127.0.0.1:18081` and as `aura-llama-embed` on
  the throwaway network.
- **The code.** `master` from `1546e8ff5` to `d509d432a` (peers' commits, none in a package tested
  here), plus Task 2's uncommitted changes. The ingestion image `aura-ingest:adbt2` was built from
  that tree.
- **Load.** A peer session's pre-push `deadcode` and race tests ran on the same host. WSL stalled
  from about 16:15Z to 16:28Z with its disk nearly full and a load near 100. Wall times below are
  not a runtime comparison.

### CPU floor

- **The requirement.** ArcadeDB's `docs/native-image.md` at 26.12.1, "CPU requirements": the amd64
  binary is built with `-march=x86-64-v3` (AVX, AVX2, BMI1, BMI2, FMA, F16C, LZCNT, MOVBE) and exits
  at start on less; arm64 is built for `armv8-a` and runs on every 64-bit ARM core. There is no
  `-native-compat` Docker image.
- **The flag names.** The kernel prints LZCNT as `abm` (`arch/x86/include/asm/cpufeatures.h` at
  `cf27412f19c9`: `X86_FEATURE_ABM ( 6*32+ 5)`, CPUID 0x80000001 ECX bit 5); `avx2`, `bmi1`, `bmi2`,
  `fma`, `movbe` and `f16c` are printed as such.
- **The hosts.**

  | Host | Flags | Source |
  |---|---|---|
  | Development host | all seven, on every logical CPU | measured 2026-12-11 (`/proc/cpuinfo` in WSL) |
  | Lab VM | avx2, bmi1, bmi2, fma, movbe, f16c, abm | measured 2026-12-10 (the plan) |
  | Mini-PC 192.168.1.225 | not read | **stated, not measured**: the operator, 2026-12-11, "il mini PC è del 2026 nessun problema" |

- **The installer.** `preflight_hw` now refuses an amd64 host unless every logical CPU prints all
  seven flags, and names the missing ones. arm64 and other architectures skip the check; an
  unreadable `/proc/cpuinfo` warns and skips; `AURA_INSTALL_SKIP_HW=1` skips it with the rest. The
  updater has no CPU check: a host below v3 that takes the pin sees ArcadeDB exit at boot.
- **The wizard** (`packages/create-aura`) mirrors the core, memory and disk floors, not the CPU
  flags.

### Dependabot

`docker/lib/dependabot/docker/tag.rb` at `2e9740c20` (2026-11-12, the last commit touching it), run
in `ruby:3.4-alpine`:
- `26.12.1-native` parses as version `26.12.1` with suffix `-native`, format `normal`, not a
  prerelease.
- It is comparable with `26.12.2-native` and `27.1.1-native`, and not with `27.1.1` (the JVM tag),
  `26.12.1-native-amd64` or `26.13.1-SNAPSHOT-native`. `latest-native` is not comparable.
- So a release moves the pin along `-native` tags and never swaps it for the JVM image.
  `TestComposePinsDependabotCanMove` now requires the `-native` shape: against HEAD's JVM pin it
  fails ("which Dependabot cannot move"), against the new pin it passes.

### Every setting took effect

On `adbt2-set`, a fresh native server with the four settings:

| Setting | Check | Result | Control without it (`adbt2-neg`, rootPassword and defaultDatabases only) |
|---|---|---|---|
| `rootPassword` | root logs in; a wrong password | 200; 401 | — |
| `defaultDatabases=aura_memory[]` | databases; root's entry in `config/server-users.jsonl` | `["aura_memory"]`; `"databases":{"*":["admin"]}`; root runs DDL on `aura_memory` | — |
| Bolt plugin | a write through the neo4j driver, as CocoIndex connects | written, count 1; the log names the Bolt listener once | connection refused; the listener 0 times |
| `restoreImportAllowLocalUrls` | `trigger backup aura_memory`, then `restore database adbt2_restored file:///…` | `ok`; the restored database holds both probe types | refused: `RestoreImportUrlNotAllowedException`, "Enable 'arcadedb.server.restoreImportAllowLocalUrls'" |
| `backup.json` | the AutoBackup plugin's schedules in the log | 2 (one per database) | 0 with no `backup.json` mounted |

- **The healthcheck,** compose's `wget` line, run inside: healthy. On a closed port: unhealthy.
- **The scheduled archive.** On the soak's server (below), where no backup was triggered by hand,
  the AutoBackup plugin wrote `aura_memory`'s archive 60 minutes after the start (17:35:33Z), and
  the soak database's at 17:36:07Z, under the driver's writes: 34.9 MB written as 18.0 MB in under
  a second, retention "kept 1". `restore database soak_restored file:///home/arcadedb/backups/soak/…`
  answered `ok`: 5,020 rows (the 5,000 of the window plus one 20-row batch inserted before its
  matching delete, so a consistent cut), 6 valid indexes, and `vector.neighbors` answering 10.
- **On the dev host's service,** recreated on native at 16:43:40Z, the plugin wrote `aura_memory`'s
  scheduled archive at 17:43:41Z, and its tiered retention deleted two older archives, as it does
  on the JVM. The copy taken before the swap sits in `backups/pre-t2-native/`, outside its reach.
- **`SEVERE` lines:** 0.
- **The password's place.** It is in `.Config.Cmd` (and the process's command line), where
  `JAVA_OPTS` put it in `.Config.Env`: the same exposure to whoever can inspect the container.
- **An unknown `-D` is accepted silently**, so a typo is a setting not applied; the table above is
  how each was checked.

### Compose, both ways, on the development host

The dev host's own `arcadedb` service (its `aura_memory` holds no types), after a `trigger backup`
copied to `backups/pre-t2-native/`, recreated with `docker compose up -d --no-deps arcadedb`:

| Step | Image | Healthy after | `SEVERE` | Settings as compose resolved them |
|---|---|---|---|---|
| this task's `compose.yaml` | native | 11.7 s | 0 | `.Config.Cmd` = the four `-D` |
| HEAD's `compose.yaml` (Task 1) | JVM | 15.5 s | 0 | `JAVA_OPTS`, `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`, `ARCADEDB_OPTS_GC=-XX:+UseZGC` |
| this task's `compose.yaml` | native | 16.3 s | 0 | the four `-D` |

- Each recreate reattached the same named volumes and the same three anonymous ones (`config/`,
  `log/`, `replication/`), as the updater's `up -d` does.
- The native logs `MAXRAM=2.40GB` under compose's 3 GB; the JVM `MAXRAM=768.00MB`.
- Files under `databases/` not owned by 1000 on the native service afterwards: 0 (10 owned, the
  control).
- This proves the mechanics only. The data across the swap is "A real volume, both ways".
- The dev host is left on native.

### Live tiers

`go test -tags arcadedb_integration -p 1 -count=1 -json ./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`,
one fresh server at a time, Task 1's environment (no `AURA_DB_URL`).

| | native 26.12.1 | JVM 26.12.1 |
|---|---|---|
| Tests and subtests | 1782 passed, 1 failed | 1780 passed, 2 failed, 1 skipped |
| `SEVERE` lines | 0 | 0 |
| `WARNING` lines | 3 | 5 |
| Wall time (contended) | 678 s | 1185 s |

- **The common failure** is `TestMemoryCrossDenyThroughTheMCPBoundary`: `AURA_DB_URL is not set`.
- **The JVM's extra failure and skip** are `TestAgentMemoryMCPLive_BatchAtomicity` and
  `TestAgentMemoryMCPLiveGraphDiagnosticsAndPath`, both "EmbeddingGemma is unreachable … context
  deadline exceeded": the library ingest below had the embedder saturated. Rerun on fresh servers
  with the embedder free, both pass on both runtimes, 0 `SEVERE`.
- So the (package, test, result) lists are the same once the embedder is reachable. The count is
  1782, not Task 1's 1762, because the tree has grown since.
- **`scripts/mcp_live_integration.sh`**, which runs the ArcadeDB compose pins with the new trailing
  arguments: the three tests pass (memory, calendar and WhatsApp isolation across subjects, and
  the CRM's two), on `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa…`, in 301 s.

### Ingest suite

Task 1's method: `make ingest-test`'s `docker run` line with `aura-ingest:adbt2`, pointed at each
throwaway server, with a scratch copy of `services/ingest` whose `tests/disposable.py` saves each
database's types, indexes (bucket suffix masked) and per-type counts before dropping it.

| | native 26.12.1 | JVM 26.12.1 |
|---|---|---|
| Result | 273 passed, 3 warnings, 102 s | 273 passed, 3 warnings, 113 s |
| Databases snapshotted before their drop | 11 | 11 |
| Types, properties, indexes and counts (20,260 records in all) | identical, file by file | — |
| `SEVERE` lines | 0 | 0 |
| Start to `/api/v1/ready` | 0.6 s | 2.7 s |

The same 273, 11 and 20,260 as Task 1's JVM runs.

### Memory: the soak

`adbt2-soak`, native, `--memory 3g`, compose's four settings and `backup.json`. A scratch driver
kept a corpus of 5,000 rows with 768-d unit vectors at a steady size for 62 minutes (#13737's
follow-up: a growing corpus measures data, not retention). Each loop: 20 inserts and 20 deletes of
the oldest, 10 embedding updates, 10 `vector.neighbors` (5 with `where`), 5 full-text and 2 phrase
searches. A sampler every 15 s read `docker stats`, the cgroup's `memory.current`, `memory.stat`
and `memory.events`, the process's VmRSS and `/api/v1/server`'s `ramHeapUsed`; the vector index's
statistics were read once a minute from minute 31.

- **Load.** 4,855 loops, 0 errors. Per-minute medians: ANN 18 ms (10 to 33), full-text 13.4 ms (3.8
  to 55), the 20-row write batch 231 ms (135 to 415).
- **Peaks.** `docker stats` 826 MiB, heap 709 MiB of a 2,458 MiB maximum, VmRSS 945 MiB, the
  cgroup's anonymous memory 781 MiB; 0 `oom`, 0 `oom_kill`.
- **The delta buffer** stayed between 149 and 625 entries while the graph rebuilt (103 to 286
  rebuilds), and drained to 0 once the driver stopped: not the unbounded buffer #13737 suspects.
- **#13737's metric**: the minimum of used heap in each 5-minute window after a 15-minute warm-up,
  and their least-squares slope per hour, relative to the first window. Over the 9 windows under
  load (16:51:31Z to 17:36:31Z) the minima were 82.5, 122.4, 154.5, 141.1, 104.9, 143.0, 207.6,
  271.5 and 134.9 MiB: **+153 MiB/h, +1.85/h relative**, against the issue's 0.05/h limit and
  the 0.326/h it reported for native. The minima are a sawtooth, not a steady rise: the lowest of
  the first four windows is 82.5 MiB, of the last five 104.9 MiB.
- **The same metric on the process**: VmRSS minima −2.0 MiB/h (flat, 267 to 412 MiB); the
  cgroup's anonymous memory +103.5 MiB/h (+0.43/h).
- The two scheduled backups (17:35:33Z and 17:36:07Z) fall in the ninth window, inside the fit.
  A tenth window (17:36:31Z to 17:41:31Z) holds the driver's last minute or two, then the restore
  and drop of `soak_restored`; it is out of the fit (with it: +128 MiB/h, +1.55/h).
- **Idle afterwards** (from 17:39:16Z, no driver, `soak_restored` already dropped): used heap rose
  6 to 10 MiB a minute from the samplers' own requests, until one collection took it from 333 to
  232 MiB. So the sampled "used heap" carries garbage not yet collected (the serial collector has
  2.4 GiB of room), and the floor after the load, with only the soak's database and
  `aura_memory` open, is 232 MiB, above the early windows' 82 to 150 MiB.

**An open concern, not a pass.** The fitted slope is far above #13737's limit, while the process's
resident memory did not grow. One hour cannot tell retained memory from a collector that runs
late. There was no JVM control under the same driver, it is a single run, and nothing came near
the 2.4 GiB heap maximum, so whether the heap is reclaimed there or the container is killed is
unmeasured. The run that would tell them apart: the same driver on native under a tight
`--memory` (1 GB, say) for some hours, watching `oom_kill` and the floor after each collection.

### Memory under a real ingest

A sampler every 15 s on the library server (`adbt2-lib`, native, `--memory 3g`) while CocoIndex
ingested 34 documents (the two retrieval-eval corpora: 561 passages, every one embedded) over Bolt
in 1,226 s: `docker stats` peaked at 204 MiB, the heap at 174 MiB, the cgroup's anonymous memory at
188 MiB, with 0 OOM events. The ingest was slow because the CPU embedder was shared, not because
of ArcadeDB.

### Restart under write load

A fresh native server (`adbt2-rst`, `--memory 3g`) under the soak's driver for 4 minutes,
`docker restart -t 10` 65 s in:
- ready again 4.0 s after the restart began, with a graceful stop;
- the driver lost 3 calls ("connection refused", "connection reset"), took its key window from the
  data and went on: 274 loops, 0 errors in the other minutes, ANN and full-text medians unchanged
  after the restart (16-18 ms and 5-6 ms);
- afterwards the window was whole: 5,000 rows, keys 7,200 to 12,199, under the unique index on `k`;
- the 6 indexes (unique, full-text, vector, and their bucket sub-indexes) valid, 0 `SEVERE`.

### A real volume, both ways

One volume (`adbt2-lib`'s) holding:
- `aura_memory`, restored from a 26.11.1 archive (Task 1's way back) and moved from the v1 to the
  fixed-width v2 dictionary;
- two memory tenants provisioned and written through `internal/arcadedb` by a scratch test (not
  committed): `mem_…aaaa`, partial (27 facts, 139 records), and `mem_…aaab` (150 facts, 60 turns,
  180 entities, 690 records);
- the library `mem_…bbbb`: the 34 documents above, ingested by CocoIndex over Bolt;
- `facets_trial`, 489 documents.

Four phases on the same volume: native; native restarted (the control); the JVM; native again.
In each: a snapshot of every database (types, properties, indexes and their validity, per-type
counts, full-text answers, and the `top10` of `vector.neighbors` from a fixed probe on each vector
index), the latency runs below, `SEVERE` and file ownership.

| Phase | Snapshot against the first native | `SEVERE` / `WARNING` | Files under `databases/` not owned by 1000 |
|---|---|---|---|
| native | — | 0 / 3 | 0 (355 owned) |
| native, restarted | the same, every database | 0 / 3 | 0 (360 owned) |
| JVM | the same, but for a vector distance (below) | 0 / 5 | 0 (360 owned) |
| native again | the same, every database | 0 / — | 0 (360 owned) |

- **The JVM's difference**: in each `mem_*` database, one distance in the fifth decimal (0.26028
  against 0.26027, 0.12679 against 0.1268, 0.01498 against 0.01497, 0.02061 against 0.02062), with
  the same RIDs in the same order in every `top10`. Rounding between the two builds, not a change
  in what is found. Native after the JVM gives the first native's numbers back exactly.
- `aura_memory` and `facets_trial` are the same in every phase.

### Latency

`TestFusedQueryVariants` on the library database, once in each phase, with the host's load average
at 3.5 to 6.6 from a peer session's work:

| Median of the shipped query | native | JVM | native, after the JVM |
|---|---|---|---|
| qrels (20 questions) | 6.5 ms | 4.5 ms | 5.6 ms |
| complex_qrels (34 questions) | 6.2 ms | 3.9 ms | 5.7 ms |

- Recall is the same on every runtime and in every variant: qrels r@1 0.650, r@3 0.850, r@10
  1.000, MRR 0.768; complex_qrels 0.853, 1.000, 1.000, 0.926. The variants' "identical" counts are
  equal too.
- So native is 24% to 59% slower on the fused query here: 1.1 to 2.3 ms a query.
- The exact-term path (`ExactTermDocuments` on 16 questions): document median 4.4 ms native,
  3.4 ms JVM, 3.1 ms native again. The memory full-text statement: 0.6 to 1.1 ms native, 2.0 to
  2.9 ms JVM, with the same rows (25, 25, 21, 25).
- One run a phase on a loaded host: an indication, not a benchmark.

### The read-only door

GHSA-84m7-76gh-rm42 and its addendum GHSA-ww64-52x2-w3x2 reported that native 26.10.2 ran writes
nested in a SELECT through `POST /api/v1/query`; both list 26.11.1 as patched. On fresh 26.12.1
servers, each with one row in `T`:

| Sent to the read-only door | native | JVM |
|---|---|---|
| `INSERT INTO T SET a = 2` | 400 | 400 |
| `SELECT (INSERT INTO T SET a = 3) AS r FROM T LIMIT 1` | 400 | 400 |
| `SELECT FROM T LET $y = (INSERT INTO T SET a = 4)` | 400 | 400 |
| `SELECT FROM (INSERT INTO T SET a = 5)` | 400 | 400 |
| `SELECT FROM T WHERE a IN (SELECT a FROM (INSERT INTO T SET a = 6))` | 400 | 400 |
| `PROFILE INSERT INTO T SET a = 7`, `PROFILE CREATE VERTEX T SET a = 8` | 400 | 400 |
| sqlscript `LET $x = (INSERT INTO T SET a = 9); RETURN $x` | 400 | 400 |
| openCypher `CREATE (n:T {a: 10}) RETURN n`, and a `MATCH … CREATE` | 400 | 400 |
| the GET form, `GET /api/v1/query/<db>/sql/<the LET insert>` | 400 | 400 |
| Rows of `T` afterwards | `[1]` | `[1]` |

Every POST answer is `QueryNotIdempotentException`. These are 11 shapes (10 POST, 1 GET), not the
addendum's 210, and only as root.

### Trivy

`aquasec/trivy` 0.76.2, `image --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed`, as
`security-scan.yml` runs it:
- **Native: nothing scanned.** "Supported files for scanner(s) not found", no OS detected, 0
  results. The image is BusyBox plus one static 1 GB binary (`/home/arcadedb/bin/arcadedb`), with
  no `/etc/os-release` and no `lib/` of jars, so the gate's `--exit-code 1` passes without having
  looked at anything.
- **JVM, the same release:** Alpine 3.24.4 and its jars, 0 fixable HIGH or CRITICAL.
- So once the pin is native, CI's image scan no longer sees ArcadeDB's dependencies. The JVM image
  of the same release scans clean, but it is a different build (above).

### The drill's in-container commands

The native image links no `find`, `sort`, `stat` or `rm`, which `scripts/restore_drill.sh` ran in
the ArcadeDB container. It now calls them as `busybox <applet>` through one helper, `arcade_sh`.
- On `adbt2-set` (native) and on the JVM image: the archive listing, `stat -c "%s %Y"` and
  `rm -rf` all answer; plain `find` and `sort` on native are "not found".
- `arcade_sh` and `arcade_latest_archive` themselves, loaded from the script and run against the
  dev host's native service through `docker compose exec`: the latest archive, the existence check
  true and false, `stat`, and a probe directory made and removed. A missing applet under
  `sh -eu` exits 127.
- The whole drill (Postgres, Garage, sidecars) was not run: it is CI's DR job.

### What Task 2 does not show

- **The lab VM and the agent.** The push, CI on the SHA, the updater's move from the JVM pin to
  native on a real volume, and the E2E are the controller's next steps.
- **Whether the heap's floor levels off.** One hour, one run, no JVM control, nothing near the heap
  maximum (the soak above).
- **The mini-PC's CPU.** Stated by the operator, not measured. The updater has no CPU guard, so a
  host below v3 would find out at boot.
- **arm64.** Not run: the image is multi-arch and `preflight_cpu` skips arm64, but no arm64 host
  booted it. It is proved later on the customer's DGX Spark.
- **Security scanning of the native image.** Trivy sees nothing in it (above).
- **The read-only door beyond the 11 shapes** above, or as a tenant user.
- **Latency on a quiet host,** or on more than one run a phase.
- **The project's own library.** The 34 eval documents stood in for it: ingesting the 523
  documents on the shared CPU embedder was too slow, and that run was stopped.
- **The whole restore drill.** Only its in-container commands.
- **The two ingest E2E scripts end to end.** `ingest_reconcile_e2e.sh` and `ingest_media_e2e.sh`
  were syntax-checked, and their new password source, `ingest_container_env ARCADEDB_PASSWORD`,
  was run against the dev stack: it returns the password the native server's `.Config.Cmd`
  carries. The scripts themselves were not run.
