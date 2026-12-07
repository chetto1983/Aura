# Documents like paperless-ngx, the graph like Graphify, both on what ArcadeDB already ships — design

**Status:** draft, written 2026-12-04 for the operator's review. Not approved; no plan derives from
it yet. Operator's ask: "prendi le funzionalità UI e UX di paperless-ngx", then Graphify, then
"guarda cosa ArcadeDB può già offrire e fondiamo tutto assieme".

## Why

paperless-ngx and Graphify are two halves of the same thing Aura already stores in one place.
Each identity has one ArcadeDB database. It holds the documents (`IndexedDocument`, `Passage`),
the operator's document fields (`internal/docfields`), and the memory graph (entities, `FACT`,
`MENTIONS`).
- **paperless-ngx** is the document manager. Its UX is lists, views, labels, suggestions,
  similar documents, notes, trash and versions.
- **Graphify** turns a corpus into a graph you explore. Its UX is communities, hubs, paths, and
  how sure each edge is.

The fusion is this. Each feature becomes a query on the database the identity already owns, with
an engine function wherever ArcadeDB 26.11.1 has one, and the documents join the entity graph so
both UIs read one model.

## Goals, non-goals, anti-goals

- **Goals:**
  - The paperless behaviours Aura lacks, each on an ArcadeDB primitive where one exists.
  - Graphify's graph views in `web/src/graph`.
  - Documents linked into the identity's entity graph.
- **Non-goals:**
  - paperless's users, groups and per-object permissions. Isolation in Aura is a database per
    identity.
  - Mail rules, which the PIM covers.
  - Document chat, which is Aura's chat.
  - Storage paths: files live in Garage.
- **Anti-goals:**
  - No code from either project. paperless-ngx is GPL-3.0. Graphify is Apache-2.0/MIT, but the
    CLAUDE.md rule is behaviours, never code.
  - No engine feature re-implemented in Go when ArcadeDB ships it (CLAUDE.md, INVENTORY BEFORE
    INVENTION).

## Measured before this design (2026-12-04, local stack, HEAD `14089fc`)

Measured on ArcadeDB `arcadedata/arcadedb:26.11.1@sha256:22a04989…`, EmbeddingGemma-300M on
:8081, and the ingest image `aura-ingest:edge` at the same revision.

| Measurement | Result |
|---|---|
| Documents, 54 questions, hybrid vs lexical only | r@1 0.852 vs 0.759, MRR 0.910 vs 0.835; p50 37 ms vs 6 ms (idle) |
| Code, 24 Italian questions | r@1 0.458 vs 0.083 |
| Code, 24 English questions | r@1 0.625 vs **0.667**, MRR 0.737 vs **0.778** (6 better, 7 worse: noise at n=24) |
| Memory, 40 facts and 42 questions (self-written fixture) | r@1 0.905 vs 0.571; 8 out-of-memory questions: hybrid abstains on 7, lexical on 2 |
| `SEARCH_INDEX_MORE('IndexedDocument[card]', [#10:5], {minTermFreq:1, minDocFreq:1})` | Runs. A supply contract returns `capitolato_fornitura_linea3.pdf` at 1.0, then four at a flat 0.5: the card index is too short to rank |
| `CALL algo.leiden() YIELD nodeId, community` over HTTP/Cypher | Runs. It gives singletons on a document-only identity, because there are no edges |
| `MENTIONS` / `FACT` edges in the two bench identities | 0 and 0: no document is linked to any entity |
| Hybrid on code: `no-vision-route` (it and en), `degradation-log` (it) | Returns 0 passages where lexical finds the gold file; the floors look tuned on prose |

**What this does not prove:**
- It ran on a CPU container, not the lab VM.
- The memory fixture and its questions are mine.
- The question sets are small.
- The `SEARCH_INDEX_MORE` probe is a single source document.
- Leiden ran on a graph with no edges, so it proves the call path, not the quality of the
  communities.

**It overturns a dated finding.** Spike 068 (`LEIDEN-AND-RERANK.md`, 2026-06-20) says ArcadeDB's
Leiden is "Java-API-only", with "no SQL/HTTP/Cypher invocation". On 26.11.1, `CALL algo.leiden`
answers over the HTTP Cypher endpoint, and Aura already calls `algo.degree`, `algo.wcc`,
`algo.kcore` and `algo.graphSummary` the same way (`internal/arcadedb/memory_graph_diagnostics.go`).
The spike's external `leidenalg` job is not needed.

