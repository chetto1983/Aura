# The CRM pipeline and export past 200 records. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the pipeline shows every deal of every stage, however many, and the export writes every
record, with progress and a stop. The board stays SVAR's free edition.

**Architecture:**
- **The board (Task 1).** Each stage is read on its own: `/api/crm/opportunities` filtered by the
  stage's option id, 25 per page, plus `$is_empty` for the deals without one. Each (stage, page)
  is one TanStack query, so a move's `invalidateQueries(['crm'])` refetches every loaded page and
  no page drifts. The pages are flattened, deduplicated by id, into one memoized `cards` array,
  which SVAR diffs. Each column carries `hasMore`, `loading` and `failed`; the `cardListEnd` slot
  holds a sentinel that asks for the next page as the column's end comes into view (LibreChat's
  `ScrollSentinel`), and a retry after a failed page. Count and amount go in the column's label,
  from Relaticle's totals, so an empty column says 0. `filters` stable. No virtualization
  (decision 5).
- **The export (Task 2).** The same paging in the browser, with no page cap: "n di N" from the
  first page's `total`, a stop, and the file at the end. A 429 waits in the daemon
  (`internal/mcp/busy_retry.go`).
- **Touch (Task 3).** A run on the operator's phone first; Hermes's 8 px start and
  `pointercancel` only if the run shows SVAR's own handling fails.

**Tech Stack:** React 19, TanStack Query 5 (`useQueries`), `@svar-ui/react-kanban` 2.7.0 (MIT),
Relaticle 3.14.1 behind `/api/crm`.

**Spec:** [docs/superpowers/specs/2026-12-06-crm-pipeline-paging-design.md](../specs/2026-12-06-crm-pipeline-paging-design.md),
option 2, taken by the operator on 2026-12-06.

**Prerequisite:** PR #348 (the 429 wait).

## Global Constraints

- Every task ends in something the running cockpit does, checked live on the local stack, and
  the work stops for the operator's evaluation after each.
- No daemon change: the routes already take `filter`, `page` and `sort`.
- Test data is `[aura-misura]`, made through `/api/crm` or the agent, and deleted afterwards.

## Decisions taken while writing this plan

1. **A sentinel, not a button** (LibreChat): the next page comes as the column scrolls to its
   end. A failed page stops the sentinel and shows "Riprova".
2. **One query per (stage, page)**, not `useInfiniteQuery`: the stages are known only at run
   time, and TanStack has no `useInfiniteQueries`. `useQueries` over the loaded pages gives the
   same cache, and a refetch of every loaded page after a move.
3. **Filter by option id.** Measured: Relaticle takes the id as well as the label, and the id does
   not change with the language.
4. **The count in the label, not in a summary**: SVAR computes no summary for a column without
   cards (`kanban-store` `calculateSummaries`).
5. **No `virtualizeCards`** (found by Task 1's run, 2026-12-06): at a column's end the virtualized
   list looped, 11 and 17 cards on alternate frames, and lost its scroll, because a deal card's
   height varies. Paged, a column holds only what was scrolled to.

## File structure

- `web/src/crm/useStageDeals.ts` (new): `stageFilter`, the pages loaded per stage, their
  queries, the cards, each column's state, `loadMore` and `retry`, and the paging context.
- `web/src/crm/CRMPipelineEnd.tsx` (new): the `cardListEnd` slot, sentinel and retry.
- `web/src/crm/crmModel.ts`: `stageColumns` writes count and amount into the label and carries
  the column's paging state.
- `web/src/crm/CRMPipeline.tsx`, `web/src/crm/CRMWorkspace.tsx`: the board reads by stage.
- `web/src/crm/crmApi.ts` (`fetchAllRecords`, no cap, a signal and the progress),
  `web/src/crm/CRMExportButton.tsx` ("n di N", "Ferma"): Task 2.
- `web/src/test/crmServer.tsx`: the stub answers a stage filter.

## Task 1: the board reads each stage by pages

- [x] Tests first: the stub answers a stage filter and pages; the pipeline asks one page per stage
  and one for no stage, shows a column's count in its label (0 for an empty one), loads a
  column's next page when its end is reached, retries a failed page; a deal two pages hold is
  kept once. The refetch after a move is checked live (jsdom cannot drag).
- [x] `stageFilter`, `useStageDeals`, `CRMPipelineEnd`, the label, a stable `filters`; the "first
  200 deals" notice goes.
- [x] E2E on the local stack: 60 `[aura-misura]` deals in one stage, made through
  `/api/crm/opportunities`. The column shows 25, then 50, then 60 as it scrolls; one deal moved
  to another stage leaves no duplicate and no gap; an empty stage says 0. Screenshots. Cleanup.
  ([verification](../verification/2026-12-06-crm-pipeline-paging.md))
- [x] Verification file, commit, push; stop for the operator.

## Task 2: the export writes every record

- [x] Tests first: the export pages until the last, reports "n di N", stops on demand without a
  file, and names a failed page.
- [x] No page cap for the export; progress and stop in `CRMExportButton`.
- [x] E2E: 300 `[aura-misura]` contacts exported while the agent reads the CRM, every row in the
  file, no `crm_busy`. Cleanup. ([verification](../verification/2026-12-06-crm-pipeline-paging.md))
- [x] Verification file, commit, push; stop for the operator.

## Task 3: touch on a phone

- [ ] The operator drags a deal on a real phone: a swipe on a card, a tap, a drag across columns.
- [ ] Only if it fails: Hermes's 8 px start and `pointercancel`, proposed to the operator first.
