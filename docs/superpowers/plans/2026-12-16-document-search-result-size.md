# document_search result size Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A default `document_search` shows the model 5 documents, and no text or field that another field of the same result already carries.

**Architecture:** The model's view of a retrieval answer is shaped in the tool layer only. `documentSearchResult` gains a `Documents` field of a compact view type, which shadows the embedded `documents.RetrievalResponse.Documents` (encoding/json picks the shallower field), so every other top-level field and its order stay as they are. The listing path keeps its default of 8.

**Tech Stack:** Go 1.27, encoding/json.

**Spec:** `docs/superpowers/specs/2026-12-16-document-search-result-size-design.md` (prd.md §11, 2026-12-16).

## Global Constraints

- Default for a ranked search: 5 documents. Default for a listing (no query): 8. Maximum: 50 for both.
- A document with at least one passage carries no `card`; a document with none keeps it.
- A passage and a neighbour keep `ordinal`, `text`, `citation_token`, `locator.heading_path`; a passage also keeps `evidence`, `context_before`, `context_after`. Dropped: `passage_id`, `citation_locator`, `locator.char_start`, `locator.char_end`, `original_sha256`, `normalized_text_sha256`.
- `documents.RetrievalResponse`, the HTTP document API, `aura docs search` and the ingest are unchanged.
- Files ≤ 600 LOC. Tests run in WSL: `go test -race -count=1 -run '<names>' ./internal/agent/tools/`.

## Review Focus

- A degraded or `requires_open` document with no passages must keep its card: it is the only content the model gets.
- `heading_path` empty: the `locator` object should not appear as `{}` noise.
- The shadowing field must replace, not duplicate, `documents` in the JSON (one key).
- The listing path must still default to 8 and still show its rows with `requires_open`.
- `cmd/aura/docs_mcp.go` serves the same handler: its tests must stay green.

## Decisions taken while writing this plan

- The view types live in a new `internal/agent/tools/document_search_view.go`, keeping `document_search.go` (242 LOC) small.
- `effectiveDocumentLimit(limit, fallback int) int` takes the default, so the clamp stays one function for both paths.

---

### Task 1: The compact view and the default of 5

**Files:**
- Create: `internal/agent/tools/document_search_view.go`
- Modify: `internal/agent/tools/document_search.go` (result type, limit, description, schema text)
- Modify: `internal/agent/tools/document_search_list.go:37`
- Test: `internal/agent/tools/document_search_test.go`

**Interfaces:**
- Produces: `func searchView(docs []documents.RetrievalDocument) []searchDocument`; `func effectiveDocumentLimit(limit, fallback int) int`; constants `defaultSearchDocuments = 5`, `defaultListedDocuments = 8`.

- [x] **Step 1: Write the failing tests** in `document_search_test.go`:
  - `TestDocumentSearchLimit`: the case `{0, 8}` becomes `{0, 5}`; `TestDocumentSearchReturnsProvenanceBearingPassages` expects `library.request.Limit == 5`.
  - `TestDocumentSearchShowsEachFactOnce`: a fake answer with two documents. One has `Card: "Intro"` and one passage with every field set (`PassageID`, `CitationLocator`, `Locator{HeadingPath: ["Scope"], CharStart: 0, CharEnd: 40}`, both hashes, `Evidence`) and one `ContextAfter` neighbour with every field set. The other has `Card: "Only card"`, `RequiresOpen: true` and no passages. Decode the result into `map[string]any` and assert: exactly one `documents` key; first document has no `card`; its passage has no `passage_id`, `citation_locator`, `original_sha256`, `normalized_text_sha256`, and its `locator` is `{"heading_path":["Scope"]}`; it keeps `ordinal`, `text`, `citation_token`, `evidence`; the neighbour has `ordinal`, `text`, `citation_token`, `locator.heading_path` and none of the dropped keys; the second document keeps `card` = "Only card" and `requires_open` = true; both keep `original_sha256` at document level.
  - `TestDocumentSearchOmitsEmptyLocator`: a passage with no heading path has no `locator` key.
  - The listing test keeps asserting the listing's limit; add one assertion there that a listing without `limit` asks for 8.

