# ArcadeDB 26.12.1: the unscoped document query filters its space with `where`

Task 3 of [the phase A plan](../plans/2026-12-10-arcadedb-26-12-1-phase-a.md), measured on
2026-12-11 on throwaway servers. It is not an acceptance run: the push, CI and the lab VM's E2E
are the controller's. Tasks 1 and 2 are in
[the phase file](2026-12-10-arcadedb-26-12-1-phase-a.md) and
[the native file](2026-12-11-arcadedb-26-12-1-native.md).

**Documentation read first.** `reference/extended-functions/vector.adoc` of
`ArcadeData/arcadedb-docs`, the options table of `vector.neighbors` (`where`, "since 26.11.1"), and
its two TIPs; and `concepts/vector-search.adoc`, "Filtered Search" and the paragraph on `filter` or
`where` widening the fetch (since 26.12.1, #12716). What they say, which the code comment cites:
- `where` is a map of property to value, every entry holding with the SQL `=` semantics, or a SQL
  condition. It is tested on each candidate the search meets; a `filter` subquery loads every
  record in scope on each call.
- "Prefer `where` to a `filter` subquery when the restriction is a property of the records and
  keeps a sizeable share of them." A predicate that keeps few or none leaves the walk short of `k`,
  and the search then tests every indexed record once: the cost the `filter` subquery pays every
  call. The query's timeout is checked before each record tested.
- When the equalities of the predicate cover an `LSM_TREE` index (`embed_space` has one), the search
  lists the matching records through the index as soon as it sees the predicate keeps few
  (`arcadedb.vectorIndex.prefilterMaxSelectivity`, 20% by default) and scores them directly.
- Since 26.12.1 the search keeps widening its fetch (x8 a step, up to 100,000 candidates per
  bucket) until `k` records satisfy the restriction.

## Setup

- **Servers.** `adbt3-arc`: `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa…` (the pin), compose's
  four settings as trailing `-D` arguments, `--memory 3g`, a named volume, on a private network, with
  a throwaway root password. A throwaway Garage v2.6.0 (`adbt3-garage`) and a CPU EmbeddingGemma
  (`ghcr.io/ggml-org/llama.cpp:server-v1.1.1`, the dev host's model volume read-only, `-np 2 -c 4096`).
  The dev host's own `arcadedb` was not touched.
- **The library.** The dev host's ArcadeDB holds only `aura_memory`, so the libraries of the
  2026-10-17 measurements (7,798 passages; the office, complex and code indexes) do not exist
  there, and Task 2's `adbt2-lib` was removed with its volume. The library was rebuilt as Task 2
  built it: the 34 files of `scripts/fixtures/document_retrieval_eval/{corpus,complex_corpus}` put in
  the Garage bucket and ingested by `python -m ingest.app` (`aura-ingest:edge` image with
  `services/ingest` at HEAD mounted) over Bolt: **561 passages and 34 cards, all stamped
  `es1-e0aa6accf0b79c6b`**, which is the space the bench's embedder reports (checked before the runs, not
  assumed). The first ingest attempt ran the embedder with 1,024 tokens per slot and 10 files
  failed; the second, with 2,048, indexed 34 of 34.
- **The bench.** `TestFusedQueryVariants` (tag `retrieval_eval`), `AURA_BENCH_IDENTITY` the library's
  identity, `AURA_BENCH_PILOT` each question set below. The statement under test is the new `where`
  one against the old one, at the tree of Task 2's commits with only the bench's new variant.

## Measure first: `where` against the filter subquery

The old statement is "shipped" in the table, `where space map` is the new one. One run per question,
median over the questions. The host also ran other work; the pairs below were run back to back.

| Question set | Questions | shipped (filter subquery) | `where` | `where` identical to shipped | r@1 / r@3 / r@10 / MRR, both |
|---|---|---|---|---|---|
| qrels (office) | 20 | 5.3 ms, 6.6 ms | 3.9 ms, 4.8 ms | 20/20, 20/20 | 0.650 / 0.850 / 1.000 / 0.768 |
| complex_qrels | 34 | 5.4 ms, 6.0 ms | 3.9 ms, 4.4 ms | 34/34, 34/34 | 0.853 / 1.000 / 1.000 / 0.926 |
| document-retrieval-order-pilot | 16 | 5.2 ms | 3.7 ms | 16/16 | 0 (its gold documents are not in this library) |
| qrels, after `docker restart` of the server | 20 | 5.1 ms | 3.9 ms | 20/20 | 0.650 / 0.850 / 1.000 / 0.768 |

- **Same answers, on every question.** Each `where` row is, ordered passage for ordered passage,
  the filter subquery's, and so is every metric. The recall matches Task 2's on the same library
  (qrels 0.650 / 0.850 / 1.000 / 0.768, complex 0.853 / 1.000 / 1.000 / 0.926), which is also what
  shows the runs are not vacuous: the bench logs the gold document's rank among 5 to 7 answers a
  question, never an empty answer set.
- **`where` is 26% to 31% faster here,** 1.2 to 1.8 ms a query, in every pair. On the 7,798-passage
  library of 2026-10-17 the gap was 29 ms (JVM snapshot: 43.7 to 14.5 ms); the gap grows with the
  library, because the subquery loads every passage of the space on each call. These 561 passages are
  1/14 of it.
- **After a restart** (`docker restart -t 10`, ready in a few seconds), with the vector index
  reloaded from disk, the answers and metrics are the same.
- **Upstream #14272** (a fresh record missing from a top-k after a graph build) was not met: no gold
  question missed on one variant and not the other.

### What the engine does with a space it should not match

`where: { embed_space: :space }` bound as a parameter, on a 61-passage type with the production
indexes (`embed_space` `NOTUNIQUE NULL_STRATEGY INDEX`, `LSM_VECTOR`), 30 passages in each of
spaces `A` and `B` and one with no space (`probe_where.py`):

| `:space` | rows (k = 10) |
|---|---|
| `A` / `B` | 10, every one of that space |
| `''` (blank) | 0 |
| a space that does not exist | 0 |
| `null` | 0 (the unstamped passage is not returned either) |
| `A' OR 1=1 --` | 0 |
| `A } , filter: 1` | 0 |
| the parameter not supplied | an error naming it (`CommandParameterMissingException`) |
| k = 0 / k = 1 / k = 100 (30 in the space) | 0 / 1 / 30, all in the space |

So a space string that slipped past Go's check (`bindDense` already refuses a blank one) would
match nothing, not everything, and the value is bound, never concatenated.

`PROFILE` shows `vector.neighbors` as one projection, so **which plan the engine ran** (the graph
walk or the `embed_space` index listing) cannot be observed from SQL. It is inferred from the
documented threshold: one space in the library keeps about 100%, the graph walk; a space of 50
beside 500 keeps 9%, under the 20%, the index listing.

## What this does not show

- **The 7,798-passage library and the code indexes.** They are not on this host. The plan's "16 of 16
  of the large library" and the code gold sets (English, Italian, find-by-name) were not run; the
  pilot's 16 questions ran on the 561-passage library, where they have no gold documents.
- **The size of the gain on a large library.** Measured here at 561 passages; the 29 ms of the
  7,798-passage library is the 2026-10-17 record (JVM snapshot), not re-measured on 26.12.1 native.
- **A scoped search with `where`.** It keeps its filter subquery and was not measured with `where`.
- **Which plan the engine chose,** as above.
- **The lab VM, the real agent and a real document search with citations:** the controller's E2E.
- **Coverage of `arcadedb_package_coverage`** was not re-measured: the new code is two small
  branches (`fusedDenseOptions`, `candidateWhere`'s scoped value), both run by the unit tests that
  every tier executes.

## Acceptance 2, on the committed statement

After the code commit `1131c2b76`, "shipped" is the `where` statement and `dense filter subquery` is
the old one (a scoped search's). Two runs of each set, back to back, on the same loaded host:

| Question set | Questions | shipped (`where`) | dense filter subquery | identical | r@1 / r@3 / r@10 / MRR, both |
|---|---|---|---|---|---|
| qrels (office) | 20 | 3.8 ms, 4.5 ms | 4.9 ms, 5.9 ms | 20/20, 20/20 | 0.650 / 0.850 / 1.000 / 0.768 |
| complex_qrels | 34 | 4.0 ms, 4.3 ms | 5.2 ms, 5.7 ms | 34/34, 34/34 | 0.853 / 1.000 / 1.000 / 0.926 |
| pilot | 16 | 3.5 ms | 5.0 ms | 16/16 | 0 (no gold in this library) |

Every question was answered (5 to 7 documents a question), and the recall equals Task 2's.

## The live tests (`arcadedb_integration`, a throwaway 26.12.1 native server)

`document_space_where_integration_test.go`, with the production schema (`embed_space` index with
`NULL_STRATEGY INDEX`, `LSM_VECTOR`), and the four existing `TestDocumentSpaceLive*` tests:
- **`TestDocumentSearchStaysInItsSpace`:** 50 passages in space A, 500 in B, one document in both.
  Each space, at limit 1 and 20, returns exactly the limit, only its own passages, and its own copy
  of the shared document first; a space with no passages returns 0; a search without a space is
  refused. Median 6.5 ms for A (9% of the passages, 9 runs) and 8.9 ms for B (91%): the small space
  is not the slow one. Which plan ran is not observable (above).
- **`TestWhereSpaceBoundAsAParameterNeverWidens`:** blank, unknown, null, quote-shaped and
  brace-shaped spaces return 0 rows with an unstamped passage in the type; the real space returns
  its 5.
- **`TestScopedDocumentSearchKeepsTheSubquery`:** scoped to `a3`, `a7` and a document of the other
  space, it returns `a3:0` and `a7:0` only; a prefix returns its 11; the same library unscoped
  returns 20.
- All pass. The unit tests (`FusedStatement`, `UnscopedSearches`, `DenseDocumentLegs`, and the whole
  package under `-race`) pass; they failed first, 3 of them, before `fusedDenseOptions` existed.
