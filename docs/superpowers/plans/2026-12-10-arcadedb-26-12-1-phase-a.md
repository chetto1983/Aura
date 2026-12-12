# ArcadeDB 26.12.1: the floor, the native image and `where` Implementation Plan

**Status (2026-12-10):** revised after three plan reviews (citations, logic, upstream) that each
rejected the first draft.

**Operator, 2026-12-10:**
- "26.12.1, procedi con la fase A";
- native for every host, with an x86-64-v3 CPU required;
- three tasks: the JVM 26.12.1 first, then the native image, then `where`;
- after Task 1's measurement found the stamp triggers silent on 26.12.1: "sì, aggiungi la task dei
  trigger AFTER CREATE", which lands first as Task 0.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use
> checkbox (`- [ ]`) syntax for tracking. After each task's E2E on the lab VM, stop and evaluate it
> with the operator.

**Goal:** Aura refuses any ArcadeDB older than 26.12.1, runs on its native image, and filters the
unscoped document query's dense leg by space with `where`.

**Architecture:** four vertical slices, each pushed and proved on the lab VM before the next one.
- **Task 0** stamps a document's fields on the passages and documents CocoIndex creates, at their
  creation, on 26.11.1 and 26.12.1 alike. It lands on 26.11.1, before anything moves.
- **Task 1** moves the version: the floor plus the JVM 26.12.1 pin, behind a restore point that
  has been proved.
- **Task 2** moves the runtime: the native image of the same release, plus the installer's CPU
  check. The JVM 26.12.1 pin of Task 1 is its measured fallback.
- **Task 3** swaps the dense leg's filter subquery for `where`, only when the caller scoped
  nothing.

**Tech Stack:** Go, ArcadeDB 26.12.1, Docker Compose, bash (installer and updater),
golangci-lint v2.14.0.

**Spec:** `docs/superpowers/specs/2026-10-17-arcadedb-26-11-native-design.md`: decisions 1, 3, 4, 5
and 6, decision 2 as amended 2026-12-10, and acceptance 1-10. The measurement it starts from is
`docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-native-probe.md`.

## Global Constraints

- **The images** (multi-arch index digests, checked on Docker Hub):
  - JVM: `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`;
  - native: `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa4cfd5657d43bd80a0536bbf5344541a3362ae3d9beb513d3e0b035b1`.
- **The floor:** `minSecureVersion = [3]int{26, 12, 1}`.
- **The CPU floor (Task 2):** amd64 hosts need x86-64-v3 (AVX2, BMI1, BMI2, FMA, MOVBE, F16C,
  LZCNT), from ArcadeDB's `docs/native-image.md` at 26.12.1, "CPU requirements".
- **No commit has a floor above the image compose pins.** Task 1's pin and floor are one commit.
- **A push to master is a fleet release.** `publish-aura-edge.yml` publishes `:edge` on every
  master push. Edge hosts apply it on the operator's click, or at `AURA_UPDATE_AT` (03:00) with
  nothing running. The known edge hosts are the lab VM and the mini-PC at 192.168.1.225.
  Nothing is pushed before the task's restore point is proved.
- **PRD first.** Each task's PRD §10 amendment is committed before its code commit, citing the
  verification file.
- **Every file at 600 lines or fewer.** Every touched file is refactored on touch, stale comments
  included.
- **Tests:**
  - Unit, from WSL: `time go test -race -count=1 -run '<names>' ./<pkg>/`. The package runs whole
    once before each commit.
  - Live: tag `arcadedb_integration`, in `*_integration_test.go` files, against a throwaway server
    unless a step names the local stack.
  - Before each push, the coverage scenarios `arcadedb_package_coverage` and
    `docfields_package_coverage` (`scripts/coverage_package_policy.json`) stay at 85%.
