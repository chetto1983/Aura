# ArcadeDB 26.12.1, phase A Implementation Plan

**Status (2026-12-10):** written. Operator: "26.12.1, procedi con la fase A".

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use
> checkbox (`- [ ]`) syntax for tracking. After each task's E2E on the lab VM, stop and evaluate it
> with the operator.

**Goal:** Aura runs on the ArcadeDB 26.12.1 JVM image, refuses any older server, and filters the
unscoped document query's dense leg by space with `where`.

**Architecture:**
- **Task 1** measures 26.12.1 against Aura's tiers and data. It then records the measurement in
  the PRD, moves the compose pin and the floor together, and proves the move on the lab VM.
- **Task 2** swaps the dense leg's filter subquery for `vector.neighbors`' `where` option, only
  when the caller scoped nothing. It proves the answers unchanged on the gold sets and on the VM.

**Tech Stack:** Go, ArcadeDB 26.12.1 (JVM image), Docker Compose, golangci-lint v2.14.0.

**Spec:** `docs/superpowers/specs/2026-10-17-arcadedb-26-11-native-design.md`, phase A (decisions 1,
4, 5 and 6, with the 2026-12-10 amendments). Measurement it starts from:
`docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-native-probe.md`.

## Global Constraints

- **The image.** `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`
  (multi-arch index digest). The JVM image, not the native one: that is phase B.
- **The floor.** `minSecureVersion = [3]int{26, 12, 1}` (operator, 2026-12-10).
- **No commit has a floor above the image compose pins.** Pin and floor land in one commit.
- **PRD first.** The PRD §10 amendment is committed before the code commit, citing the verification
  file (CLAUDE.md, §PRD-first principle).
- **Every file at 600 lines or fewer.** `internal/arcadedb/document_retrieval.go` is 556 lines today.
- **Tests:**
  - Unit, from WSL: `time go test -race -count=1 -run '<names>' ./internal/arcadedb/`.
  - Live: tag `arcadedb_integration`, against a throwaway server unless a step names the local
    stack.
- **The one-way upgrade.** Never open a live volume (the dev host's or the VM's) with 26.12.1
  before its restore point exists: 26.11.1 exits at boot on such a volume.
- **Commits** from WSL with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks
  commit …`.
  - Run `make payload-manifest` after the `compose.yaml` commit, then commit the manifest.
  - Push with the WSL recipe of CLAUDE.md.

## Review Focus

- **Aura on 26.12.1, ArcadeDB still on 26.11.1.** For example, the recreate failed, or a host
  overrides the pin. `TenantClients.For` refuses with a message that names 26.12.1 and the
  advisories, and nothing is served degraded. Pinned by the refusal tests of Task 1.
- **Version strings at the boundary.** `26.12.1 (build …)`, `26.12.1-hotfix`, `26.12.0` and
  `26.11.9`. The first two pass and the last two are refused. Pinned in `version_test.go`.
- **A scoped document search keeps its subquery.** That covers documents, sources and field
  filters. `where` was measured only unscoped, and field filters postdate the spec. Pinned in Task 2.
- **A space with no passages** (a new embedder, before reindexing) returns 0 dense rows, never
  another space's. That is the #8959 class, now through `where`. Pinned live in Task 2.
- **The library's content and note search are phrases** (`lucenePhrase`,
  `internal/docfields/library_search.go:88`). From 26.12.1 the word order counts (#12165). A
  phrase matches its words in order and adjacent, and not reversed. Pinned live in Task 1.

## Decisions taken while writing this plan

- **Two tasks.** Measuring 26.12.1 has no agent behaviour of its own, so it is Task 1's first half.
  The PRD amendment records it before the pin moves.
- **The updater's order is safe for a floor raised with its pin.**
  - `deploy/aura-image-update.sh` installs the payload, then runs `docker compose up -d --pull
    missing aura`.
  - `aura` depends on `arcadedb` with `service_healthy` (`compose.yaml`, aura's `depends_on`), so
    compose recreates ArcadeDB on the new pin before the new binary checks the floor.
  - Task 1 reads this in the VM's updater log rather than assuming it.
- **The restore point.** The updater takes no ArcadeDB backup. The hourly `AutoBackupSchedulerPlugin`
  archive (`docker/arcadedb/backup.json`) is the restore point.
  - **The VM:** before the update is applied, every database's newest archive is checked to be
    under 60 minutes old.
  - **The dev host:** its volume is copied before its stack recreates ArcadeDB.
- **Phrase order touches only the library.** Every other `SEARCH_INDEX` input goes through
  `escapeLucene`, which escapes `"`. Only `lucenePhrase` (content and note search) sends a phrase.
  Its comment already says it "matches it literally", so 26.12.1 makes the code do what it says.
