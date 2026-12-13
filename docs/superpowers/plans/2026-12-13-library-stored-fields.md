# Store what a document is: implementation plan (part 3 of 4)

> **For agentic workers:** REQUIRED SUB-SKILL: use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** every indexed document carries its file extension and the date it was reviewed. The
file-type filter and the inbox read those two values instead of working them out for every document
at every request. The first request after an update no longer waits for the library to be stamped
again.

**Architecture:** two new AFTER triggers on `IndexedDocument` keep `df_ext` equal to the lower-cased
last extension of `file_name`, and `df_reviewed_at` joins the existing projection from
`DocumentFields`, on `IndexedDocument` only. Opening a library puts the triggers in place and returns. The document-fields
pass, on the asset worker's one-second tick, completes the old documents two batches at a time.
After the last batch it writes one mark naming the trigger version. With the mark for the current
version, the filters read `df_ext IN :file_extensions` and `df_reviewed_at IS NULL`; without it,
they keep today's form.

**Tech Stack:** Go (`internal/arcadedb`, `internal/docfields`), ArcadeDB 26.12.1 native SQL triggers.

**Spec:** [`specs/2026-12-12-library-page-scale-design.md`](../specs/2026-12-12-library-page-scale-design.md),
"Plan 3: store what a document is" and "Acceptance". Written on 2026-12-13, before plan 2's Task 2
was checked on the VM, at the operator's word ("fai prima il piano 3").

## Global Constraints

- The same rows, order, total and counts as today, in every view, before and after the mark.
- The extension is stored, not the category. `fileTypeGroups` stays the only table that says what a
  spreadsheet is.
- No index on `df_ext` or `df_reviewed_at`. Measured: with one, ArcadeDB uses it and every view
  gets slower (see "Measured before writing").
- The ingest (`services/ingest`) is not touched, and no file is read again.
- The first request after an update never waits on the completion.
- Triggers are AFTER only, one statement each. A string literal inside a body is double-quoted,
  because the body itself sits inside `EXECUTE SQL '…'`.
- The completion writes one batch at a time under `lockIdentity`, so an operator's edit waits at most
  one batch.
- Nothing changes in `compose.yaml`, in the cockpit or in the agent's tools: the agent always asks
  `FileType: "all"` and never the inbox.
- Logs and errors carry no file name, document, label or person.
- Files ≤600 LOC. Go runs in WSL, only the touched packages.

## Review Focus

1. A document is reviewed, or reopened, between two batches of the completion. After the mark it is
   in the inbox exactly when today's form says so (Task 1, step 1).
2. A batch fails, for example on a write the ingest makes to the same row at the same moment. The
   mark is not written, the next tick goes on, and suggestions still run that tick (Task 1, step 4).
3. File names in capitals, with no dot, with two dots, ending in a dot, starting with a dot, with
   accents, or with no name at all: each one lands under the same type as today's `LIKE` (Task 1,
   step 1; Task 2, step 1).
4. A later update changes the triggers again. The old mark no longer counts, so the filters go back
   to today's form until the new completion ends (Task 2, step 2).
5. An identity that has never ingested anything has no `IndexedDocument` type. Its page answers
   with nothing and no error, and the pass does not fail (Task 1, step 4).

## Measured before writing

On the bench of plans 1 and 2, 2026-12-13: 128,000 synthetic documents (112,673 in the default
view), 97,250 records, the shipped settings (3 GB, page cache 1,024 MB), medians of 5. The values
were filled by hand with the trigger's own expression. Every view gave the same rows, total and
facets in both forms.

| View | Today | Stored, no index | Stored, index on `df_ext` |
|---|---|---|---|
| Opening: facets / count / page 2 rows | 693 / 265 / 329 ms | 441 / 34 / 94 ms | 1,077 / 554 / 1,040 ms |
| Inbox: facets / count | 2,231 / 1,821 ms | 279 / 41 ms | 1,032 / 814 ms |
| Spreadsheets: facets | 359 ms | 125 ms | 144 ms |
| PDF only: facets | 344 ms | 338 ms | 951 ms |
| One type: facets | 189 ms | 80 ms | 617 ms |
| Neighbours from the own place, default view | 914–957 ms | 291–363 ms | 5.4–6.2 s |
| Neighbours from the own place, inbox | 4.8–5.1 s | 235–294 ms | 4.7 s |

