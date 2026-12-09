# CodeQL Go alerts triaged and closed. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Status (2026-12-09):** written, not started.

**Goal:** Close all 23 open CodeQL Go alerts for reasons that hold. Three spots get code changes,
and every other alert is dismissed with its trace.

**Architecture:** Two slices:
1. **Three code changes, one commit.**
   - `copyTo` in the idempotency middleware sets `nosniff` and a default Content-Type (#535).
   - `colIndex` saturates instead of wrapping (#717, #718).
   - `escapedRune` parses at its true bit size (#722).
2. **Live check and dismissals.** After the push the VM is updated and both behaviours run for
   real. CodeQL re-reads the pushed SHA. Every alert still open is dismissed with the trace from
   the spec.

**Tech Stack:** Go 1.27.4, `net/http`, `log/slog`, GitHub code scanning (CodeQL, `gh api`).

**Spec:** [docs/superpowers/specs/2026-12-09-codeql-go-triage-design.md](../specs/2026-12-09-codeql-go-triage-design.md). The approach was chosen by the operator on 2026-12-09.

## Global Constraints

- **Model.** The idempotency middleware is HTTP gateway code, so Task 1 is a risky task. Its
  implementer and its review run on `opus` (CLAUDE.md, review cadence). Every other subagent runs
  on `sonnet`.
- **Shell.** `GO '<cmd>'` stands for
  `wsl -e bash -lc 'cd /mnt/d/Aura && export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH" && <cmd>'`.
  Never run Go, node or an `.exe` on the Windows host.
- **Commit and push** from WSL:
  - commit with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks`, by pathspec;
  - never `--no-verify`, never amend, no AI attribution;
  - push with the CLAUDE.md recipe, after telling the peer sessions.
- **Behaviour is kept.** A Content-Type the handler set is never replaced. `colIndex` returns
  today's value for every reference of at most 3 letters. `escapedRune` returns today's rune for
  every 4-digit hex input.
- **Dismissals.** Reason `false positive`. Each comment holds the trace in one line, at most 280
  characters, taken from the spec's table. Dismiss one alert at a time with
  `gh api -X PATCH repos/chetto1983/Aura/code-scanning/alerts/<n> -f state=dismissed -f dismissed_reason="false positive" -f dismissed_comment="<line>"`,
  a few seconds apart. Nothing is dismissed before CodeQL has read the pushed SHA.
- **Test writes on the VM.** Writes made on the VM are tagged `[aura-misura]` and deleted
  afterwards.

## Review Focus

1. **A handler that sets its own Content-Type**, for example `http.Error`'s
   `text/plain; charset=utf-8` or `application/problem+json`. It must keep it byte for byte.
2. **An empty body on a 204 replay.** No Content-Type is invented for a body that does not exist,
   and the status is unchanged.
3. **The stored-replay path** (`writeIdempotencyDecision`). It already sets its own headers and
   must not get a second, conflicting Content-Type.
4. **An xlsx with a 4-letter column reference** (`AAAA1`, above 256). It is still skipped by the
   `maxXlsxCols` guard, not truncated into a real column.
5. **A reference long enough to overflow `int`** (20 or more letters). It saturates, and never
   lands on a column from 0 to 255.

---

### Task 1: Three spots made honest

**Files:**
- Modify: `internal/agui/idempotency_http.go` (`copyTo`, near :430)
- Modify: `internal/agent/tools/document_extract.go` (`colIndex`, :293)
- Modify: `internal/storedjson/storedjson.go` (`escapedRune`, :186-189)
- Test: `internal/agui/idempotency_http_test.go`, `internal/agent/tools/document_extract_test.go`,
  `internal/storedjson/storedjson_test.go`

**Interfaces:**
- Consumes: nothing new.
- Produces: no signature changes. `colIndex(ref string) int` keeps its signature, and its result
  is capped at `maxXlsxCols` or above.

- [ ] **Step 1: Write the failing tests**
  - `TestIdempotencyMutationNonJSONBodyIsNeverSniffedAsHTML`. A mutation handler wrapped by
    `idempotencyMutation` writes `<script>alert(1)</script>` with no Content-Type. The client sends
    a valid `Idempotency-Key`. The response has `X-Content-Type-Options: nosniff` and
    `Content-Type: text/plain; charset=utf-8`, and the body is unchanged. Build the router the way
    the existing tests in `idempotency_http_test.go` do.
  - `TestIdempotencyMutationDefaultsJSONContentType`. The handler writes `{"ok":true}` with no
    Content-Type. The response has `Content-Type: application/json` and `nosniff`.
  - `TestIdempotencyMutationKeepsHandlerContentType`. The handler sets
    `application/problem+json` and writes JSON. That Content-Type is unchanged, and `nosniff` is
    set. This covers Review Focus 1.
  - `TestIdempotencyMutationNoContentTypeForEmptyBody`. The handler answers 204 with no body.
    There is no Content-Type, and the status is 204. This covers Review Focus 2.
  - `TestColIndexSaturatesOnOversizedReference`:
    - `colIndex("A1")==0`, `colIndex("Z1")==25`, `colIndex("AA1")==26` and `colIndex("IV1")==255`;
    - `colIndex("AAAA1") >= maxXlsxCols`;
    - `colIndex(strings.Repeat("Z", 40)+"1") >= maxXlsxCols`, and it is not negative.

    This covers Review Focus 4 and 5.
  - `TestXlsxSheetRowsSkipsOversizedReference`. A row holds `A1="a"` and a cell whose reference
    is 40 `Z`s plus `1`, with value `"x"`. `xlsxSheetRows` returns the row `["a"]` and no `"x"`.
    Build the row XML the way `document_extract_test.go` already does.
  - `TestEscapedRuneFullRange`: `escapedRune([]byte("0041"))=='A'` and
    `escapedRune([]byte("FFFF"))==0xFFFF`. This one passes before and after: it pins the behaviour
    the change must keep.

- [ ] **Step 2: Run the tests and watch the new ones fail**

Run: `GO 'go test -race -count=1 -run "TestIdempotencyMutation|TestColIndex|TestXlsxSheetRows|TestEscapedRune" ./internal/agui/ ./internal/agent/tools/ ./internal/storedjson/'`
Expected:
- FAIL: the nosniff and default Content-Type assertions, and the 40-letter `colIndex` case.
- PASS: `TestEscapedRuneFullRange`, `TestIdempotencyMutationNoContentTypeForEmptyBody`,
  `TestIdempotencyMutationKeepsHandlerContentType` apart from its nosniff assertion, and
  `TestXlsxSheetRowsSkipsOversizedReference` if the wrap happens to land outside 0-255.

- [ ] **Step 3: Implement**
  - **`copyTo`.** After copying the handler's headers and before `WriteHeader`:
    - set `X-Content-Type-Options: nosniff`;
    - if the body is not empty and no Content-Type is set, set `application/json` when
      `json.Valid(body)`, and `text/plain; charset=utf-8` otherwise.
  - **`colIndex`.** Stop accumulating once `idx` reaches the cap, and return it. Choose the cap
    and where it lives; it must be at least `maxXlsxCols` (spec, "Left to the builder").
  - **`escapedRune`.** Call `strconv.ParseUint(string(hex), 16, 16)`.

- [ ] **Step 4: Run the tests and see them pass, with the packages' existing tests**

Run: `GO 'go test -race -count=1 ./internal/agui/ ./internal/agent/tools/ ./internal/storedjson/'`
Expected: `ok` for all three packages.

- [ ] **Step 5: Adversarial self-test before committing.** Check each case below and say what you
  found:
  - a handler that calls `WriteHeader` without `Write`;
  - a handler that sets a Content-Type with different casing (`content-type`);
  - the overflowed-body branch (`:373`) and the stored-replay branch (`writeIdempotencyDecision`),
    which must still produce exactly one Content-Type;
  - `colIndex("")` and `colIndex("1")`, which must still return 0.

- [ ] **Step 6: Commit**

```bash
LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -m "fix(security): close the three CodeQL alerts that code can answer" -- internal/agui/idempotency_http.go internal/agui/idempotency_http_test.go internal/agent/tools/document_extract.go internal/agent/tools/document_extract_test.go internal/storedjson/storedjson.go internal/storedjson/storedjson_test.go
```

The body names #535, #717, #718 and #722, and says the triage found no victim for any of them.

### Task 2: Live check, dismissals and the record

**Files:**
- Create: `docs/superpowers/verification/2026-12-09-codeql-go-triage.md`
- Modify: this plan's status line

**Interfaces:**
- Consumes: Task 1's commit.
- Produces: nothing for code.

- [ ] **Step 1: Push**, after telling the peer sessions. Wait until CI and CodeQL are green on the
  pushed SHA.
- [ ] **Step 2: Update the VM.** The operator presses "Aggiorna subito". Check that `/healthz`
  `build_commit` is the pushed SHA.
- [ ] **Step 3: Drive both behaviours for real.**
  - **Idempotency.** Send one cockpit mutation with an `Idempotency-Key` through the API driver:
    create an `[aura-misura]` item, then delete it. The response carries
    `X-Content-Type-Options: nosniff` and its usual Content-Type.
  - **xlsx.** Upload an `[aura-misura]` xlsx with cells `A1`, `C1` and `AA2`. Ask the agent in chat
    to read it, then delete it. The extract shows the three values in their columns. This is one
    model turn, the only paid call in the plan.
- [ ] **Step 4: Read the code-scanning state on the pushed SHA.** List the CodeQL alerts that are
  still open:
  - one of #535, #717, #718 or #722 still open is dismissed with the spec's reason, plus "code made
    honest in <sha>";
  - the other 18 are dismissed one by one with their line from the spec's table.

  Then check that the open CodeQL count is 0.
- [ ] **Step 5: Write the verification file.** It holds:
  - each alert's trace, from the triage notes `D:/tmp/codeql-triage-A-2026-12-09.md` and
    `D:/tmp/codeql-triage-B-2026-12-09.md`;
  - the CodeQL analysis id, the VM run, and the `[aura-misura]` writes and their deletion;
  - what this does not prove: dismissals answer today's code, so a new caller of the same sinks
    gets a fresh alert, which needs its own trace.

  Mark this plan closed and commit both files by pathspec.