- **Commits.** From WSL, with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks
  commit …`.
  - After a `compose.yaml` or `deploy/` commit, run `make payload-manifest` and commit the manifest.
  - Push with CLAUDE.md's WSL recipe.

## Review Focus

- **The way back.**
  - A 26.12.1 that misbehaves after the upgrade is rolled back as follows: stop the server, rename
    each database's `dictionary.<id>.<pageSize>.v2.dict` to `.v1.dict`, then run 26.11.1.
  - That procedure is upstream's, in PR #12239, and is valid only for 26.11.x. The plan runs it
    once on a copy before anything is pushed.
  - Failing that, the way back is the `trigger backup` archive taken right before the upgrade.
  - Either way, the `aura` image goes back too: a 26.12.1 floor refuses a 26.11.1 server. The way
    back is a revert of Task 1's commit, which the updater ships like any release.
- **Aura on 26.12.1, ArcadeDB still on 26.11.1.** For example, the recreate failed, or a host
  overrides the pin. `TenantClients.For` refuses with a message that names 26.12.1, and nothing is
  served degraded. Pinned by the floor tests.
- **The phrase senders change meaning on 26.12.1** (#12165, PR #12180). Order, adjacency and
  stop-word holes count, and terms are stemmed by the index's analyzer. Aura sends phrases from two
  places:
  - the library's content and note search (`internal/docfields/library_search.go:88`);
  - the exact-term legs of document and memory search (`internal/arcadedb/exact_terms.go:139-150`,
    used by `document_exact.go:40` and `memory_exact.go:40`).

  Both are pinned live in Task 1. Each candidate record is also re-analyzed at query time, so
  exact-term latency is timed (#12476).
- **A host whose CPU is below x86-64-v3** gets a clear installer failure, not an ArcadeDB that
  exits at boot. Pinned in `install_preflight_test.sh`.
- **A scoped document search keeps its subquery.** Scope means documents, source keys, source
  prefixes or field clauses. A `Fields` that normalizes to nothing counts as unscoped. A space with
  no passages returns 0 dense rows. Pinned in Task 3.

## Decisions taken while writing this plan

- **Three tasks** (operator). The version move and the runtime move have separate failure modes:
  - the version move is one-way and needs a restore point;
  - the runtime move is reversible at the same version (probe file) and needs native-only
    acceptance.

  Split, a regression is attributable, and Task 1's JVM pin is a measured fallback for Task 2.
- **The restore point** for each upgraded host:
  - a fresh `trigger backup <db>` per database, the command `scripts/restore_drill.sh:306`
    already uses;
  - copied out of the rotating `backups/<db>/` directory into `backups/pre-26-12-1/`, which the
    retention never touches;
  - proved restorable once on a copy.

  **On the lab VM** these are a declared one-time safety step over SSH (CLAUDE.md allows state
  changes over SSH only as a declared bootstrap). They are never a substitute for the updater.

  **The fleet's way back** is the dictionary rename, measured once in Task 1, with the hourly
  archives as a second line. No updater backup is built.
  - The harm: an appliance's memory lost to a bad 26.12.1.
  - What contains it already: the hourly archives (24 kept), plus a rename that needs no archive
    at all.
- **`fixedWidthFloatArrays` stays at its default (`true`).** Setting it `false` would keep the v1
  label and an instant way back. But it is a global setting, it goes against upstream's default,
  and the rename gives the same way back once measured.
- **The updater's order, as it runs.**
  - When `arcadedb-mcp` runs, `deploy/aura-image-update.sh` runs `docker compose up -d --pull
    missing aura` (line 498). `aura` depends on `arcadedb` with `service_healthy`
    (`compose.yaml:54`), so ArcadeDB is recreated and healthy before the new binary checks the
    floor.
  - Otherwise it runs the whole stack (line 500).
  - The old `arcadedb-mcp` keeps running on the new ArcadeDB: its old floor is 26.10.1, so that
    is harmless. The payload-changed `up -d` replaces it.
  - Each task reads this order in the VM's updater log, and the ArcadeDB time to healthy against
    the 160 s window (start_period 40 s + 12 × 10 s).
- **The floor's reason:**
  - The three advisories that turn a database user into the server's root: GHSA-m99h-3c3g-34cp,
    GHSA-xmq5-3f86-h8rf and GHSA-8r6v-x3ch-hxmr. Their bodies were not public on 2026-12-10, so
    the release-note lines are cited.
  - The grouped advisories that reach a tenant user with `admin` on its database:
    GHSA-5x6r-24vj-xcqf, GHSA-7qc3-49rr-gxcw and GHSA-m62f-7fpj-pwrr.
  - The unauthenticated Bolt and HTTP denial of service: GHSA-q5j8-h4w5-h523,
    GHSA-fx92-g6g4-3frr, GHSA-7c34-mg3g-8p7m and GHSA-jqjg-5x88-g57r.

  The refusal message names 26.12.1 and "a database user can take the server's root". Since
  #10169 (`where`) is older than the floor, it needs no line of its own.
- **Native settings as `command:` arguments**, the four `-D` of today in the same order.
  - The root password then shows in `.Config.Cmd` and `/proc/<pid>/cmdline`, where `JAVA_OPTS`
    showed it in `.Config.Env`. That is the same exposure, so the plan takes it.
  - The upstream doc says settings also read from env names, but Aura has not measured it.
- **The native heap.** There is no `ARCADEDB_OPTS_MEMORY` on native: the binary sizes its heap
  from `mem_limit` (3 GB). Task 2 measures memory under a real ingest on the VM.
  - If it overruns, the heap cap becomes an explicit `-Xmx` argument in `command:`, and the
    native heap-slope soak issue #13737 is cited.
  - `ARCADEDB_OPTS_MEMORY` joins `RETIRED_ENV_KEYS`.
- **Native on `/api/v1/query` is not read-only** (GHSA-84m7-76gh-rm42 and its addendum
  GHSA-ww64-52x2-w3x2): a write nested in a SELECT persists. Aura's tenant user can write anyway,
  so there is no victim today. The PRD native paragraph records it, so no future caller relies on
  `Client.Query` being read-only.
- **The `where` choice is a boolean, not a string match.** `candidateWhere` returns
  `(where string, params map[string]any, scoped bool)`. `scoped` is true when it adds any of
  `DocumentIDs`, `SourceKeys`/`SourcePrefixes` or a field clause.
- **`REBUILD INDEX *` is not run.** Aura has no multi-property FULL_TEXT index, it declares
  properties before indexing them, and a rebuild would also rebuild the 768-d vector indexes.
- **`.trivyignore.yaml`:** each task drops the netty-handler entry only if Trivy no longer reports
  it on the image compose pins.
- **Out of scope:** `tenantOpenSlots` and #11040, the other six `vector.neighbors` filters, and
  `FACETS`. The FACETS trial of 2026-12-10 is in the session's notes and goes to its own spec.

## File structure

| File | Task | Change |
|---|---|---|
| `internal/arcadedb/document_fields_triggers.go` | 0 | an AFTER CREATE stamp per target; comment on the 26.12.1 single write |
| `internal/arcadedb/document_fields_schema_test.go`, `document_fields_triggers_live_test.go` | 0 | the CREATE stamp; a row inserted with its key |
| `docs/superpowers/verification/2026-12-10-document-fields-stamp-on-create.md` | 0 | new: Task 0's measurement and E2E |
| `docs/superpowers/verification/<date>-arcadedb-26-12-1-phase-a.md` | 1-3 | new: each task's measurement and E2E |
| `docs/superpowers/verification/2026-12-11-arcadedb-26-12-1-native.md`, `2026-12-11-arcadedb-26-12-1-vector-where.md` | 2, 3 | Task 2's section moved out of the phase file; Task 3's measurement and E2E |
| `prd.md` §10, after "ArcadeDB 26.11.1 on the JVM, 2026-11-10" (line 1838) | 1-3 | one amendment per task |
| `compose.yaml` (`arcadedb` service and comment block) | 1, 2 | JVM pin; then native, `command:`, no `JAVA_OPTS`/`ARCADEDB_OPTS_MEMORY` |
| `scripts/payload_manifest.txt` | 1, 2 | regenerated |
| `.trivyignore.yaml` | 1, 2 | per Trivy |
| `internal/arcadedb/admin.go` | 1 | floor, comment, message |
| `internal/arcadedb/version_test.go`, `client_admin_test.go`, `tenant_clients_test.go` | 1 | the new boundary |
| `internal/arcadedb/exact_terms.go`, `document_exact.go` | 1 | comments on 26.12.1 phrase semantics; the Go check kept or dropped per measurement |
| `internal/docfields/library_phrase_integration_test.go` (new) | 1 | library phrase semantics |
| `internal/arcadedb/exact_term_phrase_integration_test.go` (new) | 1 | exact-term phrase semantics |
| `cmd/aura/image_pin_artifacts_test.go:111` | 2 | the shape admits `-native` |
| `scripts/install.sh` (`preflight_hw`), `scripts/install_preflight_test.sh` | 2 | x86-64-v3 check |
| `deploy/aura-image-update.sh` (`RETIRED_ENV_KEYS`), `scripts/aura_image_update_test.sh` | 2 | `ARCADEDB_OPTS_MEMORY` retired |
| `.env.example:347`, `.github/workflows/ci.yml:544,931` (comments) | 2 | no `JAVA_OPTS` |
| `scripts/mcp_live_integration.sh:125-130` | 2 | settings as trailing arguments, since it runs compose's image |
| `scripts/ingest_media_e2e.sh:34-35`, `scripts/ingest_reconcile_e2e.sh:71-72` | 2 | root password from `ARCADEDB_PASSWORD`, not the container env |
| `services/ingest/tests/test_arcade_integration.py:16` (docstring), `spikes/pii-embedding-vault/up.sh` | 2 | the `rootPassword=` grep on `docker inspect` |
| `internal/arcadedb/document_retrieval.go` → new `document_retrieval_fused.go` | 3 | `fusedStatement` out; `candidateWhere` returns `scoped` |
| `internal/arcadedb/document_retrieval_test.go`, `document_retrieval_floor_test.go` | 3 | statement shape; isolation test rewritten |
| `internal/arcadedb/document_query_variants_bench_test.go` | 3 | "shipped" becomes `where`; the old statement becomes "dense filter subquery" |
| `internal/arcadedb/document_space_where_integration_test.go` (new) | 3 | acceptance 3 and 4 |
| `docs/superpowers/specs/2026-10-17-fused-query-filter-after-rerank-design.md` | 3 | marked superseded |

---

### Task 0: stamp a document's fields on the rows CocoIndex creates

**Why, measured 2026-12-10** (`docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-phase-a.md`,
"The cause"). Through 26.11.1, CocoIndex's ``MERGE (n:`Passage` {passage_key: $key_0}) SET n += $props``
created a new node with its key alone, then wrote it again with its properties. CREATE fired
first and UPDATE second, and the stamp triggers ride UPDATE. Since ArcadeDB #8735 and #12648
(issue #12640, merged 2026-11-24, shipped in 26.12.1), the MERGE writes a new node once, with its
properties. Only CREATE fires, so `df_stamp_passage` and `df_stamp_document` never run for a
node CocoIndex creates.

That ArcadeDB change is intended; the gap is Aura's. A plain `INSERT` of a row that carries its
`source_key`, or ``MERGE … SET n.x = …``, already fires CREATE alone on 26.11.1, and it is not
stamped there either.

**Threat in three lines.**
- **What it protects:** a document's type, counterparty, date and tags, on its passages and on its
  document row.
- **From what:** a node whose `DocumentFields` record exists before the node is written, which
  then drops out of every search filtered by type or tag. That is a rename or move, a re-ingest
  that writes new keys, and every new passage once 26.12.1 runs.
- **What already contains it:** nothing. `restampDocumentFields` stamps again only when the
  trigger bodies change.

**Interfaces:**
- Produces: a CREATE stamp trigger on `Passage` and on `IndexedDocument`, with the same body as
  the UPDATE stamp. It works on 26.11.1 and 26.12.1 alike, and Task 1 relies on it.

**Measure first, on throwaway 26.11.1 and 26.12.1 servers** (the Task 1 measurement's setup):
- [x] **The twin on both versions.** Create the CREATE twin by hand, then run the four statements
  in the cause table, CocoIndex's over Bolt included. Expected: each new node is stamped once on
  both versions. A node with no `DocumentFields` record keeps null. The stamp's own UPDATE matches
  nothing (`df_stamped` is already true).
- [x] **The cost of the boot restamp.** The new bodies change `documentFieldsStampVersion`, so
  every host walks `DocumentFields` once at the next boot. Time `restampDocumentFields` over 1,000
  and 10,000 records with their passages on 26.11.1.

**Implement (TDD).**
- [x] **RED, unit.** In `TestDocumentFieldsTriggersCoverEveryTarget`, every target also has
  `reached[target+" CREATE -> "+target] == 1` (message "%s has no stamp at its creation").
  `TestDocumentFieldsStampTargetsItsRow` and `TestDocumentFieldsTriggerBodiesFitTheirLiteral`
  already cover the new triggers' bodies. Run
  `time go test -race -count=1 -run 'DocumentFields' ./internal/arcadedb/` and expect it to fail.
- [x] **RED, live.** Add `TestDocumentFieldsTriggersStampARowInsertedWithItsKey` to
  `document_fields_triggers_live_test.go`:
  - start from a `DocumentFields` record for `chat/d.pdf` (type `lbl-d`);
  - run `INSERT INTO Passage SET passage_key = 'd#0', source_key = 'chat/d.pdf'`;
  - run the same insert into `IndexedDocument` (`search_document_id = 'doc-d'`);
  - `assertStamp` both rows with `lbl-d`.

  It is red on 26.11.1 too.
- [x] **GREEN.** In `documentFieldsTriggers()`:
  - add `documentFieldsTrigger{"df_stamp_created_" + suffix, "CREATE", target, stamp}` beside
    `df_stamp_<suffix>`;
  - keep the old names, so no live trigger is dropped;
  - rewrite the doc comment: cocoindex 1.3.1's statement, the single write of 26.12.1 (#12648),
    the CREATE twin that stamps it, and the UPDATE stamp that still covers the create-then-update
    writers (26.11.1's MERGE, the `UNWIND … MERGE … SET` form).

  The ensure loop creates the triggers it does not find. `TestDocumentFieldsTriggersConverge`
  counts `documentFieldsTriggers()`, so it follows without an edit.
- [x] **Live tiers on both versions:** the Task 1 command, run on 26.11.1 and on 26.12.1.
  Expected: the four tests red on 26.12.1 alone are green on both, the new test is green on both,
  and nothing else moves. Record the results in
  `docs/superpowers/verification/2026-12-10-document-fields-stamp-on-create.md`, with what they do
  not show.
- [x] **Commit** "Stamp a document's fields on the rows CocoIndex creates", by pathspec. The body
  cites #12648 and the measurement.

**E2E on the lab VM** (still on 26.11.1, before any restore point):
- [x] Push, the CI green on the SHA, and the update applied on the operator's click.
  (71e356ef2's own CI was red on the owned-surface coverage gate and the Test ledger; every
  workflow is green on e44671a6a, which contains it.)
- [x] Read Aura's boot log for the docfields pass. Record the restamp's duration and the count of
  `DocumentFields` records, and check that `schema:triggers` lists 10 triggers.
- [x] Through the real agent:
  - upload a document, label it with a type, and see a search filtered by that type find it;
  - rename it, and see the same filtered search find it under its new name;
  - writes are `[aura-misura]` and deleted afterwards.

  On 26.11.1 this proves no regression and the restamp's cost on a real library. The fix itself
  is proved by the 26.12.1 live tier, and again by Task 1's E2E.
- [x] Update the verification file, then stop and evaluate it with the operator.

### Task 1: the floor and the JVM 26.12.1 pin

**Measured 2026-12-10, before Task 0** (commits `de5efc98d`, `9fb258b9e`). The ingest suite, the
phrase semantics and their cost, saved views (dev-host half), the way back, the time to healthy,
`where` with `:space` and Trivy all stand. The RED test edits are saved in the SDD workspace
(`task-1-red-tests.patch`). After Task 0, rerun the live tiers on both versions, and the vector
restart controls if they are still open. Then go on from "Implement (TDD)".

**Interfaces:**
- Produces: `minSecureVersion == [3]int{26, 12, 1}`; compose on the JVM 26.12.1 digest; a proved
  way back.

**Measure first (no code change).** Use throwaway servers for each runtime and version named, with
compose's settings (the probe file's Setup). Never use a hot copy of a live volume: copy a
`trigger backup` archive, or a volume whose server is stopped.

- [x] **Live tiers, JVM 26.12.1 against JVM 26.11.1.**
  - Run `time go test -tags arcadedb_integration -p 1 -count=1 ./internal/arcadedb/...
    ./internal/docfields/... ./cmd/arcadedb-mcp/...`.
  - Env: `ARCADEDB_URL`, `ARCADEDB_PASSWORD`, plus `AURA_ARCADEDB_TENANT_SECRET` for
    `cmd/arcadedb-mcp`, and the embedder on `:8081`.
  - Expected: the same pass, fail and skip test by test, and SEVERE counts recorded. A red that
    appears only on 26.12.1 is diagnosed before anything moves.
- [x] **Ingest suite** (Bolt writes, including the cocoindex connector's DDL). Run `make
  ingest-test`'s `docker run` line against each server, as in `2026-11-11-cocoindex-1-1-1.md`
  step 3. Expected: 273 passed on both, with identical types, indexes and record counts left
  behind.
- [x] **Phrase semantics, both senders.** On 26.11.1 and on 26.12.1, record:
  - order: `pump feeds` against `feeds pump`;
  - adjacency;
  - a stop-word hole: `machine of learning` against `machine the learning`;
  - stemming under EnglishAnalyzer: `pump feeds` against `pumps feeding`;
  - the default analyzer;
  - a phrase spanning two properties.

  Run each through the library content search and the exact-term legs. Time `ExactTermDocuments`
  and exact-term memory search on 1,000 and 10,000 records.
- [x] **Saved views.** List the queries stored in `DocumentSavedView` on the dev host and the lab
  VM (read-only), and the phrase fixtures in `internal/docfields` tests. A stored phrase whose
  meaning changes is named in the verification file.
- [x] **The way back, measured.**
  - Restore a 26.11.1 `trigger backup` archive of the dev host's `aura_memory` with
    `scripts/restore_drill.sh`'s `restore database … file:///…` into a throwaway 26.11.1.
  - Open it with 26.12.1, write a fact with a 768-d embedding and a conversation turn, then stop
    it.
  - Rename `dictionary.*.v2.dict` back to `.v1.dict` and start 26.11.1. Expected: it opens, with the
    same counts, vector neighbours and full-text answers, the records 26.12.1 wrote included.
  - Record also what a 26.12.1 archive does on 26.11.1, and after the rename inside the restored
    copy.