An index on both new properties was no better than an index on `df_ext` alone. ArcadeDB's peak
memory stayed between 2.3 and 3.1 GB, with no out-of-memory error.

| Writing | Time |
|---|---|
| Filling `df_ext` on 128,000 documents, batches of 500 | 39.8 s, 148 ms per batch |
| Re-stamping 97,250 records, batches of 500, with the triggers | 31.4 s, 160 ms per batch |
| The first request after a version change, today | 34 s, spent re-stamping before it answers |

The `df_ext` triggers, measured on the same library in four rounds of `TestBenchWrite`:
- Their body reads back from `schema:triggers` equal to the one sent.
- A rename to `rinominato.XLSX` stores `xlsx`, and one to `senza_punto` stores `""`. New documents
  named `Nota.Docx`, `LEGGIMI` and `archivio.tar.GZ` store `docx`, `""` and `gz`.
- An edit of 500, the eight medians in the order they ran, with the server restarted before rounds 1
  and 3: without, with, without, with (790, 1,093, 467, 453 ms), then with, without, with, without
  (915, 568, 563, 497 ms). The first block after a start is slow either way. The one reading against
  the triggers is 1,093 ms, in the second slot after a start, where the slot without them gave
  568 ms. Task 1 measures it again under its own gate.
- One edit takes 2.0–2.2 ms either way.
- 100 new documents take 240–296 ms without the triggers and 270–321 ms with them.

Two forms failed:
- `if(a >= 0, …)` is a syntax error inside `UPDATE … SET`. The condition needs its own parentheses,
  `if((a >= 0), …)`, as the manual's example writes it.
- With no `file_name`, `if((…), …, "")` gives `null`, not `""`. An `UPDATE` that writes the same
  `null` again still counts one row, so a walk on `df_ext IS NULL` would find those documents forever.
  Wrapped in `ifnull(…, "")`, a nameless document stores `""`, and the next walk finds none
  (probed 2026-12-13).

**What this does not prove.** The filled values came from a bench script, not from the completion
this plan builds, so the plan measures it again (Task 1, step 6). `df_reviewed_at` was a declared
DATETIME on the bench; in Aura it copies `reviewed_at`, which `script.go` writes as RFC3339 text, so
it stays undeclared (see the decisions). Its `IS NULL` is measured again on the real code. The
names on the bench are synthetic. One person was measured, not twenty.

## Decisions taken while writing this plan

- **No index on the new properties**, as measured.
- **`df_ext` is declared `STRING`; `df_reviewed_at` is not declared.** A declared DATETIME would
  have ArcadeDB convert the RFC3339 text inside the trigger, and a failing trigger fails the
  operator's edit. Only `IS NULL` reads it.
- **`df_reviewed_at` is kept on `IndexedDocument` only.** Today a review changes no projected
  column, so it writes no indexed row. Copied onto passages too, each review and each reopen would
  rewrite every passage of the document, and nothing reads the date there. A projection entry
  therefore says whether it is the document's alone.
- **No extension is `""`, not `null`.** `df_ext IS NULL` therefore means "not computed yet", which
  is what the completion walks. This is not a field the operator fills: the promise to ArcadeDB
  upstream, that an empty field in Aura is null, is about the operator's fields.
- **The expression:**
  `ifnull(if((file_name.lastIndexOf(".") >= 0), file_name.subString(file_name.lastIndexOf(".") + 1).toLowerCase(), ""), "")`.
  It gives the same answer as today's `LIKE '%.<ext>'` for every group, because no extension in
  `fileTypeGroups` holds a dot (`filecard.SourceExtensions` checked). A missing name stores `""`, and
  today's `LIKE` never matched one either.
- **The completion walks `df_ext IS NULL`.** If a later change alters the expression, the rows
  already filled need a walk of their own; none is planned.
- **Creating or replacing a trigger deletes the mark.** Otherwise, after a rollback to an older Aura
  and a new update, the mark would name the current version while the review dates were left
  stale by the older triggers, which never copied them.
- **The mark** is a `DocumentFieldsStamp` document, `id = 'library'`, carrying `version`, written
  with `UPDATE … UPSERT WHERE id = 'library'` over a UNIQUE index on `id`. `UPSERT` is documented in
  `sql-update.adoc` and is the repository's own pattern (`internal/arcadedb/memory.go`).
