# Library counts from the database: implementation plan (part 1 of 4)

> **For agentic workers:** REQUIRED SUB-SKILL: use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** the Documenti page gets its rows and its counts from one database statement, with the
same numbers as today, so that it opens in about 0.5 s instead of 1.3 s at 100,000 documents.

**Architecture:** three `COLUMNAR` indexes on `IndexedDocument` let ArcadeDB count types,
counterparties and tags while it reads the page (`FACETS`). Aura uses that answer only when it is
complete, and counts in Go as it does today when it is not.

**Tech Stack:** Go (`internal/arcadedb`, `internal/docfields`), ArcadeDB 26.12.1 native, Compose.

**Spec:** [`specs/2026-12-12-library-page-scale-design.md`](../specs/2026-12-12-library-page-scale-design.md),
"Plan 1: the database counts" and "Acceptance". Plans 2, 3 and 4 are written after this one has run
on the VM.

## Global Constraints

- The same rows, order, total and counts as today, in every view. `ListResult` and the HTTP answer
  do not change, so nothing under `web/` does.
- ArcadeDB keeps `mem_limit: 3g` and no `-Xmx`.
- Server argument, exactly: `-Darcadedb.columnar.topMax=20000`.
- Clause order, exactly: `SELECT … WHERE … ORDER BY … FACETS … SKIP … LIMIT …`. The manual shows
  `FACETS` before `ORDER BY`; 26.12.1 refuses that with 400 (measured 2026-12-12).
- The `MISSING` keyword is never written. `missing` is in the answer without it, and with it the
  answer also gains a bucket with a null value (measured 2026-12-12).
- An incomplete answer is never shown and never silent: one `slog.Warn` with the reason, with no
  document, label or person in it.
- Files ≤600 LOC. Go runs in WSL, only the touched packages.

## Review Focus

1. A document labelled a moment ago, while the index still lags: the counts include it at once
   (Task 1, step 4).
2. Documents with no record, with a record and no tags, and with several tags: "unassigned" and the
   total count each document once (Task 1, step 4).
3. More values in one field than a facet may return: every value is still there (Task 1, step 5).
4. A database server still running without the new argument: the page works, at today's speed
   (Task 1, step 5).
5. A library restored from a backup, which does not contain the index's own data: the counts are
   right on the first opening (Task 2, step 4).

## Decisions taken while writing this plan

- **Both tasks are one live slice.** Task 1 is committed but not pushed. It closes with Task 2,
  because Task 2's measurement decides whether it ships at all.
- **When the answer is incomplete, both of today's statements run**, the page's rows included. The
  facets' rows could be kept, but that would be a second path to test for a rare case.
- **Any `ServerError` falls back**, except a missing `IndexedDocument` type, which means an empty
  library as today. A statement that is wrong in itself, such as a search text the index cannot
  parse, then fails in today's path with today's error. A network error or a cancelled request does
  not fall back.
- **"Complete" is four conditions:** every facet present, no `source: unavailable`, `meta.exact`
  true, every `otherCount` zero. `source: scan` is complete: the manual calls it exact, only slower.
- **The total comes from the type facet**, which holds one value per document: its buckets plus its
  `missing`. `otherCount` is zero by then.
- **`LibraryLists` uses the same function** with a page of one row it ignores. The manual says a
  statement with `LIMIT 1` still pays the whole facet pass, so nothing is cut.
- **The indexes are created where the triggers' indexes are**, once per library and process. The
  first opening after the update pays about 2 s at 100,000 documents, once.
- **The bench stays out of the repository**, in `D:/tmp/library-bench`.

## File structure

| File | Responsibility |
|---|---|
| `compose.yaml` | the server argument |
| `scripts/payload_manifest.txt` | regenerated, because `compose.yaml` is a payload file |
| `internal/arcadedb/document_fields_triggers.go` | declares the three properties and their indexes |
| `internal/arcadedb/client.go` | `statementPayload`, extracted from `executeSession` |
| `internal/arcadedb/facets.go` (new) | runs a statement with term facets and says whether the answer is complete |
| `internal/docfields/library_counts.go` (new) | the page and its counts in one read, and the count by scan |
| `internal/docfields/library.go`, `lists.go` | call it; `libraryCounts` and `countFacet` move out |