- [x] **Step 2: Run them, watch them fail**

Run: `go test -race -count=1 -run 'TestDocumentSearch|TestDocumentList' ./internal/agent/tools/`
Expected: FAIL (limit 8 ≠ 5; `card`, `passage_id` present).

- [x] **Step 3: Implement** `document_search_view.go`: `searchDocument` (the document fields with `Card` omitempty and `Passages []searchPassage`), `searchPassage` (`Ordinal`, `Text`, `CitationToken`, `Locator *searchLocator` omitempty, `Evidence`, `ContextBefore/After []searchNeighbour` omitempty), `searchNeighbour`, `searchLocator{HeadingPath []string}`. `searchView` drops the card when `len(Passages) > 0`. In `documentSearchResult` add `Documents []searchDocument \`json:"documents"\`` after the embedded response, filled by `searchView(response.Documents)`. Defaults: search `defaultSearchDocuments`, listing `defaultListedDocuments`. Schema `limit` text: "Maximum documents to return. Default 5 for a search, 8 for a listing." Description sentence: "each passage carries a citation_token (which holds the source hash and the character span) and a locator holding the document's OWN heading_path".

- [x] **Step 4: Run the tests, then the docs MCP tests**

Run: `go test -race -count=1 -run 'TestDocumentSearch|TestDocumentList' ./internal/agent/tools/` and `go test -race -count=1 -run 'TestDocsMCP|TestDocsSearch' ./cmd/aura/`
Expected: PASS.

- [x] **Step 5: Commit** by pathspec from WSL with the lefthook recipe: "Show the model five documents and each fact once".

- [x] **Step 6: VM E2E.** Push; the operator applies the update. On the VM, one question to the agent that runs a `document_search`; read the stored tool result: no `card` on documents with passages, no dropped keys, 5 documents.

### Task 2: The measured rerun

- [ ] Regrade the 2026-12-16 answers fact by fact on the full text (`D:/tmp/vmq/erb_final.json`).
- [ ] Rerun the 38 ERB and 18 Italian questions with `D:/tmp/vmq/ask.py` (about $5-7, approved 2026-12-16); grade them the same way.
- [ ] Compare: no question right before and wrong after; median `document_search` result under 30,000 characters; input tokens a question.
- [ ] Write `docs/superpowers/verification/2026-12-16-document-search-result-size.md` with what it measured and what it does not prove; record the numbers in prd.md §11.

### Task 3: Fit to the cap, a name or a list, titles in batches

Spec: "Follow-up after the first rerun" in the spec above.

**Files:** `internal/agent/tools/document_search.go`, `document_search_fit.go` (new) and its
test; `document_search_fields.go` and its test; `internal/arcadedb/document_cards.go` and
`document_lookup_test.go`; `result.go` (`PreviewCap(ctx) int`).

- [x] **Step 1: Failing tests.** `TestDocumentSearchFitsTheCap`: under a small cap, a search
  keeps the top documents whole, lists the rest in `omitted_documents` (id, title, score, in
  rank order) and drops their `document_fields`; a result that fits is untouched; one document
  over the cap stays; a listing is never fitted. `TestDocumentSearchTakesANameAsAList`:
  `"counterparty":"Bank"` resolves like `["Bank"]`. `TestDocumentNamesAsksInBatches`
  (replaces "more filters than the configured ceiling"): 4 ids under a ceiling of 3 make two
  statements and return all four names.
- [x] **Step 2: Watch them fail.**
- [x] **Step 3: Implement**, then the description sentence on `omitted_documents`.
- [x] **Step 4: Run** `TestDocumentSearch|TestDocumentNames|TestDocs` and `go vet`.
- [x] **Step 5: Commit** "Fit a document search to the cap and look titles up in batches".
- [ ] **Step 6: VM E2E**: push, the operator applies the update, resume the rerun.