- **Two batches per tick.** At 1 s per tick and 150 ms per batch, 128,000 documents complete in
  about four to five minutes, and ArcadeDB is busy with it at most 0.3 s in every second.
- **A failed batch does not stop the pass.** Its error is joined with the pass's, and the next tick
  tries again.
- **Until the mark is seen, each request reads it**: one small query. After that, the Store holds
  it, as it already holds the schema's state.
- **The tests that expected the re-stamp inside `EnsureDocumentFieldsTriggers`** now drive the
  completion explicitly. The spec moves the re-stamp out of the first request, so the tests change
  with it, and the commit message says so.
- **Plan 2's unpushed neighbours commit (`97b8ef027`) rides the first push of this plan.** Its own
  gate is re-measured in Task 2, step 5: the own place was 1.08–1.52 s against 1.2 s, and the
  measurement above puts it at 0.24–0.36 s once the filters read what is stored.
- **LibreChat / Hermes:** the spec's section covers this plan, and nothing in it is reopened.

## File structure

| File | Responsibility |
|---|---|
| `internal/arcadedb/document_fields_triggers.go` | the projection gains `df_reviewed_at`; the two `df_ext` triggers; `df_ext` declared |
| `internal/arcadedb/document_fields_complete.go` (new) | one batch of the completion, and the mark |
| `internal/arcadedb/document_fields_schema.go` | the `DocumentFieldsStamp` type; the triggers no longer re-stamp |
| `internal/docfields/docfields.go` | the `schemaComplete` state |
| `internal/docfields/complete.go` (new) | the completion on the pass's tick; whether a library reads what is stored |
| `internal/docfields/pass.go` | `RunPass` completes before it suggests |
| `internal/docfields/library.go`, `library_search.go`, `library_file_type.go`, `library_query.go` | the two filters in their stored form |

Each task ends live: its own bench check, push, the VM, then a stop with the operator.

---

### Task 1: The database stores what a document is, and the first opening stops waiting

**Model:** `opus` for the implementer and for the review. Triggers fire on the operator's writes, and
the completion writes beside the ingest.

**Files:**
- Create: `internal/arcadedb/document_fields_complete.go`,
  `internal/arcadedb/document_fields_complete_live_test.go`, `internal/docfields/complete.go`,
  `internal/docfields/complete_integration_test.go`
- Modify: `internal/arcadedb/document_fields_triggers.go`, `document_fields_schema.go`,
  `internal/docfields/docfields.go`, `pass.go`
- Test: `internal/arcadedb/document_fields_triggers_live_test.go`,
  `document_fields_schema_test.go`, `document_space_live_integration_test.go`

**Interfaces, produced:**

```go
// internal/arcadedb/document_fields_complete.go

// DocumentFieldsStampType holds the mark of a complete library: one row, id "library".
const DocumentFieldsStampType = "DocumentFieldsStamp"

// CompleteDocumentFields runs one batch of the completion: the records not yet stamped under the
// current triggers, then the documents with no df_ext. When neither has anything left it writes
// the mark and reports done.
func (c *Client) CompleteDocumentFields(ctx context.Context) (done bool, err error)

// DocumentFieldsComplete reports whether the mark names the current triggers.
func (c *Client) DocumentFieldsComplete(ctx context.Context) (bool, error)

// internal/docfields/complete.go
const completeBatchesPerTick = 2
func (s *Store) completeLibrary(ctx context.Context, identityID string) error
// stored reports whether the identity's library reads what is stored, reading the mark until it is.
func (s *Store) stored(ctx context.Context, identityID string, c *arcadedb.Client) (bool, error)
```

