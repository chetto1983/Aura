# The CRM pipeline past SVAR's free edition: design

Date: 2026-12-06. Status: **option 2 taken by the operator, 2026-12-06.** Spec of the cockpit's CRM
view: [2026-12-05-crm-cockpit-view-design.md](2026-12-05-crm-cockpit-view-design.md).

## The limits, as they stand

The pipeline (`web/src/crm/CRMPipeline.tsx`) and the CSV export read every record up front,
25 per page, at most `READ_ALL_MAX_PAGES = 8` pages (`crmApi.ts`). Past 200 deals the board shows
part of them, and the export says it is partial. In detail:

| Limit | Cause | Checked |
|---|---|---|
| 200 deals on the board | SVAR's dynamic loading (`request-data`) is PRO. The free edition never emits it | `@svar-ui/react-kanban` 2.7.0, MIT: `request-data` appears only in a comment (`dist/index.es.js:939`) and in the store's types. The readme lists "Dynamic data loading" under PRO |
| No "load more" per column | Same | Same |
| An empty column shows no count | `calculateSummaries` returns nothing for a column without cards (`kanban-store/dist/index.mjs:473`) | Read in the code |
| Touch drag on a phone | Pointer events only, `touch-action:none` on a card, no long-press delay, no `pointercancel` handler | A synthetic CDP touch drag moved a card (subagent, headless). No real phone |
| Export capped at 200 rows | Aura's own `READ_ALL_MAX_PAGES`, set while a 429 read as 502 | The 429 now waits (`internal/mcp/busy_retry.go`, 2026-12-06) |

## What the free edition does offer (checked in the installed code)

- **`cardListStart` / `cardListEnd` slots**, rendered in every column, an empty one included.
  A column's own fields (`hasMore`, `total`) reach the slot as `props.column`.
- **A new `cards` array is diffed, not rebuilt.** lib-state's `DataRouter` replaces only the
  keys whose reference changed. Measured by the subagent, 200 cards, column scrolled 500 px:
  after 25 cards were appended, the scroll, the DOM nodes and the selection were kept, and a drag
  in progress still dropped.
- **Virtualization**: `render.virtualizeCards`, `estimatedCardHeight`, `cardOverscan`. Measured
  (headless, trivial card): first render at 1,000 cards 95-152 ms off, 23-61 ms on; at 3,000
  cards 301-435 ms off, 24-32 ms on.
- **A trap:** `filters` defaults to `new Map()` on every render (`index.es.js`), so each parent
  render (the pipeline's `useNow` minute tick) re-projects every card. A stable `filters` stops it.

## What Relaticle's list filter takes (measured on the local stack, 2026-12-06)

Through `/api/crm/opportunities?filter=…`:

| Filter | Answer |
|---|---|
| `{custom_fields: {stage: {$eq: "Prospezione"}}}` (the label) | 200, 1 deal |
| `{custom_fields: {stage: {$eq: "01m935av844z5rcsdpqccgpw84"}}}` (the option id) | 200, the same deal |
| `{custom_fields: {stage: {$in: ["Prospezione", "Chiusa vinta"]}}}` | 200, 2 deals |
| `{custom_fields: {stage: {$eq: null}}}` | 422: "use `$is_empty` for records without a value" |
| `{custom_fields: {stage: {$is_empty: true}}}` | 200 (0 here: every seeded deal has a stage) |
| `{created_at: {$lt: "…"}}` with `sort=-created_at` | 200 |

The option id works, and it does not change with the language. The `crm-aura` skill says to
filter by label; that stays true, and the pipeline uses the id.

## Options

1. **Status quo.** 200 deals, said on screen. Enough for a small team, wrong past that.
2. **One paged query per stage, on the free edition (recommended).** Each (stage, page) is one
   TanStack query, keyed `['crm', 'opportunities', 'stage', <option id>, <page>]`, read with
   `filter={custom_fields:{stage:{$eq:<option id>}}}`, 25 per page; the deals without a stage
   are the same with `$is_empty` and the key `NO_STAGE`. (The plan took `useQueries` over the
   loaded pages instead of `useInfiniteQuery`: decision 2.) The pages are flattened into one
   memoized `cards` array. Each column carries `hasMore` and its total, and `cardListEnd` loads
   the next page as the column's end comes into view (LibreChat's sentinel, below).
   The count and the amount go in the column's label, from `fetchPipelineTotals`, so an empty
   column shows "0". Those totals are Relaticle's aggregate, grouped by the stage's label, and it
   names the deals without a stage `Unspecified`: a stage an administrator names `Unspecified`
   would share its header total with them. The cards are read by id and are not affected.
   `filters` is stable. `virtualizeCards` stays off: measured on 2026-12-06 (plan Task 1), a
   virtualized column looped at its end and lost its scroll, because a deal card's height varies.
   - Cost at open: 10 stages + "no stage" + totals = 12 calls, against up to 9 today. Well
     under 120 a minute, and a 429 now waits.
   - Page drift: a deal moved out of a stage shifts that stage's offsets, and the next page would
     skip one. After a move, both stages refetch their loaded pages, because every stage key
     starts with `'crm'` and the code already invalidates `['crm']`; cards are deduplicated by id.
   - The `key={refusals}` remount of the board stays: after a refused move it puts the card back
     where SVAR's own state had moved it. It does not touch the loaded pages, which live in the
     pipeline's state and the shared QueryClient; the refetch above keeps them current.