---

### Task 1: The page and its counts in one statement

**Model:** `opus` for the implementer and for the review: a wrong count is silent.

**Files:**
- Create: `internal/arcadedb/facets.go`, `internal/arcadedb/facets_test.go`
- Create: `internal/docfields/library_counts.go`, `internal/docfields/library_counts_integration_test.go`
- Modify: `compose.yaml`, `scripts/payload_manifest.txt`, `internal/arcadedb/client.go`,
  `internal/arcadedb/document_fields_triggers.go`, `internal/docfields/library.go`,
  `internal/docfields/lists.go`
- Test: `internal/arcadedb/document_fields_triggers_live_test.go`

**Interfaces, produced:**

```go
// internal/arcadedb/facets.go

// TermFacet counts the matches per value of one property. Missing is the matches with no value.
type TermFacet struct {
	Counts  map[string]int
	Missing int
}

// TermFacets is the facets member of an answer. Incomplete, when not empty, says why the counts
// must not be used.
type TermFacets struct {
	ByProperty map[string]TermFacet
	Incomplete string
}

// QueryTermFacets runs a SELECT whose FACETS clause asks TERMS of the named properties.
func (c *Client) QueryTermFacets(ctx context.Context, statement string, params map[string]any,
	properties ...string) ([]map[string]any, TermFacets, error)

// internal/docfields/library_counts.go

// facetTop is how many values a facet returns. The server refuses more than columnar.topMax, which
// compose.yaml sets to the same number.
const facetTop = 20000

type libraryPage struct {
	order       string
	skip, limit int
}

// readLibrary reads one page of the documents where admits, and the counts of all of them.
// ingested is false when nothing was ingested yet.
func readLibrary(ctx context.Context, c *arcadedb.Client, where string, params map[string]any,
	page libraryPage, top int) (result ListResult, rows []map[string]any, ingested bool, err error)

// countByScan is today's libraryCounts, renamed.
func countByScan(ctx context.Context, c *arcadedb.Client, where string, params map[string]any) (ListResult, bool, error)
```

- [ ] **Step 1: The server argument.** In `compose.yaml`, service `arcadedb`, after
  `restoreImportAllowLocalUrls`, add `- -Darcadedb.columnar.topMax=20000`. Its comment says: the
  default of 1,000 values per facet is too low for a library's counterparties, a larger `TOP` is a
  400, and the number is `facetTop` in `internal/docfields/library_counts.go`. Then
  `make payload-manifest` in WSL.
  - Verify: `docker compose up -d arcadedb`, then
    `docker inspect aura-arcadedb --format '{{json .Config.Cmd}}'` holds the argument and the
    container is `healthy`.

- [ ] **Step 2: The answer's reader, test first.** `facets_test.go`, no build tag, with the fake
  server helper `client_test.go` already has. One table test,
  `TestQueryTermFacetsSaysWhenTheCountsAreIncomplete`, asking for `df_type` and `df_tags`:

  | Server answer | `Incomplete` |
  |---|---|
  | both facets `source: index`, `meta.exact: true`, `otherCount: 0` | empty |
  | both `source: scan`, `exact: true` | empty |
  | `df_tags` with `source: unavailable`, `reason: "fallback scans capped"` | contains `fallback scans capped` |
  | `meta.exact: false` | not empty |
  | `df_tags` with `otherCount: 3` | not empty |
  | `df_tags` absent | not empty |
  | no `facets` member | not empty |

  The first row also asserts the rows, `ByProperty["df_type"].Counts` equal to
  `map[string]int{"lbl-a": 2, "lbl-b": 1}` and `Missing == 4`. A second test,
  `TestQueryTermFacetsReturnsTheServersRefusal`, answers 400 and asserts `errors.As` a
  `*ServerError` with `Status == 400`.