- [x] **Time to healthy.** Record a first 26.12.1 boot on that restored copy, the dictionary
  relabel included, against the 160 s healthcheck window.
- [x] **`where` with a bound parameter.** Run `{ where: { embed_space: :space } }` with
  `params.space` on the JVM 26.12.1. Expected: only that space's rows, and 0 for a space with no
  passages.
- [x] **Trivy** on the JVM 26.12.1 image (HIGH and CRITICAL): is netty-handler 4.1.136.Final still
  there?
- [x] **Record it.** Write the verification file and the PRD §10 amendment "ArcadeDB 26.12.1 on the
  JVM, <date>", in the 26.11.1 amendment's shape:
  - the floor and why (the Decisions' advisory list);
  - the upgrade and its way back, as measured;
  - the phrase semantics and their cost;
  - what this does not show.

  Commit the docs.

**Implement (TDD).**
- [x] **Failing tests.**
  - `TestVersionComparisonAtTheFloor`: `atOrAbove` is `{"26.12.1", "26.12.1-hotfix",
    "26.12.1 (build x)", "26.12.2", "27.0.0"}`. `below` adds `"26.12.0"`, `"26.11.9"` and
    `"26.11.1"` to today's list.
  - `client_admin_test.go:86`: "patched" answers `26.12.1 (build x)`. A new case answering
    `26.11.1 (build x)` is refused with a message containing `26.12.1`.
  - `tenant_clients_test.go`: the recorder's default answer (:95) and the post-upgrade answer
    (:467) become `26.12.1`. The refusal checks (:455 and :508) expect `26.12.1`.
- [x] **Run them.** `time go test -race -count=1 -run 'Version|TenantClients|Resolver'
  ./internal/arcadedb/`. Expected: FAIL.
- [x] **The floor.** In `internal/arcadedb/admin.go`, set `minSecureVersion = [3]int{26, 12, 1}`.
  - The comment gains a 26.12.1 paragraph that cites the Decisions' advisories.
  - The message adds "and before 26.12.1 a database user can take the server's root".
- [x] **Run them again.** Expected: PASS. Then run the whole package once.
- [x] **Phrase tests, live.**
  - `TestLibraryContentSearchMatchesThePhraseAsWritten` (`internal/docfields`) and
    `TestExactTermsMatchThePhraseAsWritten` (`internal/arcadedb`) assert the 26.12.1 semantics
    measured above.
  - The exact-term test also asserts that the Go-side check in `document_exact.go` still agrees
    with the engine.
  - Update the comments of `document_exact.go:28-36` and `exact_terms.go:144-146` to 26.12.1. Drop
    the Go-side check only if the measurement shows it redundant, and say so.
- [x] **The pin.** `compose.yaml` pins the JVM 26.12.1 digest.
  - The comment block leads with "Why 26.12.1": the floor, the verification file, and the way back.
  - Update `.trivyignore.yaml` per Trivy.
- [x] **Commit** the code: "Pin ArcadeDB 26.12.1 and refuse anything older". Then regenerate and
  commit the manifest.
- [x] **The dev host.**
  - `trigger backup` its databases and copy the archives out of rotation.
  - Bring the local stack up on the pin. Expected: ArcadeDB reports 26.12.1, and `aura` is ready
    with no floor refusal.
- [x] **The VM's restore point, before the push.** For every database: `trigger backup <db>`, a
  non-empty zip, and a copy into `backups/pre-26-12-1/`. It is declared in the verification file as
  a one-time safety step.
- [x] **Push.** Every CI job must be green on the SHA, including Agent Memory MRS (score and
  `arcadedb_version`) and the DR drill.

**E2E on the lab VM:**
- [x] **Apply** with the operator's "Aggiorna subito". The updater log shows the order of the
  Decisions, with ArcadeDB healthy inside its window.
- [x] **The real agent** through the cockpit:
  - document search with citations;
  - a quoted exact name in document search and in memory search;
  - a memory write, then recall from a new conversation;
  - period recall of the day's turns;
  - an ArcadeDB restart mid-session.

  Score above 9.8. Writes are `[aura-misura]` and deleted afterwards.
- [x] **The library's content search** in the cockpit, with a phrase in order and reversed.
- [x] **Record and stop.** Update the verification file. Stop and evaluate with the operator.

### Task 2: the native image

**Interfaces:**
- Consumes: Task 1's floor and its JVM 26.12.1 digest, the fallback.
- Produces: compose on the native digest; `preflight_hw` refuses an amd64 CPU below x86-64-v3.

**Measure first, on a throwaway native server with compose's settings as trailing arguments:**
- [x] **CPU.** Check `/proc/cpuinfo` flags on every known edge host. The lab VM was checked on
  2026-12-10: avx2, bmi1, bmi2, fma, movbe, f16c and abm are all present. The mini-PC
  192.168.1.225 was unreachable that day.
  - The updater has no CPU guard, so a measured mini-PC is a precondition of the push.
  - A host below v3 stops the task.
  - 2026-12-11: the mini-PC was not measured. The operator stated it is a 2026 machine ("il mini
    PC è del 2026 nessun problema"), which stands in for the measurement: stated, not measured.
- [x] **Memory, before the push.** Run a short throwaway ingest and a one-hour read and write soak
  on native under `--memory 3g`. Record the slope against #13737.
  - 2026-12-11: +153 MiB/h on the heap floor, +1.85/h against the 0.05/h limit, resident memory
    flat: an open concern for the controller (the verification file, "Memory: the soak").
- [x] **Dependabot first.** Check that its tag parser (`docker/lib/dependabot/docker/tag.rb`) moves
  a `-native` suffix, before the shape test is rewritten.
- [x] **Live tiers and ingest suite** on native. Expected: identical to Task 1's JVM 26.12.1
  results.
- [x] **Every setting took effect** (spec acceptance 6):
  - root logs in;
  - `aura_memory` exists, with root's wildcard admin intact;
  - Bolt takes a CocoIndex write;
  - `restoreImportAllowLocalUrls` admits the drill's `file://` restore;
  - the AutoBackup plugin writes an archive from `backup.json`;
  - that archive restores.
- [x] **A real volume, both ways** (spec acceptance 5 and 8). Take the restored `aura_memory`, plus
  the 479-document project library of the FACETS trial, and run: native, then JVM 26.12.1, then
  native.
  - Expected: the same types, index count and per-type record counts; vector and full-text
    answers per database; 0 SEVERE; files owned by 1000.
- [x] **Latency.** Run `TestFusedQueryVariants` (tag `retrieval_eval`), plus the exact-term timing,
  on native against JVM 26.12.1. The env: `AURA_BENCH_IDENTITY` and `AURA_BENCH_PILOT`, as
  `TestDenseFilterCost` names them.
- [x] **Record it.** Write the verification file and the PRD §10 amendment "ArcadeDB 26.12.1
  native, <date>":
  - the CPU floor;
  - the heap;
  - the read-only caveat;
  - what this does not show.

  Commit the docs.

**Implement (TDD).**
- [x] **Failing tests.**
  - `install_preflight_test.sh`: a new `cpu_flags` reader is stubbed, as `cpu_count` is today.
    - Flags without `avx2` fail `preflight_hw` with "Aura requires an x86-64-v3 CPU (AVX2, BMI1,
      BMI2, FMA, MOVBE, F16C, LZCNT)".
    - A v3 set passes.
    - arm64 and a missing `/proc/cpuinfo` skip the check, and `AURA_INSTALL_SKIP_HW=1` skips it as
      it skips the rest.
  - `TestComposePinsDependabotCanMove`: the arcadedb shape becomes
    `^arcadedata/arcadedb:\d+\.\d+\.\d+-native@sha256:[0-9a-f]{64}$`.
  - `aura_image_update_test.sh`: `ARCADEDB_OPTS_MEMORY` is retired from `.env`.
- [x] **Run them.** Expected: FAIL.
- [x] **Implement.**
  - `preflight_hw` reads `/proc/cpuinfo` flags.
  - `compose.yaml`: the native digest; `command:` with the four `-D` settings and their comments;
    `JAVA_OPTS` and `ARCADEDB_OPTS_MEMORY` gone; the healthcheck unchanged.
  - `RETIRED_ENV_KEYS` += `ARCADEDB_OPTS_MEMORY`.
  - The scripts and comments of the File structure table.
- [x] **Run them again,** plus `bash scripts/mcp_live_integration.sh` on the new pin. Expected: PASS.
- [x] **Commit**: "Run ArcadeDB 26.12.1 native, and require an x86-64-v3 CPU". Then the manifest.
- [x] **Push.** CI must be green on the SHA. (Pushed in a7ee58b2e, whose run was cancelled when a later push replaced it. The first green run on a SHA carrying Task 2 is e44671a6a, with all jobs green.)

**E2E on the lab VM:**
- [x] **Apply.** The updater log shows ArcadeDB recreated on native and healthy.
- [x] **Memory under a real ingest** (spec acceptance 7): `docker stats` sampled through one full
  ingest catch-up; idle, peak and any OOM recorded.
- [x] **The real agent:** the Task 1 scenario again, including the ArcadeDB restart. Score above
  9.8.
- [x] **Record and stop.** Update the verification file and stop. If this fails, the way back is
  Task 1's JVM digest, a revert of this commit.

### Task 3: the unscoped document query filters its space with `where`

**Interfaces:**
- Consumes: the 26.12.1 floor; `bindDense` and `denseSpaceFilter` as they are.
- Produces:
  - `func candidateWhere(filter CandidateFilter) (where string, params map[string]any, scoped bool)`;
  - `func fusedDenseOptions(scope string) string` in `document_retrieval_fused.go`.
    - `scope` is the WHERE for the filter subquery when the search is scoped, and empty when it is
      not.
    - Empty returns `{ where: { embed_space: :space }, maxDistance: :max_distance }`. Otherwise it
      returns today's filter subquery over `scope`.
  - Every caller of `candidateWhere` takes the third value: `document_cards.go`,
    `document_exact.go`, `document_lexical.go`, `document_retrieval.go`, and the four tests and
    benches that call it.
- [x] **Measure first.** Add the `where` statement to `TestFusedQueryVariants` as a variant, run
  acceptance 2 on the local stack, and commit the PRD amendment before the code. Below, "shipped"
  takes its place.
  - `fusedStatement` takes `scoped` and calls it.

- [x] **Failing unit tests** (`document_retrieval_test.go`).
  - `TestFusedStatementUnscopedUsesWhere`: the `where` map appears once, there is no `filter:`, and
    the full-text leg still carries `denseSpaceFilter`.
  - `TestFusedStatementScopedKeepsTheSubquery`: the subquery stays for `DocumentIDs`, `SourceKeys`,
    `SourcePrefixes` and a field clause. A `Fields` that normalizes to nothing uses `where`.
  - Rewrite `TestDenseDocumentLegsReadOnlyTheQuerysSpace` (floor test :56):
    - the fused statement is bound to `:space` in both legs (the `where` map plus the full-text
      `denseSpaceFilter`);
    - the card statement keeps `Count(denseSpaceFilter) == 2`.

    The commit body gives the reason.
- [x] **Run them.** `time go test -race -count=1 -run
  'FusedStatement|FusedCandidates|DocumentLegs|DenseDocument' ./internal/arcadedb/`. Expected: FAIL.
- [x] **Implement.**
  - Move `fusedStatement` and its doc comment to `document_retrieval_fused.go`.
  - Add `scoped` and `fusedDenseOptions`.
  - The doc comment cites #10169 and the plan that ran: the `embed_space` index listing or the
    graph walk.
- [x] **Run them again,** then the whole package. Expected: PASS.
- [x] **The bench.** "shipped" is the `where` statement, and "dense filter subquery" is the old one.
  The clause guards check the new clauses.
- [x] **Live** (`document_space_where_integration_test.go`).
  - `TestDocumentSearchStaysInItsSpace`: 50 passages in space A and 500 in B.
    - Each search returns only its own space, and as many rows as its limit.
    - A space with no passages returns 0.
    - The same document present in both spaces stays in its space.
    - The latencies are logged with the plan that ran.
  - `TestScopedDocumentSearchKeepsTheSubquery`: a search scoped to two documents returns only them.
- [x] **Acceptance 2.** Run `TestFusedQueryVariants` on the local stack (native since Task 2).
  - Expected: "shipped" equals "dense filter subquery" on every gold question and on 16 of 16 of
    the large library.
  - Record the medians.
  - Ran on a 561-passage rebuild: 20 office, 34 complex and 16 pilot questions agree. The large
    library and the code gold sets were not run; the lab VM E2E carries the code questions.
- [x] **Superseded.** Mark `2026-10-17-fused-query-filter-after-rerank-design.md` superseded. Write
  the PRD §10 amendment. Commit, push, and get CI green.

**E2E on the lab VM:**
- [x] **Apply.**
- [x] **The real agent:** document search with citations, unscoped and scoped to a folder, on
  office and code gold questions. Score above 9.8. Read the fused query's latency from the trace,
  before and after.
- [x] **Record and stop.**
  - Update the verification file.
  - Mark phase A and phase B done in the spec, with what they do not prove.
  - Stop and evaluate with the operator.