## Ecosystem search (2026-12-04)

| Project | Licence, activity | Read | Taken |
|---|---|---|---|
| `paperless-ngx/paperless-ngx` | GPL-3.0, ~49k stars, Angular + Django | README and `docs/{usage,index,advanced_usage}.md` on `dev`. docs.paperless-ngx.com answers 403 to automated reads. Both read in full on 2026-12-04 from `raw.githubusercontent.com` | Behaviours in §Design |
| `Graphify-Labs/graphify` | Apache-2.0 + MIT, ~157k stars (page figure) | README (v8) and docs.graphify.com/quickstart | Communities, hubs and edge confidence. Its benchmark claims (LOCOMO recall@10 0.497 vs mem0 0.048) are not reproduced and not relied on |

## LibreChat / Hermes

Read 2026-12-04 from fresh shallow clones: LibreChat `danny-avila/LibreChat@7b580c4` and Hermes
`NousResearch/hermes-agent@a3976518`. Read only, nothing run. The cited paths were spot-checked.

| Topic | LibreChat | Hermes | Aura takes |
|---|---|---|---|
| Trash | Files only. `trashedAt` + `purgeAfter` are set at trash time (`packages/data-schemas/src/schema/file.ts:68-70`, indexed with `trashedAt` at :294). `fileTrashRetentionDays` defaults to 30, range 1–3650 (`packages/data-provider/src/config.ts:5834`). `startTrashPurge` leases each file (`claimTrashedFile`) and retries a storage delete that failed on the next run (`packages/api/src/files/trash.ts`). Restore and purge routes, plus an undo toast | "Delete" means archive for skills (`tools/skill_usage.py:653` `archive_skill`, :683 `restore_skill`). Sessions auto-archive and prune after `retention_days`. Memory and files are deleted for good | **LibreChat's model.** `purge_after` is written when the document is trashed, so a later change of retention does not move it. The purge leases each document and retries a Garage delete that fails. Undo toast plus a trash view |
| Duplicates | Client side only, `name-size-type` (`client/src/utils/files.ts:169` `getFileSignature`). The file is skipped with "Skipped duplicate file(s): {names}" | sha256-addressed attachments (`gateway/session_ingress_media.py`). Exact match on memory entries | Exact match on `raw_sha256`, server side, as Hermes does. A **warning that names the files**, as LibreChat does, but not a skip: paperless's default is to accept the duplicate with a warning |
| Highlighting | None: Meilisearch hits are rendered without `_formatted` | Server side, FTS5 `snippet(t, -1, '>>>', '<<<', '...', 40)` (`persistence/sqlite/conversation/_store/search.py:466`). `SnippetHighlight` parses the markers into `<mark>` (`web/src/pages/SessionsPage.tsx:91`). The client-side `HighlightMatches` covers lists | **Hermes's client half.** ArcadeDB has no `snippet()`, so the passage is already the snippet (retrieval returns it with `chars=`). The client splits the text on the query terms and wraps them as React nodes, never as HTML |
| Shortcuts | Registry of about 30 actions with label, group and Mac/other display (`client/src/hooks/useKeyboardShortcuts.ts`). `KeyboardShortcutsDialog` with rebinding and conflict detection, stored in localStorage | `KEYBIND_ACTIONS` registry (`apps/desktop/src/lib/keybinds/actions.ts`). Panel on `mod+/` (:331), searchable, shows conflicts | **One registry of actions (id, label, group, default keys) and a read-only help sheet.** Rebinding is left out of this spec, since neither shows it is needed for a document list |
| Similar documents | None | None. Memory→skill edges by token overlap only (`agent/learning_graph.py:192`) | Nothing to take. ArcadeDB MLT plus the dense leg (§A1) |
| Notes | None (message `feedback.text` is a rating comment) | None (`cron_notepad` and kanban `task_comments` are elsewhere) | paperless's behaviour; nothing to take from either |
| Versions | None for files | Skills: a JSONL ledger with before/after blobs and a one-edit `rollback_entry`. Directory checkpoints | Later spec. Hermes's ledger shape (one entry per mutation, rollback of a single one) is the reference beside the bitemporal pattern |
| Auto-labelling | None (tags are manual bookmarks) | Titles: an instant deterministic title, upgraded by one LLM call, with precedence `derived < llm < user` (`agent/title_generator.py`) | **Hermes's precedence for every suggestion.** A suggester never overwrites an operator value (`set_by: operator` wins); the precedence is stated, not implied |
| Graph | Memory is flat key/value with no provenance | A "learning graph" (d3-force star map). Clusters are a `Counter` by category; there are density stats. Memory writes carry `write_origin`, `session_id` and `tool_name` | Graphify stays the reference: neither has communities, hubs or edge confidence. Hermes's density stats are `algo.graphSummary`, which Aura already calls |