- **`where` only when nothing is scoped.** That means `candidateWhere` returned `"1 = 1"` and
  `bindDense` appended `denseSpaceFilter`, nothing else. Documents, sources and field filters keep
  the subquery (spec decision 4, non-goals).
- **`.trivyignore.yaml`** loses the netty-handler 4.1.136.Final entry only if Trivy no longer finds
  it in the 26.12.1 image.
- **Out of scope.** Whether #11040's fix lets `tenantOpenSlots` go, the other six
  `vector.neighbors` filters, and `FACETS` (separate spec).

## File structure

| File | Task | Change |
|---|---|---|
| `docs/superpowers/verification/<date>-arcadedb-26-12-1-jvm-pin.md` | 1, 2 | new: the measurement, then each task's E2E |
| `prd.md` §10, after "ArcadeDB 26.11.1 on the JVM, 2026-11-10" | 1 | the amendment |
| `compose.yaml` (`arcadedb` service) | 1 | the pin and its comment block |
| `scripts/payload_manifest.txt` | 1 | regenerated |
| `.trivyignore.yaml` | 1 | per Trivy |
| `internal/arcadedb/admin.go` | 1 | the floor, its comment and its message |
| `internal/arcadedb/version_test.go`, `client_admin_test.go`, `tenant_clients_test.go` | 1 | the new boundary |
| `internal/docfields/` live test, e.g. `library_search_live_test.go` | 1 | phrase order |
| `internal/arcadedb/document_retrieval.go` → new `document_retrieval_fused.go` | 2 | `fusedStatement` and its doc comment move out; the `where` choice |
| `internal/arcadedb/document_retrieval_test.go`, `document_retrieval_floor_test.go` | 2 | the statement, both legs bound to `:space` |
| `internal/arcadedb/document_query_variants_bench_test.go` | 2 | "shipped" becomes the `where` form; the old one becomes "dense filter subquery" |
| `internal/arcadedb/` live test, e.g. `document_space_where_live_test.go` | 2 | acceptance 3 and 4 |
| `docs/superpowers/specs/2026-10-17-fused-query-filter-after-rerank-design.md` | 2 | marked superseded |

---

### Task 1: the 26.12.1 pin and floor, live on the VM

**Interfaces:**
- Produces: `minSecureVersion == [3]int{26, 12, 1}`; compose runs 26.12.1 everywhere; the local
  stack on 26.12.1 for Task 2's bench.

**Measure first (no code change):**

- [ ] **Throwaway server.** Run `arcadedb:26.12.1@sha256:6d1f…` with compose's settings (the probe
  file's Setup) on `127.0.0.1:12480`, and do the same for `26.11.1@sha256:22a04989…` as the
  baseline.
- [ ] **Live tiers on each.** Run `time go test -tags arcadedb_integration -p 1 -count=1
  ./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`.
  - Env: `ARCADEDB_URL`, `ARCADEDB_PASSWORD`, `AURA_ARCADEDB_TENANT_SECRET`, and the embedder on
    `:8081`.
  - Expected: the same pass, fail and skip counts test by test on both, and SEVERE counts
    recorded.
  - A test red on 26.12.1 only is diagnosed before anything moves (systematic-debugging).
- [ ] **Ingest suite and Bolt.** Run `make ingest-test`'s `docker run` line against each server, as
  in `2026-11-11-cocoindex-1-1-1.md` step 3.
  - Expected: 273 passed on both, with identical types, indexes and record counts left behind.
- [ ] **Real data.** Copy the dev host's ArcadeDB volume to a throwaway volume. Open the copy with
  26.12.1.
  - Expected: for every database, the same types, index count and record count per type as the
    live 26.11.1 reports.
- [ ] **Answers on real data.** Run `TestFusedQueryVariants` (tag `retrieval_eval`, the bench's
  header) once against the live 26.11.1 and once against the 26.12.1 copy.
  - Expected: the "shipped" row gives identical answers, r@k and MRR on both.