- [ ] **Step 3: Implement `QueryTermFacets`.** The wire shape of `facets` is one object per property
  (`source`, `reason`, `otherCount`, `missing`, `buckets: [{value, count}]`) and `meta: {exact}`.
  The payload, `limit: -1` and its comment included, comes from a `statementPayload(language,
  statement, params)` that `executeSession` uses too.
  - Run: `time go test -race -count=1 -run 'TestQueryTermFacets' ./internal/arcadedb/` → PASS.

- [ ] **Step 4: The counts against the scan, test first.** `library_counts_integration_test.go`
  (tag `arcadedb_integration`). Build on `officeLibrary`, then add: one document with a
  counterparty and two tags, one whose only tag was removed again (its record keeps an empty list),
  one image, and two documents with the same bytes.
  - `TestLibraryCountsMatchTheScan`: for each query below, `s.libraryScope`, then `countByScan` and
    `readLibrary(…, facetTop)`. The total and the four `Facets` maps are equal (`maps.Equal`), and
    the rows are the ones `SELECT … ORDER BY … SKIP … LIMIT` returns. Queries: none; `FileType:
    "all"`; a type; a counterparty; `Unassigned: ["tags"]`; `NeedsReview`; `Inbox`;
    `DuplicatesOnly`; `Search: "a"`; `Sort: "file_name"` with `Offset: 1, Limit: 2`; a filter that
    admits nothing.
  - Each case also asserts that the facets answered and not the scan: the same statement through
    `QueryTermFacets` gives `Incomplete == ""`. Without this, a fallback everywhere would be green.
  - `TestLibraryCountsFollowAnEditAtOnce`: ten times in a row, change one document's type with
    `ApplyToDocuments` and call `s.List` immediately. The old type loses one, the new one gains one.

- [ ] **Step 5: The two fallbacks on the real server, test first.** Same file.
  - `TestLibraryCountsFallBackWhenAFieldHoldsMoreValues`: `readLibrary(…, 1)` on a library with two
    types. `otherCount` is then above zero, and the result equals `countByScan`.
  - `TestLibraryCountsFallBackWhenTheServerRefuses`: `readLibrary(…, facetTop+1)`. The test first
    asserts that the statement itself is a 400, then that the result equals `countByScan`.
  - `TestLibraryOfNothingIngested`: a tenant without the `IndexedDocument` type gives
    `ingested == false`, zero rows and the four empty maps.

- [ ] **Step 6: The indexes.** `ensureDocumentFieldsTriggers` appends these statements for
  `IndexedDocument` only:

  ```sql
  CREATE PROPERTY IndexedDocument.df_type IF NOT EXISTS STRING
  CREATE PROPERTY IndexedDocument.df_counterparty IF NOT EXISTS STRING
  CREATE PROPERTY IndexedDocument.df_tags IF NOT EXISTS LIST OF STRING
  CREATE INDEX IF NOT EXISTS ON IndexedDocument (df_type) COLUMNAR
  CREATE INDEX IF NOT EXISTS ON IndexedDocument (df_counterparty) COLUMNAR
  CREATE INDEX IF NOT EXISTS ON IndexedDocument (df_tags BY ITEM) COLUMNAR
  ```

  Update the function's comment: what the three are for, and that they need their property declared.
  - Test: `TestDocumentFieldsTriggersConverge` already runs the ensure twice. After the second run,
    assert that `schema:indexes` holds exactly three indexes of `IndexedDocument` whose `name` ends
    in `_columnar`.

