# document_search lighter results Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A ranked `document_search` result fits 12,000 characters, so fifteen searches leave most of the conversation window free.

**Architecture:** The fit-to-cap that already exists (`marshalFitted`, `document_search_fit.go`) drops whole documents from the bottom of the ranking into `omitted_documents` until the result fits. Today it fits to the tool-call preview cap (30,000). It now fits to the smaller of that cap and a search-only cap of 12,000. The preview cap itself, the listing, the store and the HTTP API are unchanged.

**Tech Stack:** Go 1.27, encoding/json.

**Spec:** `docs/superpowers/specs/2026-12-19-document-search-lighter-results-design.md` (prd.md §11, 2026-12-19).

## Global Constraints

- Search cap: 12,000 characters, a constant `documentSearchResultCap`. Not an env knob (the spec makes it one only if the reruns show the right value differs by deployment).
- The fit applies only when the call has a preview cap (`PreviewCap(ctx) > 0`): it fits to `min(PreviewCap(ctx), documentSearchResultCap)`. With no preview cap nothing is fitted, as today.
- A listing (no query) is never fitted: it pages with `next_offset`.
- A single document larger than 12,000 characters is kept whole when it is the only one left; the preview cap (30,000) still cuts it if it passes that, as today.
- Files ≤ 600 LOC. Tests run in WSL: `go test -race -count=1 -run '<names>' ./internal/agent/tools/ ./cmd/aura/`.
- VM run through the cockpit chat with Claude in Chrome, one question at a time; the paid run is asked for before it starts.

## Review Focus

- The docs MCP (`cmd/aura/docs_mcp.go`) serves the same tool with `cfg.ToolPreviewCap`: it gets the 12,000 cap too. That is intended (its reader is a model too); its tests must stay green.
- A result whose top document alone is 12,000-30,000 characters: kept whole, others omitted, not cut mid-passage.
- `omitted_documents` order: it must stay rank order after more documents move there.
- `document_fields` must not name an omitted document (already pinned; the smaller cap moves more of them).
- A call with `limit` 10 or more: the fit, not the limit, decides what the model sees; the description must not promise otherwise.

## Decisions taken while writing this plan

- The constant lives in `document_search_fit.go`, next to `marshalFitted`, which it parameterises; `document_search.go` picks the cap through one helper `searchFitCap(previewCap int) int`.
- The description's `limit` text gains one clause: the result keeps whole documents up to about 12,000 characters and names the rest in `omitted_documents`. The model set `limit` 8-10 itself in 49 of 60 calls on 2026-12-16 and should know it buys only names past the cap.

## File structure

- Modify: `internal/agent/tools/document_search_fit.go` (constant, `searchFitCap`)
- Modify: `internal/agent/tools/document_search.go` (use `searchFitCap`; `limit` description)
- Test: `internal/agent/tools/document_search_fit_test.go`
- Modify: `prd.md` §11 (dated paragraph after "2026-12-16, a document search fits whole documents under the cap")
- Create: `docs/superpowers/verification/2026-12-19-document-search-lighter-results.md`

---

### Task 1: Fit a search to 12,000 characters, checked live

**Interfaces:**
- Produces: `const documentSearchResultCap = 12000`; `func searchFitCap(previewCap int) int` returning 0 when `previewCap <= 0`, else `min(previewCap, documentSearchResultCap)`.

- [x] **Step 1: PRD paragraph.** In `prd.md` §11, after the 2026-12-16 "fits whole documents under the cap" paragraph, add **2026-12-19, a document search fits 12,000 characters, measured.** It records the spec's measurement: 52 results of 2026-12-18, median 26,088 characters, passage text 75%, passage median 3,600 characters (p90 6,950); qst_0489 at 226k of 400k after ~15 searches; three delegation attempts that did not move the model. Then what changes, and "What this does not establish": answer quality at the smaller size beyond the three questions; non-ERB libraries. Commit it alone: `Record why a document search fits 12,000 characters`.

- [x] **Step 2: Write the failing tests** in `document_search_fit_test.go`:
  - `TestSearchFitCap`: table `{previewCap, want}` = `{0, 0}`, `{-1, 0}`, `{30000, 12000}`, `{12000, 12000}`, `{8000, 8000}`.
  - In `TestDocumentSearchFitsTheCap`, a subtest "a search fits 12,000 characters under a 30,000 preview": `runFitted(t, rankedDocuments(5, 3600), `{"query":"x"}`, 30000)`; assert not truncated, `len(result.Preview)` (body before the footer) ≤ 12,000, kept is a non-empty rank-order prefix starting at `doc_1` and shorter than 5, kept + omitted = `doc_1..doc_5`.
  - Subtest "a top document over 12,000 is kept whole": `rankedDocuments(3, 15000)` under preview 30000; assert not truncated, kept == `[doc_1]`, omitted == `[doc_2 doc_3]`.
  - The existing subtest "a result that fits is untouched" uses `rankedDocuments(3, 500)`: unchanged, still passes.

- [x] **Step 3: Run them, watch them fail**

Run: `go test -race -count=1 -run 'TestSearchFitCap|TestDocumentSearchFitsTheCap' ./internal/agent/tools/`
Expected: FAIL (`searchFitCap` undefined; then, once it compiles, kept 5 documents at 30,000).

- [x] **Step 4: Implement** `documentSearchResultCap` and `searchFitCap` in `document_search_fit.go`; in `DocumentSearch.Execute`, `fitTo := searchFitCap(PreviewCap(ctx))` (the listing still sets 0). Update the comment on `marshalFitted` with the 2026-12-19 measurement in one line. Add the `limit` description clause.

- [x] **Step 5: Run the tool and docs MCP tests**

Run: `go test -race -count=1 -run 'TestSearchFitCap|TestDocumentSearch|TestDocsMCP' ./internal/agent/tools/ ./cmd/aura/`
Expected: PASS.

- [x] **Step 6: Commit** by pathspec from WSL: `Fit a document search to 12,000 characters`, body citing the measurement.

- [x] **Step 7: VM E2E.** Coordinate the VM with the peers first. `bash scripts/lab_vm_deploy.sh aura`; confirm `aura health=healthy image=aura:lab-<sha>`. Ask the operator for the paid run (about $0.50-1 a question). Then in the cockpit chat, a new chat per question, typed in the box: qst_0209, qst_0489, qst_0121 (text in `D:/tmp/vmq/erb3_q.json`). For each, read from the screen and the VM's `aura.conversation_turns`: number of searches, the largest `document_search` result, the context shown in the cockpit footer, the cost, and the answer against the ERB gold (`D:/tmp/vmq/erb_grade_view.txt`).
  Pass: 0209 right (under 250 ms, 50 sessions), 0489 rightly "not found", 0121 right or rightly hedged; every `document_search` body ≤ 12,000 characters; context and cost for 0489 below the 2026-12-18 run (226k, $0.79).

- [x] **Step 8: Verification file** `docs/superpowers/verification/2026-12-19-document-search-lighter-results.md`: build, method, the table per question against 2026-12-18, what it does not prove. Then stop and evaluate with the operator.