- [ ] **Step 1: The triggers, test first.** In `document_fields_complete_live_test.go` (tag
  `arcadedb_integration`, `disposableArcadeClient`):
  - `TestDocumentFieldsExtensionFollowsTheName`: each name is written both by `INSERT` and by
    CocoIndex's `MERGE … SET n += $props`. `Offerta.PDF` stores `pdf`, `LEGGIMI` stores `""`,
    `archivio.tar.GZ` stores `gz`, `file.` stores `""`, `.pdf` stores `pdf`, `Fattura è.Docx` stores
    `docx`, and a row with no `file_name` stores `""`. A rename to `dati.XLSX` stores `xlsx`. An
    `UPDATE` of another property leaves `df_ext` as it was.
  - `TestDocumentFieldsReviewDateIsProjected`: a record with `reviewed_at` puts the same text in
    `df_reviewed_at` on its document, and its passages get no `df_reviewed_at`. Clearing
    `reviewed_at` clears it, deleting the record clears it, and `ClearDocumentFields` on a moved key
    clears it.
  - `TestDocumentFieldsCompleteInBatches`, on a fixture whose batches are known:
    - The library is written before the triggers exist, as an old library was: 1,100 documents with
      a record, 300 of the records reviewed, and 1,200 documents with no record. No document has
      `df_*` or `df_ext`, and no record has a `stamp_version`. So every cascade writes its document,
      and the counts below hold. An `UPDATE` that changes nothing fires no trigger.
    - `EnsureDocumentFieldsTriggers` returns with the projection still unstamped, and
      `DocumentFieldsComplete` is false.
    - `CompleteDocumentFields` answers false exactly four times, then true. The re-stamp takes
      500 + 500 + 100 records, and its cascade fills `df_ext` on their documents. The walk then
      takes 500 + 500 + 200 documents.
    - Afterwards no `df_ext` is null, every reviewed document carries its `df_reviewed_at`, and
      `DocumentFieldsComplete` is true.
    - One record is reviewed and another reopened between two batches, and both are right at the
      end.
    - Writing `version = 'old'` into the mark makes `DocumentFieldsComplete` false again, and so
      does replacing a trigger.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestDocumentFields' ./internal/arcadedb/` → FAIL.

- [ ] **Step 2: Implement the database side.**
  - `documentFieldsProjection` gains `{"df_reviewed_at", "reviewed_at"}`, marked as the
    document's alone: `projectionSet` leaves it out for `Passage`.
  - `documentFieldsTriggers()` gains `df_ext_created_document` (AFTER CREATE) and `df_ext_document`
    (AFTER UPDATE) on `IndexedDocument`. Both run
    `UPDATE $record.@rid SET df_ext = <expr> WHERE df_ext IS NULL OR df_ext <> <expr>`, with the
    expression from the decisions. They converge and enter `documentFieldsStampVersion()` like the
    others.
  - `ensureDocumentFieldsTriggers` declares `IndexedDocument.df_ext STRING`, with no index.
  - `documentFieldsSchemaStatements` creates `DocumentFieldsStamp` with `id STRING` UNIQUE and
    `version STRING`.
  - `EnsureDocumentFieldsTriggers` no longer calls the re-stamp. When `ensureDocumentFieldsTriggers`
    creates or replaces any trigger, it deletes the mark.
  - `restampDocumentFields` becomes one batch inside `CompleteDocumentFields`. That function runs one
    re-stamp batch; if the batch updated `restampBatch` rows it returns false. Otherwise it runs one
    `UPDATE IndexedDocument SET df_ext = <expr> WHERE df_ext IS NULL LIMIT 500`, and returns false
    if that updated 500. Otherwise it writes the mark and returns true.
  - The live tests that waited on the re-stamp in `EnsureDocumentFieldsSchema`
    (`TestDocumentFieldsTriggersConverge`, and the re-stamps in
    `document_space_live_integration_test.go`) call `CompleteDocumentFields` until done.
  - Run the step 1 command, plus `-run 'TestDocumentFieldsTriggers|TestDocumentSpace'` → PASS.

- [ ] **Step 3: The Store, test first.** `complete_integration_test.go` (tag `arcadedb_integration`):
  - `TestFirstRequestDoesNotWaitForCompletion`: on a library of 1,200 documents with stale stamps,
    the first `List` answers with today's totals, and afterwards some records are still unstamped.
    Each `RunPass` completes at most `completeBatchesPerTick` batches. After enough passes `stored`
    is true and the log has one line naming the identity and the version.
  - `TestPassStillSuggestsWhenABatchFails`: the seam, a package variable in `complete.go` holding
    `(*arcadedb.Client).CompleteDocumentFields`, returns an error once. `RunPass` returns that error joined with the pass's result, the
    new document's suggestion is still written, and the next pass completes.
  - `TestLibraryWithNothingIngested`: with no `IndexedDocument` type, `List` answers zero and no
    error, `RunPass` returns no error, and `stored` is false.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestFirstRequest|TestPassStill|TestLibraryWithNothing' ./internal/docfields/` → FAIL.