- [ ] **Step 7: Implement `readLibrary`** and use it. Facets, in this order and with these names:
  `df_type`, `df_counterparty`, `df_tags`, each `TERMS TOP <top> ORDER BY VALUE`.
  - `Facets["unassigned"][field]` is set only when it is above zero, as the scan does.
  - On an incomplete answer or a `ServerError`: `slog.Warn("document library counted by scan",
    "reason", …)`, then `countByScan` and today's page query.
  - `Store.List` keeps `withFields` and `withMatches`. `Store.LibraryLists` passes a page of one
    row ordered by `source_key`.
  - `libraryCounts` no longer exists under that name.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run
    'TestLibrary|TestDocumentFieldsTriggers' ./internal/docfields/ ./internal/arcadedb/` against
    the local stack → PASS.

- [ ] **Step 8: The adversarial self-test.** By hand, and reported with its output: stop and start
  the local ArcadeDB between an edit and a `List`; two goroutines calling `List` while a third
  edits; a content search and a note search through `List`, both with the facets answering.

- [ ] **Step 9: Run both packages** with the tag, read the pre-commit hook, commit by pathspec:
  `Let the database count the document library`. Do not push.

---

### Task 2: Measure at 100,000 documents, ship, prove it on the VM

Run by the session that holds the plan, not by a subagent.

**Files:**
- Modify: `prd.md` (§11, one dated paragraph),
  `docs/superpowers/specs/2026-12-12-library-page-scale-design.md` (the "Measured" table, only where
  a figure changes)
- Create: `docs/superpowers/verification/<date>-library-facets.md`

- [ ] **Step 1: The bench on the real code.** In `D:/tmp/library-bench`, point `overlay.json`,
  `build.sh` and `env.sh` at that folder (`t2-env.sh` is there). `benchFacets` and `BenchFacets`
  go: "with FACETS" is `s.List`, "today" is `countByScan` plus the page query. The run fails if
  `s.List` logs `counted by scan` outside the "building" scenario.

- [ ] **Step 2: Measure.** Container of the pinned native image, 3 GB, the new argument, 100,000
  documents, 5,000 counterparties. One heavy run at a time, nothing else on the machine. Medians of:
  - the 15 views, today and now, with the answers compared;
  - writes without and with the indexes: one edit, an edit of 500 documents, 100 new documents;
  - 1, 4, 10 and 20 people opening the page at once, today and now;
  - 20 people opening the page while the indexes are built: errors, answers by scan, time;
  - ArcadeDB's peak memory, after a restart, so that the load's own peak is left out.

- [ ] **Step 3: The gate.** Stop and tell the operator, without pushing, if any of these fails:
  - every view gives the same total, counts, rows and order;
  - opening the page takes 0.6 s or less;
  - an edit of 500 documents costs at most 25% more than without the indexes;
  - 20 people at once wait no longer than today, and nobody gets an error, also while building;
  - no out-of-memory, and the peak stays under 3 GB.

- [ ] **Step 4: Backup and restore.** On the bench database: back it up, restore it under another
  name with the commands `scripts/restore_drill.sh` uses, then compare the "all files" counts of
  the two. Equal on the first read.

- [ ] **Step 5: The VM before.** Read-only, through the cockpit's API with the operator's account:
  save the answers of `GET /api/documents` for the library, "all files", the inbox, "needs review"
  and one type, and the time of each.

- [ ] **Step 6: Ship.** Whole-branch review (`opus`), fix wave, push from WSL with the recipe in
  `CLAUDE.md`, all jobs of the pushed SHA green. The operator applies the update from the cockpit.

- [ ] **Step 7: The VM after.**
  - `docker inspect aura-arcadedb` shows the new argument.
  - The answers of step 5 are equal, apart from documents that arrived meanwhile.
  - In the cockpit, with one `[aura-misura]` document and labels made for the test: give it a type
    and a tag, and see both counters of the filter menus go up by one. Remove the tag, and see
    "unassigned" follow. Filter by the test type, select the whole filter and clear the type: only
    the test document changes.
  - Ask the agent in chat which types and tags the documents have: the numbers are the page's.
  - The daemon's log has no `counted by scan` since the update.
  - Delete the test document and its labels.

- [ ] **Step 8: Record.** The verification file says how the bench library was built, every figure
  of step 2, what the VM showed, and what it does not prove: synthetic documents, one machine, no
  browser timing. prd.md §11 gets the dated paragraph. Commit, push, then **stop and evaluate with
  the operator** before writing plan 2.