**What neither does better than Aura already:**
- **File list:** LibreChat's server facets and keyset paging match `internal/docfields/library.go`.
- **Linking documents to entities:** neither does it in-tree. Hermes leaves it to external
  memory plugins (`plugin-catalog/*.yaml`).

## What ArcadeDB 26.11.1 already ships

Sources: the running jar (`arcadedb-engine-26.11.1.jar`: 178 SQL functions, about 70
`algo.*` procedures, 9 vector function classes) and docs.arcadedb.com. The pages read were the
full-text index page, graph-algorithms (chapter, community detection, centrality, similarity,
statistics), extended functions (vector, text) and vector search.

| Need | Engine primitive | Status in Aura |
|---|---|---|
| Similar documents | `SEARCH_INDEX_MORE(index, [rids], {minTermFreq, minDocFreq, maxDocFreqPercent, maxQueryTerms, minWordLen, maxWordLen, boostByScore, excludeSource, maxSourceDocs})`, returns `$similarity`. Dense: `vector.neighbors`, fused with `vector.fuse` | MLT unused. **`web/src/documents/documentNeighbors.ts` is prev/next navigation, not similarity** |
| Near-duplicates | `text.sorensenDiceSimilarity`, `text.levenshteinSimilarity`, MLT `$similarity` | Exact identity exists: `IndexedDocument.raw_sha256`, hashed by ingest (`services/ingest/app.py:344`). Retrieval's JSON calls it `original_sha256` |
| Communities | `algo.leiden([relTypes, maxIterations, resolution]) YIELD nodeId, community`; `algo.louvain`, `algo.labelpropagation` | Unused |
| Hubs | `algo.degree`, `algo.pagerank`, `algo.betweenness` | `algo.degree` used for diagnostics only |
| Related through shared entities | `algo.jaccard`, `algo.adamicAdar`, `algo.knn` (Jaccard), `algo.sameCommunity` | Unused |
| Graph overview | `algo.graphSummary` | Used for diagnostics |
| Diversified results | `vector.mmr`, in the jar: (source, embedding property, options map with a `lambda`). **Undocumented**: the vector-functions and vector-search pages were read in full on 2026-12-04 and mention it only in passing | Not used. An undocumented API is not built on |
| Match highlighting | **None.** There is no Lucene highlighter jar in `lib/`, and the docs do not mention one | Must be Aura's own. Retrieval already returns passages with `chars=` locators and `exact_terms` |
| Record history, soft delete, versions | **None documented** | Memory's bitemporal `valid_from`/`valid_to` plus supersede is Aura's own pattern |

Every `algo.*` procedure only streams rows through YIELD; none is documented to write a property.
A community id is therefore computed per request, or stored by Aura after ingest settles, never
inside the document write (memory-graph spike, "What to Avoid").

## The design

### A. Documents (paperless behaviours)

1. **Similar documents** on the detail page.
   - **Engine:** `SEARCH_INDEX_MORE` over `Passage[text]`, not `IndexedDocument[card]`: the
     measured card ranking is flat. It is fused with `vector.neighbors` over the passage
     embeddings through `vector.fuse`, the RRF the retrieval already uses. Grouped by document.
   - **Gate:** a small bench of document pairs the operator calls related. It must beat MLT
     alone, and beat dense alone (BASELINE OR DROP).
