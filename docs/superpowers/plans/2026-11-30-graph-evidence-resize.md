# Graph Evidence Pane Resize Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let operators resize the Graph Explorer's lower selected-path pane on desktop.

**Architecture:** Generalize the existing CSS-grid resize hook and focusable separator to understand horizontal and vertical axes. GraphExplorer consumes its vertical form for a dedicated row between the canvas and evidence pane; mobile keeps its existing flow.

**Tech Stack:** React 19, TypeScript, Tailwind CSS, Vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-11-30-graph-evidence-resize-design.md`

## Global Constraints

- Preserve the existing sidebar resize behavior and localStorage keys.
- The evidence resize control is desktop-only, keyboard accessible, localized, and bounded to 144–480px.
- Do not alter the mobile Graph Explorer layout.

## Review Focus

- A vertical drag measures from the workspace bottom, so dragging upward increases the lower pane.
- ArrowUp increases and ArrowDown decreases the lower pane; Home and End still select the bounds.
- The persisted evidence height cannot violate the min/max bounds on a later visit.
- The splitter does not appear in the mobile layout.
- The canvas retains a nonzero flexible desktop row beside the lower pane.

---

### Task 1: Reusable axis-aware graph pane resize

**Files:**
- Modify: `web/src/components/useColumnResize.ts`
- Modify: `web/src/components/ColumnResizeHandle.tsx`
- Modify: `web/src/components/__tests__/useColumnResize.test.tsx`
- Modify: `web/src/graph/GraphExplorer.tsx`
- Modify: `web/src/graph/__tests__/GraphExplorer.test.tsx`
- Modify: `web/src/i18n/resources.graph.ts`
- Modify: `web/e2e/graph.spec.ts`
- Modify: `web/src/styles/responsive-containers.css` (hide the new splitter in the narrow container regime)
- Modify: `web/src/components/SectionRail.tsx`, `web/src/governance/BoardLayout.tsx` (rename `width`/`defaultWidth` to `size`/`defaultSize`: the hook now sizes heights too)

**Interfaces:**
- Consumes: `originRef`, persisted size bounds, and an axis for the shared resize control.
- Produces: a focusable separator and a persisted desktop row size for GraphExplorer.

- [x] **Step 1: Write the failing graph layout test**

Assert that the populated GraphExplorer renders a localized selected-path separator, a 240px evidence CSS variable, and a dedicated desktop grid row for it.

- [ ] **Step 2: Run the focused test to verify it fails**

Run: `npm run test -- src/graph/__tests__/GraphExplorer.test.tsx`

Expected: FAIL because the selected-path separator and evidence-height grid track do not exist.

- [x] **Step 3: Generalize the resize hook and separator, then mount the vertical evidence splitter**

Keep horizontal callers unchanged. The vertical form measures from the originating grid's bottom and makes upward input increase the selected-path pane height.

- [x] **Step 4: Add vertical drag/keyboard and desktop browser coverage**

Assert the vertical interaction's bounds/persistence and drag the live evidence splitter upward on desktop; assert it is absent on the narrow layout.

- [x] **Step 5: Run focused validation**

Run: `npm run typecheck && npm run test -- src/components/__tests__/useColumnResize.test.tsx src/graph/__tests__/GraphExplorer.test.tsx && npm run test:e2e -- e2e/graph.spec.ts`

Expected: PASS.

- [x] **Step 6: Commit**

```bash
git add docs/superpowers/specs/2026-11-30-graph-evidence-resize-design.md docs/superpowers/plans/2026-11-30-graph-evidence-resize.md web/src/components/useColumnResize.ts web/src/components/ColumnResizeHandle.tsx web/src/components/__tests__/useColumnResize.test.tsx web/src/graph/GraphExplorer.tsx web/src/graph/__tests__/GraphExplorer.test.tsx web/src/i18n/resources.graph.ts web/e2e/graph.spec.ts
git commit -m "feat: resize graph evidence pane"
```

**Execution notes (2026-11-30).** Steps 1 and 3–4 were written by a session that stopped before
committing; a second session finished the task. Step 2 (RED) was not observed by the second
session, so it stays unticked. Step 5 ran as: `tsc --noEmit` clean; vitest on the hook, graph,
governance and rail suites 838/838; oxlint and prettier clean on the touched files. The
`graph.spec.ts` E2E needs `aura serve` with Authula and runs in CI's web-e2e job. A
Vite + mocked-API run in real Chromium at 1440×900 measured the splitter: default 240px, a 90px
upward drag gave 331px (stored), ArrowDown −16, End 480, Home 144, Shift+ArrowUp +48. With the
container forced to 600px, both resizers computed `display: none`. That run found the gap the
unit tests missed: the container query hid only the filters resizer.
