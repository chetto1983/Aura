# Deferred roster in the cached prefix Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The names of the deferred tools are sent once per conversation in `tool_search`'s cached definition, not on every round in the tail.

**Architecture:** `Registry.RenderToolDefs` appends the unfiltered roster to the `tool_search` definition. The prompt tail's `<deferred_tools>` block keeps only the rule. `tool_search`'s `Spec()` stays a constant.

**Tech Stack:** Go 1.27.

**Spec:** `docs/superpowers/specs/2026-12-16-deferred-roster-in-cached-prefix-design.md` (prd.md §4, 2026-12-16).

## Global Constraints

- The roster in `tool_search`'s definition lists every deferred tool, loaded or not, grouped by source, sorted, byte-identical for any loaded set.
- The tail block carries the rule and no tool name; it is present only while the registry holds a deferred tool.
- The tools array stays sorted by name; nothing else in it changes.
- Files ≤ 600 LOC. Tests in WSL with `-run` on the changed tests only.

## Review Focus

- A registry with no `tool_search` registered (tests, the docs MCP): no roster anywhere, no panic.
- A registry with no deferred tool: `tool_search`'s definition is its plain description; no tail block.
- `runner_overhead.go` counts the manifest with `RenderToolDefs(nil)`: it now includes the roster, which is right, since that is what every request carries.
- Concurrency: `RenderToolDefs` holds the registry's read lock; the roster must be built inside that lock without taking it again.

## Decisions taken while writing this plan

- `DeferredRoster(activated)` becomes `deferredRosterLocked()` (unexported, no filter) plus an exported `DeferredRoster()` for the weight measurement in `cmd/aura`.
- `Budget.DeferredTools string` becomes `Budget.DeferredRule bool`; `roundBudget` sets it from `Registry.HasDeferred()`.

---

### Task 1: Roster in tool_search's definition, rule in the tail

**Files:** `internal/agent/tools/manifest.go`, `internal/agent/tools/search.go`, `internal/agent/prompt/builder.go`, `internal/agent/llm_agent_round.go`, `cmd/aura/tool_weight_measure_test.go`; tests `internal/agent/tools/manifest_test.go`, `internal/agent/tools/search_keywords_test.go`, `internal/agent/prompt/budget_deferred_test.go`.

- [ ] **Step 1: Failing tests.**
  - `TestRenderToolDefsCarriesTheRosterInToolSearch`: a registry with `tool_search`, two built-in deferred tools and one `mail__` deferred tool; `RenderToolDefs(nil)` and `RenderToolDefs({one deferred})` give `tool_search` definitions that are byte-equal and contain `- built-in: a, b` and `- mail: mail__x`; no other definition contains the roster.
  - `TestRenderToolDefsWithoutDeferredToolsHasNoRoster`.
  - `TestDeferredRoster` adapted to `DeferredRoster()` (no filter).
  - `TestBudgetDeferredRule`: `Budget{DeferredRule: true}.block()` holds "the call is refused", `select:<name>[,<name>...]`, "one round trip per tool", "tool_search's description", ends with `</deferred_tools>`; `Budget{}` renders nothing.
  - `TestBudgetDeferredToolsTailInject` keeps its messages[0] invariant with `DeferredRule`.
  - The no-match test asserts the reply names "tool_search's description" before find-skills-aura.
- [ ] **Step 2: Run, watch them fail.** `go test -race -count=1 -run 'TestRenderToolDefs|TestDeferredRoster|TestBudgetDeferred|TestNoMatch' ./internal/agent/tools/ ./internal/agent/prompt/`
- [ ] **Step 3: Implement** as the Decisions say; rewrite the comments that explain the 2026-08-03 move so they record the 2026-12-16 one.
- [ ] **Step 4: Run** the step-2 command and `go test -race -count=1 -run 'TestRound|TestBudget|TestPrompt' ./internal/agent/ ./internal/agent/prompt/`. Expected: PASS.
- [ ] **Step 5: Commit** by pathspec from WSL: "Send the deferred-tool roster once, in tool_search's definition".
- [ ] **Step 6: VM E2E** with the rerun of plan 2026-12-16-document-search-result-size Task 2: tail tokens per call and unloaded-call refusals against the baseline.