- [ ] **Step 4: Implement the Store side.**
  - `schemaState` gains `schemaComplete` after `schemaReady`.
  - `completeLibrary` returns at once when the state is `schemaComplete`. It calls `s.client` and does
    nothing until the state is `schemaReady`. Then it runs up to `completeBatchesPerTick` calls of
    `CompleteDocumentFields`, each under `lockIdentity(identityID)`. On done it sets
    `schemaComplete` and logs `slog.Info("document library complete", "identity", id, "version", v)`.
  - `stored` reads `DocumentFieldsComplete` while the state is `schemaReady`, and promotes the state
    when it answers true.
  - `RunPass` calls `completeLibrary` after `hasIndexedDocuments`, and joins its error with the
    pass's own.
  - Run the step 3 command and the package's existing pass tests,
    `-run 'TestFirstRequest|TestPassStill|TestLibraryWithNothing|TestPass|TestRunRule'` → PASS.

- [ ] **Step 5: The adversarial self-test.** By hand, reported with its output:
  - a batch while CocoIndex merges the same document;
  - an operator's edit arriving during a batch, which waits at most one batch;
  - a process stopped halfway through the completion, which a new process resumes with no mark
    written early;
  - two Stores of one identity, one completing while the other reads the mark;
  - a `reviewed_at` written by Go and read back as `df_reviewed_at` text, unchanged.

- [ ] **Step 6: Commit, review, measure, ship, prove it on the VM.**
  - Commit by pathspec: `Store a document's extension and review date, completed in the background`.
    The body says why the re-stamp tests changed. Then the task review, and one fix round if it
    opens.
  - Bench on a fresh copy of the 128,000-document library, with `stamp_version` made stale:
    - the first request's time, which must be under 3 s against today's 34 s;
    - the completion's total time and batches;
    - the opening timed every 10 s while the completion runs;
    - an edit of 500, a review of 500, a reopening of 500, one edit and 100 new documents, before
      and after, warm, alternating the order as in "Measured before writing";
    - `TestPlan3Read` against the library the completion filled: every view equal, with its times;
    - ArcadeDB's peak memory.
    **Stop without pushing** if any request errors, if memory passes 3 GB, or if a warm edit, review or
    reopening of 500 costs more than a quarter over today's.
  - Push, all jobs green, the VM updated.
  - On the VM, in the operator's Chrome:
    - the first opening of Documenti after the update, timed in the network list;
    - the "document library complete" log line;
    - `SELECT count(*) FROM IndexedDocument WHERE df_ext IS NULL` gives 0;
    - with 10 `[aura-misura]` documents: rename one and read its `df_ext`; review one and read its
      `df_reviewed_at`.
    Cleanup afterwards.
  - Verification file `docs/superpowers/verification/2026-12-13-library-stored-fields.md`, with what
    it does not prove. Then **stop and evaluate with the operator.**

---

### Task 2: The filters read what is stored

**Model:** `opus` for the implementer and for the review: a wrong count is silent.

**Files:**
- Create: `internal/docfields/library_stored_integration_test.go`
- Modify: `internal/docfields/library.go`, `library_search.go`, `library_file_type.go`,
  `library_query.go`
- Test: `internal/docfields/workspace_test.go`, `library_file_type_test.go`

**Interfaces:**
- Consumes: `(*Store).stored` from Task 1.
- Produces:

```go
// internal/docfields/library_file_type.go
// fileTypeExtensions is every extension of a file type, "documents" being the document groups.
func fileTypeExtensions(kind string) []string

// internal/docfields/library.go, library_search.go: the stored form when stored is true
func libraryPredicates(q ListQuery, params map[string]any, stored bool) ([]string, error)
func workspacePredicates(q ListQuery, params map[string]any, stored bool) []string
```