2. **Duplicate warning on upload.**
   - **Exact:** on `IndexedDocument.raw_sha256`, which ingest computes after the upload. The
     warning therefore comes when the upload queue sees the row ready, not at the request.
   - **Near-duplicate:** MLT `$similarity` above a floor that is measured, not guessed.
   - **What the operator sees** (paperless v3 behaviour, `docs/usage.md` "Duplicate documents"):
     - a warning on upload that names the existing files (LibreChat's message); nothing is
       rejected or skipped;
     - a **Duplicates** section on the detail page listing the documents with the same
       checksum. A trashed copy is not indexed (§A4), so it is not listed;
     - a **Duplicates** choice in the list filter.
3. **Notes on a document.**
   - **Storage:** a `DocumentNote` record (text, author, time) keyed by the document's
     `record_id`, under its own FULL_TEXT index. It is not an edge to `IndexedDocument`, which
     ingest rewrites; this matches every other operator value, and a move carries it. As in paperless, a plain search does not
     read notes; a `note:` filter does. It lives in the docfields store, which is
     already per identity.
4. **Trash.**
   - **Where a trashed document goes:** to a reserved `trash/` prefix in the identity's bucket.
     The object moves there, as `share/` and `identity/` already work: `reservedPrefixes` in
     `internal/assets/browser.go` and `RESERVED_PATTERNS` in `services/ingest/source.py`.
   - **Why a prefix, not a flag.** Ingest does not index a reserved prefix, so a trashed
     document leaves every search, list and agent tool by construction. A `trashed_at` flag
     would need a filter on every read path, and one forgotten filter is a leak.
     - **The price:** a restore re-ingests and re-embeds the document.
     - **Measured 2026-12-04:** the documents and code ingests ran at 5–14 minutes per 33–533
       files on CPU.
   - **What is stored at trash time** (LibreChat's model): `trashed_at`, `purge_after` and the
     original key, on the `DocumentFields` record. The record follows the object, as a move
     already carries it (`ActionMoved`).
   - **Purge:** a retention-sweep `Sweeper` (`internal/cron/handlers/retention.go`) deletes the
     due objects through the existing delete path (`assets.Browser.Delete`). A failed delete is
     retried on the next run.
   - **One delete:** the file manager's delete also goes to the trash.
   - **What the operator sees:** a trash view with restore, and an undo toast after delete.
   - **Threat:** deletion is irreversible today. The trash replaces a confirm-to-delete with an
     undo. It adds no gate (CLAUDE.md, "Not a prison").
5. **Search-term highlighting.**
   - **Where:** the client marks `exact_terms` and the query words inside the passages retrieval
     already returns. They are wrapped as React nodes, never injected as HTML (Hermes's
     `HighlightMatches` half).
   - **Bespoke because:** ArcadeDB has no highlighter. This is the one bespoke piece; the operator
     approved it on 2026-12-04.
6. **Keyboard shortcuts:** one registry of actions (id, label, group, default keys) and a
   read-only help sheet on `Shift+?` (paperless). The sheet shows only the keys of the current
   area. Rebinding is left out.
7. **Suggestion precedence, stated:** a suggester never overwrites a value the operator set
   (Hermes's `derived < llm < user`, on `set_by`).

**Later, one spec each:**
- **Versions:** the bitemporal supersede pattern applied to `IndexedDocument`.
- **Learned auto-labelling:** the labels of the k nearest labelled documents through
  `vector.neighbors`, with no training. It must beat the `fuzzy`/`any` rules on held-out
  documents.
- **Page operations, ASN and barcodes, share links.** Share links are an outward send, so they go
  through approval.
- **Workflows:** these overlap with the scheduler, and that overlap is to be resolved first.

### B. The graph (Graphify behaviours, in `web/src/graph`)

1. **Communities.**
   - **What:** a "colour by community" mode next to colour-by-label, from `algo.leiden` over
     `FACT` and `MENTIONS`, with a legend of communities.
   - **At scale:** above a node budget, an aggregated view with one node per community.
   - **When:** computed on demand per view, since the procedure only streams. Persisting the ids
     waits for a measured need.
2. **Hubs as the entry point.** A "most connected" list from `algo.degree`, with `algo.pagerank`
   as the alternative to measure. A click on a hub opens its neighbourhood.
3. **Edge provenance.**
   - **The label:** each fact edge shown as *from a source* (it carries `sources`) or *inferred*
     (written by reasoning with no source).
   - **The rule:** a path is as sure as its weakest edge, and the `PathStrip` shows that.
   - **Open question:** whether the inferred case exists in today's data must be measured first.

### C. The fusion: documents join the entity graph

Today a document is linked to nothing: the bench identities hold 0 `MENTIONS` and 0 `FACT`.

**What a counterparty is today (read 2026-12-04).** A counterparty is neither a memory entity
nor free text:
- **What it is:** a `DocumentLabel` of kind `counterparty` (`internal/docfields/labels.go`), a
  name in the operator's own list with an optional matching rule.
- **How the extractor proposes one:** it reads `cliente:` / `fornitore:` pairs
  (`internal/docfields/pass.go`). A name that is not yet on the list comes back as a `proposed:`
  value for the operator.
- **What each value carries** (`internal/docfields/values.go`): `set_by` (operator, extractor,
  copied, classifier), `accepted`, `set_at`, and an `evidence` string. The evidence is the pair's
  text, not a position in the document.
- **The gap:** the labels and the memory's entities are two separate name sets, and no edge
  joins them.

**The link, industrial form (operator, 2026-12-04: "guardiamo la cosa più industriale").** This
is the pattern of the graph RAG builders: an entity hangs off the chunk it was read from, and the
document relation is derived. `neo4j-labs/llm-graph-builder`, audited in spike 031: "connect
chunks to entities". In Aura:
1. **One canonical entity.** A counterparty label points to a memory entity. Resolution is by
   exact `NameKey`. Anything ambiguous becomes a proposal for the operator and is never an
   automatic merge: the memory-graph spike measured semantic dedup over-merging at 0.95–0.997.
2. **The edge starts at the passage, not the document.** It runs from `Passage` to the entity
   and carries its provenance:
   - the citation token retrieval already emits (`document:<id>@<sha>#chars=a-b`);
   - `set_by`, `accepted` and `set_at`.
   The extractor's `evidence` is located inside the passage by exact match to get `chars=`. If it
   cannot be located, no passage edge is written.
3. **A value with no passage is still linked.** A value the operator set by hand has no passage,
   so it becomes a document-level edge whose provenance is the actor (`set_by: operator`), not a
   citation.
4. **Only accepted values make edges.** A proposal never does.
5. **The document-to-entity relation is a traversal** (`Passage → IndexedDocument`), never a
   second stored copy that could drift.

With those edges:
- **The explorer:** documents become nodes among the memory entities.
- **Relatedness by shared entities:** "documents related to this one" gains a third leg,
  `algo.jaccard` / `algo.adamicAdar`, beside the MLT and dense legs.
- **Communities:** they group documents with the people and suppliers they concern.

**Still open:** do the extractor's accepted values locate in their passage often enough? This is
measured on the fixture corpus before plan 3, by counting how many `evidence` strings match
exactly.

## Plans (each ≤ 6 tasks, each task closed by its own E2E on the lab VM)

1. **Plan 1, documents:** A1 to A6, in that order; A7 is a rule each task respects. A1 and A2 are measured first.
2. **Plan 2, graph:** B1, B2, then B3 once its data question is answered.
3. **Plan 3, fusion:** C, after plans 1 and 2 are live.

## Acceptance (lab VM, per task)

Each behaviour is driven through the real agent and the web UI, with its file in
`docs/superpowers/verification/`. Two gates are measured, not asserted:
- **Similar documents:** the related-pairs bench beats each single leg.
- **Duplicate floor:** zero false warnings on the fixture corpus.

## Owed before code (CLAUDE.md, PRD-first)

Closed on 2026-12-04:
- **LibreChat / Hermes:** read (section above).
- **paperless-ngx:** the full `usage.md` and `advanced_usage.md` were read, downloaded from
  `raw.githubusercontent.com`. This brought in three things: the duplicate behaviour (accepted,
  with a Duplicates tab and filter), notes left out of a plain search, and context-dependent
  shortcuts. The second half of `advanced_usage.md` (filename templates, Celery, parsers,
  MySQL, barcodes, collation, SSO, GPG) has nothing for plans 1 and 2.
- **`vector.mmr`:** undocumented, so not used.
- **PRD:** prd.md §9, 2026-12-04 records the Leiden finding.

Still owed:
- Re-measure the hybrid floors on code (§Measured, last row) before they shape any
  similar-documents floor.