- [ ] **Trivy** on the 26.12.1 image (`aquasec/trivy image`, HIGH and CRITICAL): is
  netty-handler 4.1.136.Final still there?
- [ ] **`where` with a bound parameter.** Run `vector.neighbors(…, { where: { embed_space: :space }
  })` with `params: {space: …}` on the copy.
  - Expected: only that space's rows. Task 2 depends on the parameter binding inside the map.
- [ ] **Record it.** Write the verification file, measurement section, in the shape of
  `2026-11-10-arcadedb-26-11-1-jvm-pin.md`. Then write the PRD §10 amendment "ArcadeDB 26.12.1
  on the JVM, <date>", in the shape of the 26.11.1 one:
  - the pin and the floor at 26.12.1, and why (the three GHSAs, tenant users with `admin`);
  - the one-way upgrade as measured (26.11.1 exits at boot);
  - phrase order;
  - what it does not show.
- [ ] **Commit** the docs: "Record ArcadeDB 26.12.1 against Aura's tiers before the pin".

**Implement (TDD):**

- [ ] **Failing tests.**
  - In `version_test.go`, the floor test lists `atOrAbove := {"26.12.1", "26.12.1-hotfix",
    "26.12.2", "27.0.0"}` and below `{"26.12.0", "26.11.9", "26.11.1", "26.10.1"}`.
  - `client_admin_test.go:86` "patched" answers `26.12.1 (build x)`, and a case with `26.11.1`
    is refused.
  - `tenant_clients_test.go:95,455,467,508`: the refusal message contains `26.12.1`.
- [ ] **Run them.** `time go test -race -count=1 -run 'Version|ServerVersion|SecureVersion|Resolver'
  ./internal/arcadedb/`. Expected: FAIL on the new boundary.
- [ ] **The floor.** In `internal/arcadedb/admin.go`, set `minSecureVersion = [3]int{26, 12, 1}`.
  - The comment gains a paragraph: 26.12.1 raised the floor on <date>. Before it, a user with
    `admin` on its own database could become the server's root (GHSA-m99h-3c3g-34cp,
    GHSA-xmq5-3f86-h8rf, GHSA-8r6v-x3ch-hxmr), and every tenant user has `admin` on its database
    (`tenant_clients.go`).
  - The error message adds: "and before 26.12.1 a database admin can take the server's root".
  - Comments elsewhere that cite 26.10.1 as the floor (`tenant_clients.go`, `turn_recall.go:89`)
    keep citing #8959 for what it fixed.
- [ ] **Run them again.** Expected: PASS.
- [ ] **Phrase order, live** (`internal/docfields`, tag `arcadedb_integration`).
  - The test: `TestLibraryContentSearchMatchesThePhraseInOrder`. A passage reads "the pump feeds
    the valve".
  - A content search for `pump feeds` admits its document. `feeds pump` and `valve pump` admit
    none.
  - Run it on the throwaway 26.12.1. Expected: PASS. Also run it once on 26.11.1 and record the
    result in the verification file.
- [ ] **The pin.** In `compose.yaml`, set `image: arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`.
  - "Why 26.12.1" leads the comment block, with the verification file and the one-way exit.
  - The floor line becomes 26.12.1.
  - "Why 26.11.1" shrinks to one line under it.
  - Update `.trivyignore.yaml` per Trivy.
- [ ] **Commit** the code: "Pin ArcadeDB 26.12.1 and refuse anything older". The body gives the
  advisories and the one-way upgrade. Then commit the regenerated `scripts/payload_manifest.txt`.
- [ ] **The dev host.** Copy its ArcadeDB volume to `aura-arcadedb-pre-26-12-1`. Then bring the
  local stack up on the pin.
  - Expected: ArcadeDB reports 26.12.1, `aura` is ready, and there is no floor refusal in its log.
- [ ] **Push and CI.** Every job green on the pushed SHA, Agent Memory MRS included (record its
  score and `arcadedb_version`).

**E2E on the lab VM:**

- [ ] **Restore point.** On the VM, every database under the backups volume has an archive under
  60 minutes old.
- [ ] **The update.** Apply it with the operator's "Aggiorna subito". The updater log shows
  ArcadeDB recreated on 26.12.1 before `aura` reports ready. Record it with `sudo journalctl -u
  aura-image-update.service`.