- [ ] **Step 1: Same answers in both forms, test first.** `library_stored_integration_test.go` (tag
  `arcadedb_integration`).
  - The library: `A.PDF`, `b.pdf`, `c.tar.gz`, `LEGGIMI`, `file.`, `.pdf`, `foto.JPG`, `dati.CSV`,
    `x.docx.bak`, `Relazione è.Docx`, and a document with no name. Two of them are reviewed, one was
    reviewed and then reopened, and one has no record.
  - `TestStoredFiltersAnswerAsToday`: before completion and after it, `List` with `CountFacets`
    gives the same rows, total and facets for:
    - every file type, "documents" and "all";
    - the inbox alone, and the inbox with each file type;
    - each of those combined with a type, needs review, a content search, a note, sort by name, and
      `Offset: 1, Limit: 2`.
  - `TestStoredFiltersFollowARenameAndAReview`: after the mark, a document renamed to `dati.xlsx`
    moves from PDF to spreadsheets. Reviewing a document takes it out of the inbox, and reopening it
    brings it back, each on the next `List`.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestStoredFilters' ./internal/docfields/` → PASS before any change: it proves today's answers are the baseline.

- [ ] **Step 2: The switch, test first.**
  - `workspace_test.go`: `libraryPredicates` with `stored` false gives today's text. With `stored`
    true, "documents" gives `df_ext IN :file_extensions`, with every document extension in the
    parameter. The inbox gives `df_reviewed_at IS NULL`. "all" adds no file-type predicate.
  - `library_file_type_test.go`: `fileTypeExtensions` for each kind, and "documents" as the union of
    the document groups. `TestNoFileTypeExtensionHoldsADot`: no extension of any group holds a dot,
    because the stored form keeps only the part after the last one.
  - `TestStoredFiltersWaitForTheMark` (integration): after completion, set one PDF's `df_ext` to
    `zzz` by hand and write `version = 'old'` into the mark. A new Store's PDF filter still finds the
    document, because today's form ignores `df_ext`. With the mark written again, the document is no
    longer found, which shows the stored form is the one in use.
  - Run: `time go test -race -count=1 -run 'TestWorkspace|TestFileType' ./internal/docfields/` and
    `time go test -race -count=1 -tags arcadedb_integration -run 'TestStoredFiltersWaitForTheMark' ./internal/docfields/` → FAIL.

- [ ] **Step 3: Implement.**
  - `libraryScope` resolves the client first, then `s.stored`, then the predicates.
  - The file-type predicate in the stored form is `df_ext IN :file_extensions`, with
    `fileTypeExtensions(kind)` as the parameter. The inbox is `df_reviewed_at IS NULL`.
  - `library_query.go`'s validation call passes false.
  - `fileTypePredicate` keeps its `LIKE` form for `stored` false, and its parameter loop reads
    `fileTypeExtensions`.
  - Run the commands of steps 1 and 2, then `-run 'TestList|TestLibrary|TestNeighbors'` with the tag → PASS.

- [ ] **Step 4: The adversarial self-test.** By hand, reported with its output:
  - the mark written while a `List` reads it;
  - a document reviewed in the cockpit and the inbox reloaded at once;
  - a 37-extension parameter against a name in capitals;
  - an identity whose triggers changed under a running process, which keeps answering in today's
    form until its mark is new.

- [ ] **Step 5: Commit, review, measure, ship, prove it on the VM, close the plan.**
  - Commit by pathspec: `Filter by the stored extension and review date once a library is complete`.
    Then the task review, and one fix round if it opens.
  - Bench at 128,000 documents, before and after:
    - the views of "Measured before writing" equal and timed;
    - the inbox under 0.6 s (the spec's target);
    - neighbours from the own place under 1.2 s, default view and inbox, which is plan 2's open gate.
    **Stop without pushing** if an answer differs.
  - Push, all jobs green, the VM updated.
  - In the operator's Chrome, with 60 `[aura-misura]` documents:
    - each file type's number before the push equals the one after;
    - the inbox opens, a document reviewed leaves it, and a reopened one comes back;
    - an uploaded `.XLSX` appears under spreadsheets;
    - a copied document link finds its neighbours.
    Cleanup afterwards.
  - Whole-branch review (`opus`), fix wave. The verification file gets the final numbers and what
    they do not prove; prd.md §11 gets its dated paragraph. Then **stop and evaluate with the
    operator**, who decides between finishing plan 2 (Task 2's VM run, Task 3) and starting plan 4.