3. **SVAR PRO.** `request-data` and export built in. A commercial licence, for two features
   option 2 covers with the free slots.
4. **Another board.** None found that beats option 2: react-kanban-kit has a per-column
   `loadMore` but is 0.0.2-beta with an unconfirmed licence; react-trello (MIT) has no lazy
   loading; Syncfusion is commercial. Search only, nothing run.

**The export** needs no board: it pages in the browser as the import does, with progress
("n di N", N from the totals), a stop, and no 200-row cap. With the 429 wait, 1,000 deals are 40
calls, inside one minute's limit; 10,000 are 400 calls, about 4 minutes, paced by Relaticle's
own `Retry-After`. The agent shares the same 120 calls a minute while an export runs.

**Touch** is not a code change yet: it needs a run on a real phone first. If a swipe on a card
starts a drag instead of scrolling, the fix is a long-press start, which SVAR does not offer; it
would be a small wrapper on `pointerdown`, and that would come back to the operator first.

## Plan, if option 2 is taken (one plan, 3 tasks, each checked live)

1. The board loads by stage, each column loading its next page as its end comes into view, and
   the count in the label; `filters` stable. E2E: 60 `[aura-misura]` deals in one stage, load 3 pages, move one, no
   duplicate or gap, cleanup.
2. The export without a cap: progress and stop. E2E: export of 300 `[aura-misura]` contacts while
   the agent reads the CRM, no `crm_busy`.
3. Touch on a real phone (the operator's device), then the decision above.

## Ecosystem and LibreChat / Hermes

The board search is in Option 4 (the subagent's, sources: svar.dev, the react-kanban-kit
README, react-trello, Syncfusion's docs).

LibreChat at `7b580c4` and Hermes at `55f5ea18`, shallow clones read 2026-12-06:
- **LibreChat pages every long list with `useInfiniteQuery` and a cursor**
  (`client/src/data-provider/Files/queries.ts`, `getNextPageParam: page.nextCursor`), and asks for
  the next page when the list's end comes into reach, not behind a button
  (`client/src/components/ui/ScrollSentinel.tsx`: an IntersectionObserver against the viewport,
  `rootMargin: 400px`, stopped after a failed page until the caller retries). **Taken:** the
  sentinel in each column's `cardListEnd`, with a retry after a failed page. Relaticle pages by
  number, not by cursor, hence the refetch after a move.
- **Hermes's board loads whole** (`plugins/kanban/dashboard/plugin_api.py` `get_board`, every
  task grouped by status, kept fresh by a WebSocket event cursor): nothing to take for paging.
  Its touch drag is its own (`dashboard/dist/index.js` `attachTouchDrag`): a drag starts only
  past 8 px, so a tap stays a click, and `pointercancel` ends it. **Taken for Task 3**, if the
  phone shows SVAR's 4 px start and missing `pointercancel` misbehave.

## What this does not prove

- Not a real phone, and not the lab VM.
- The timings are a trivial card in headless Chromium; Aura's deal card costs more per card.
- The diffing and drag measurements are the subagent's, on a test page, not on Aura's pipeline.
- Relaticle's filters were measured on 9 seeded deals, not at volume.
