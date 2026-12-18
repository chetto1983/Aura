# Document fields pass gate Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The document fields pass reads the library's due documents only when the library changed, or every 5 minutes, instead of scanning `IndexedDocument` every second.

**Architecture:** Aura adds a NOTUNIQUE index on `IndexedDocument.indexed_at` in the step that puts its triggers on the ingest's types. Each tick, the pass reads a signature `(count(*), max(indexed_at))` first, about 2 ms. It skips the due read when the signature equals the one recorded after the last pass that left nothing due, and that record is less than 5 minutes old. The record lives in memory, per identity, in `docfields.Store`.

**Tech Stack:** Go 1.27, ArcadeDB 26.12.1 (HTTP SQL), the `arcadedb_integration` test tier.

**Spec:** `docs/superpowers/specs/2026-12-18-document-fields-pass-gate-design.md`

## Global Constraints

- Index statement, verbatim: `CREATE INDEX IF NOT EXISTS ON IndexedDocument (indexed_at) NOTUNIQUE NULL_STRATEGY SKIP`. ArcadeDB names it `IndexedDocument[indexed_at]`.
- Signature queries, verbatim: `SELECT count(*) AS n FROM IndexedDocument` and `SELECT max(indexed_at) AS m FROM IndexedDocument`. Not `ORDER BY indexed_at DESC LIMIT 1`, which ArcadeDB 26.12.1 answers with a scan even with the index (measured 2026-12-18).
- Safety interval: 5 minutes (`dueReadEvery = 5 * time.Minute`).
- A signature is recorded only when the due read returned fewer than `passBatch` (200) documents and their marks were written.
- Fail toward the work: a signature that cannot be read runs the due read as today. Its error is joined into the pass's error, which the asset worker logs at Warn.
- The cadence (`runtimeIngestionPollInterval`, 1 s), the `schema:types` read, `completeLibrary` and the trigger stamp version stay as they are.
- Files ≤ 600 LOC; one commit for the task, by pathspec, from WSL with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit`; no AI attribution.

## Review Focus

1. **Clock stepping backwards** (NTP, VM resume): a record dated in the future must not silence the due read. Expected: a negative age counts as expired. Test in Task 1, step 1.
2. **A batch that leaves documents due:** 202 documents indexed at one instant must all be read over consecutive ticks, with no 5-minute wait in between. `TestPassReadsEveryDocumentOfAnInstantABatchSplits` must stay green unchanged.
3. **A late, older-stamped document becoming visible** with the count unchanged (a re-index): it waits at most 5 minutes, and is then read. Test in Task 1, step 1.
4. **The memory starts empty after a restart:** the first tick of a new `Store` runs the due read. Covered by every test, each of which builds a fresh `Store`, so it needs no test of its own.
5. **An identity whose triggers were not ensured yet** (so no index): `max()` still answers, at scan cost, and the gate still works. Expected: no error. Not covered by a test: `completeLibrary` runs `client()`, which creates the index before the signature is read (corrected after the final review, 2026-12-18).

## Decisions taken while writing this plan

- **One task.** The index cannot be seen on the VM without the gate that uses it (CLAUDE.md: a task that cannot be checked live on its own is merged into the task whose behaviour shows it).
- **The test seam is a package variable**, `var readDocumentsDue = documentsDue`, as `runCompleteBatch` already is in `complete.go`. A test wraps it to count due reads. A second seam, `var readLibrarySignature = librarySignatureOf`, lets a test make the signature fail.
- **The clock is `Store.now`**, which already exists and is UTC.
- **The gate's state goes in a new file**, `internal/docfields/pass_gate.go`, and its tests in `internal/docfields/pass_gate_integration_test.go`. `pass.go` changes only in `suggestDue`.

## File structure

| File | Change |
|---|---|
| `prd.md` §11 | a dated paragraph after "2026-12-13: a document carries its extension and its review date" |
| `internal/arcadedb/document_fields_schema.go` | `EnsureDocumentFieldsTriggers` also creates the `indexed_at` index |
| `internal/docfields/pass_gate.go` | new: signature, per-identity record, the skip decision |
| `internal/docfields/docfields.go` | `Store` gains the records map (initialised in `New`) |
| `internal/docfields/pass.go` | `suggestDue` reads the signature and consults the gate |
| `internal/docfields/pass_read.go` | `documentsDue` is called through `readDocumentsDue` |
| `internal/docfields/pass_gate_integration_test.go` | new tests (`//go:build arcadedb_integration`) |
| `docs/superpowers/verification/2026-12-18-document-fields-pass-gate.md` | new: the VM E2E |

---

### Task 1: Gate the due read on the library's signature