- [ ] **The real agent**, through the cockpit:
  - document search with citations;
  - a memory write, then recall from a new conversation;
  - period recall of the day's turns;
  - a restart of the ArcadeDB container mid-session.

  Score above 9.8. Writes are `[aura-misura]` and deleted afterwards.
- [ ] **The library's content search** in the cockpit, with a phrase in order and reversed.
- [ ] **Record and stop.** Update the verification file. Stop and evaluate with the operator.

### Task 2: the unscoped document query filters its space with `where`

**Interfaces:**
- Consumes: the 26.12.1 floor (Task 1); `candidateWhere`, `bindDense` and `denseSpaceFilter` as
  they are.
- Produces: `func fusedDenseOptions(where string) string` in
  `internal/arcadedb/document_retrieval_fused.go`.
  - With nothing scoped, `where == "1 = 1" + denseSpaceFilter`, and it returns
    `{ where: { embed_space: :space }, maxDistance: :max_distance }`.
  - Otherwise it returns today's `{ filter: (SELECT @rid FROM Passage WHERE <where>).@rid,
    maxDistance: :max_distance }`.
  - `fusedStatement` calls it.

- [ ] **Failing unit tests** (`document_retrieval_test.go`).
  - `TestFusedStatementUnscopedUsesWhere`: the statement contains `{ where: { embed_space: :space
    }` once and no `filter:`, and the full-text leg still carries `denseSpaceFilter`.
  - `TestFusedStatementScopedKeepsTheSubquery`: the subquery is kept for `DocumentIDs`, for
    `SourceKeys`, and for a `Fields` filter.
- [ ] **The isolation test, rewritten** (`document_retrieval_floor_test.go:56`). It requires
  both legs bound to `:space`:
  - the dense leg by the `where` map or the subquery's `denseSpaceFilter`;
  - the full-text leg by `denseSpaceFilter`.

  Also `params["space"]` equals the query's space. The commit body gives the reason (CLAUDE.md,
  never modify a test to pass).
- [ ] **Run them.** `time go test -race -count=1 -run 'FusedStatement|DocumentLegs|DenseDocument'
  ./internal/arcadedb/`. Expected: FAIL.
- [ ] **Move `fusedStatement`** with its doc comment to `document_retrieval_fused.go`, and add
  `fusedDenseOptions`.
  - The doc comment cites #10169, this spec, and the measured cost: 43.7–51.3 ms against 14.5 ms
    on 7,798 passages.
  - `document_retrieval.go` drops under 560 lines.
- [ ] **Run them again.** Expected: PASS.
- [ ] **The bench** (`document_query_variants_bench_test.go`). "shipped" is now the `where`
  statement. The old one is the variant "dense filter subquery", built by replacing the `where`
  options with the subquery options. The clause-count guards check the new clauses.
- [ ] **Acceptance 3 and 4, live** (tag `arcadedb_integration`).
  - `TestDocumentSearchStaysInItsSpace`: one library with 50 passages in space A and 500 in
    space B.
    - A search in either space returns only its own passages, and as many as its limit.
    - A search in a space with no passages returns 0.
    - The latency of A and B is logged, not gated.
  - `TestScopedDocumentSearchKeepsTheSubquery`: a search scoped to two documents returns only
    them. The same library unscoped returns from the whole space.
- [ ] **Acceptance 2.** Run `TestFusedQueryVariants` on the local stack (26.12.1 since Task 1).
  - Expected: "shipped" and "dense filter subquery" give identical answers on every gold question
    and on 16 of 16 of the large library.
  - Record the medians. Any difference stops the task until it is explained.
- [ ] **Superseded.** Mark `2026-10-17-fused-query-filter-after-rerank-design.md` superseded by the
  native spec, phase A.
- [ ] **Commit.** "Filter the unscoped document query's space with where". Push, then CI green on
  the SHA.

**E2E on the lab VM:**

- [ ] **The update.** Apply it with the operator's click.
- [ ] **The real agent:** document search with citations on questions from the office and code
  gold sets, unscoped and scoped to a folder. Score above 9.8.
  - Read the fused query's latency from the trace before and after the update.
- [ ] **Record and stop.** Update the verification file. Mark phase A done in the spec, with what
  it does not prove. Stop and evaluate with the operator.