**Files:**
- Modify: `prd.md` (§11), `internal/arcadedb/document_fields_schema.go:81-96`, `internal/docfields/docfields.go:31-55`, `internal/docfields/pass.go:174-188`, `internal/docfields/pass_read.go:43-45`
- Create: `internal/docfields/pass_gate.go`, `internal/docfields/pass_gate_integration_test.go`, `docs/superpowers/verification/2026-12-18-document-fields-pass-gate.md`

**Interfaces:**
- Produces, in package `docfields`:
  - `type librarySignature struct { documents int; lastIndexed string }`;
  - `func librarySignatureOf(ctx context.Context, c *arcadedb.Client) (librarySignature, error)`;
  - `var readLibrarySignature = librarySignatureOf`, `var readDocumentsDue = documentsDue`;
  - `const dueReadEvery = 5 * time.Minute`;
  - `func (s *Store) quiet(identityID string, sig librarySignature) bool`: true when the recorded signature equals `sig` and its age per `s.now()` is in `[0, dueReadEvery)`;
  - `func (s *Store) recordQuiet(identityID string, sig librarySignature)` and `func (s *Store) forgetQuiet(identityID string)`.

- [ ] **Step 1: PRD paragraph, then the failing tests**

  **PRD.** Add to `prd.md` §11, right after the 2026-12-13 paragraph, a bold dated paragraph "**2026-12-18: the document fields pass reads the library only when it changed.**". It records the spec's measurements:
  - lab VM: 90 due reads in 90 s at rest, ArcadeDB at 17-28 % of a core;
  - throwaway ArcadeDB 26.12.1: due read 9.7 ms, `count(*)` 1.1 ms, `max(indexed_at)` 8.0 ms without the index and 1.0 ms with it, `ORDER BY … DESC LIMIT 1` 7.5 ms with it;
  - the gate and its 5-minute safety read;
  - what the measurement does not prove (the spec's paragraph).

  Commit it alone, before the code: `Record why the document fields pass will read only a changed library`.

  **Tests.** Write `internal/docfields/pass_gate_integration_test.go` (`//go:build arcadedb_integration`). Use the `indexedLibrary` and `indexDocument` fixtures from `pass_integration_test.go`. A helper `countDueReads(t) *int` swaps `readDocumentsDue` for a wrapper that counts calls, restored with `t.Cleanup`.

  - `TestPassSkipsTheDueReadWhileTheLibraryIsUnchanged`: index `chat/a.pdf` at `2026-12-18 10:00:00.000`. `RunPass`: 1 due read, `Documents == 1`. `RunPass` twice more: still 1 due read, `Documents == 0`.
  - `TestPassReadsAgainWhenTheLibraryChanges`, three subtests, each from a quiet library (one document, one pass, one more pass with no due read):
    - `new document`: index `chat/b.pdf` at `…10:00:01.000`; the next pass does 1 due read with `Documents == 1`;
    - `re-indexed document`: `indexDocument` again on `chat/a.pdf` at `…10:00:02.000`; 1 due read, `Documents == 1`;
    - `deleted document`: `DELETE FROM IndexedDocument WHERE source_key = 'chat/a.pdf'`; 1 due read, `Documents == 0`.
  - `TestPassReadsALateOlderReindexAfterTheSafetyInterval`:
    - index `chat/first.pdf` at `…06:37:41.618` and `chat/late.pdf` at `…06:37:41.615`, then pass until quiet;
    - with `s.now` fixed at T, run `UPDATE IndexedDocument SET indexed_at = '2026-12-18 06:37:41.616' WHERE source_key = 'chat/late.pdf'` (count and max unchanged);
    - `RunPass` at T+1 min: no due read, `Documents == 0`;
    - `RunPass` at T+5 min+1 s: 1 due read, `Documents == 1`.
  - `TestPassDoesNotTrustARecordFromTheFuture`: quiet the library at T. Set `s.now` to T−1 h and update `chat/late.pdf` as above. `RunPass`: 1 due read (Review Focus 1).
  - `TestPassFallsBackToTheDueReadWhenTheSignatureFails`: swap `readLibrarySignature` for one returning `errors.New("signature down")`. Two `RunPass` calls: 2 due reads, and each returned error contains `signature down`.
  - `TestPassCreatesTheIndexedAtIndex`: after `s.Record(ctx, id, "chat/a.pdf")` (which runs `client()`, so the triggers step), `SELECT name FROM schema:indexes WHERE name = 'IndexedDocument[indexed_at]'` returns 1 row.

- [ ] **Step 2: Run the tests and watch them fail**

  A throwaway ArcadeDB (never the shared `aura-arcadedb`):

  ```bash
  PW=$(head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')
  docker run -d --name aura-docfields-gate-test -p 127.0.0.1:24802:2480 \
    -e JAVA_OPTS="-Darcadedb.server.rootPassword=$PW" "$(grep -o 'arcadedata/arcadedb:[^ ]*' compose.yaml)"
  until curl -sf http://127.0.0.1:24802/api/v1/ready >/dev/null; do sleep 1; done
  ARCADEDB_URL=http://127.0.0.1:24802 ARCADEDB_PASSWORD="$PW" go test -race -count=1 -tags arcadedb_integration \
    -run 'TestPass(SkipsTheDueRead|ReadsAgainWhen|ReadsALateOlder|DoesNotTrust|FallsBack|CreatesTheIndexedAt)' ./internal/docfields/
  ```

  Expected: FAIL. It does not compile until the seams exist; once they do, the skip tests count extra due reads and the index test finds 0 rows.

- [ ] **Step 3: Implement**

  - **The index.** In `EnsureDocumentFieldsTriggers`, once the triggers are in place, run the Global Constraints index statement through `c.Command`. Wrap its error as `arcadedb: index indexed_at: %w`. Keep it out of the trigger stamp's hash.
  - **The seam.** `documentsDue` is called through `readDocumentsDue`.
  - **The gate file.** `pass_gate.go` holds the Interfaces block's names. `librarySignatureOf` runs the two Global Constraints queries. It reads `n` as a `float64` (JSON) and `m` as `str(row["m"])`, `""` when null. The records map lives on `Store` under `s.mu`, initialised in `New`.
  - **`suggestDue`:**
    - read `sig, sigErr := readLibrarySignature(ctx, c)`;
    - if `sigErr == nil && s.quiet(identityID, sig)`, return `PassResult{}, nil`;
    - otherwise run the due read and the rest as today;
    - after it: when `sigErr == nil`, the read returned fewer than `passBatch` documents and `markPassed` succeeded (or there was nothing to mark), `recordQuiet(identityID, sig)`; else `forgetQuiet(identityID)`;
    - join `sigErr`, wrapped as `read the library signature: %w`, into the returned error.

- [ ] **Step 4: Run the tests and see them pass**

  The step 2 command, plus the existing pass tests:

  ```bash
  ARCADEDB_URL=http://127.0.0.1:24802 ARCADEDB_PASSWORD="$PW" go test -race -count=1 -tags arcadedb_integration -run 'TestPass' ./internal/docfields/
  ARCADEDB_URL=http://127.0.0.1:24802 ARCADEDB_PASSWORD="$PW" go test -race -count=1 -tags arcadedb_integration -run 'TestDocumentFields' ./internal/arcadedb/
  docker rm -f aura-docfields-gate-test
  ```

  Expected: PASS, `TestPassReadsEveryDocumentOfAnInstantABatchSplits` and `TestPassReadsADocumentThatBecameVisibleLate` included.

- [ ] **Step 5: Commit**

  ```bash
  git add internal/docfields/pass_gate.go internal/docfields/pass_gate_integration_test.go
  LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -m "Read the due documents only when the library changed" -- \
    internal/arcadedb/document_fields_schema.go internal/docfields/docfields.go internal/docfields/pass.go \
    internal/docfields/pass_read.go internal/docfields/pass_gate.go internal/docfields/pass_gate_integration_test.go
  ```

  The body says why: 90 type scans in 90 s at rest on the VM; the signature costs 2 ms with the index; the 5-minute safety read.

- [ ] **Step 6: VM E2E, then stop with the operator**

  Ask the peer sessions for the lab VM, then run `bash scripts/lab_vm_deploy.sh aura`. Expected: `aura health=healthy`, `aura-migrate exit=0`.
  - **Requests at rest.** Capture 90 s of ArcadeDB traffic, as in `D:/tmp/vmq/adb6.sh`: the due query (`SELECT source_key, file_name, card, header_pairs`) drops from 90 to 0 or 1 in 90 s. `count(*)` and `max(indexed_at)` show about 90 each.
  - **CPU.** Three `docker stats` samples of `aura-arcadedb` before and after the deploy.
  - **The index.** `SELECT name FROM schema:indexes WHERE name = 'IndexedDocument[indexed_at]'` on the operator's tenant returns 1 row.
  - **Suggestions.** Upload an invoice-like test document named `[aura-misura]…` through the cockpit, driven with Claude in Chrome. Its suggested fields appear in the file manager within seconds. Delete it afterwards.

  Write `docs/superpowers/verification/2026-12-18-document-fields-pass-gate.md`: what was measured, the before/after numbers, and what it does not prove. Commit it by pathspec. Stop and evaluate with the operator.
