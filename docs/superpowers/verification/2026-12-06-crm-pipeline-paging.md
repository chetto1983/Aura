# The CRM pipeline reads each stage by pages: verification (Task 1)

Plan: [docs/superpowers/plans/2026-12-06-crm-pipeline-paging.md](../plans/2026-12-06-crm-pipeline-paging.md).

## Tree and stack

- The working tree of this commit, its web bundle built into the daemon.
- A cloud container: Postgres 18.7 (`aura_e2e`, `aura_crm`), Garage, Relaticle 3.14.1 with Aura's
  overlay (`aura-crm:green`), the seeded workspace (9 deals, one per stage but one).
- The operator's cockpit session, driven by Playwright (Chromium, 1440×900). No model: the
  board is the person's own surface.

## What was measured

60 `[aura-misura]` deals were created in "Prospezione" through `POST /api/crm/opportunities`
(all 200); with the seeded one, Relaticle counted 61.

| Step | What happened | Evidence |
|---|---|---|
| The board opens | One read per stage by its option id, and one for `$is_empty`: 11 reads, page 1 each | The requests |
| The headers | "Prospezione · 61 trattative · 118.000"; "Analisi della percezione · 0 trattative · 0", the stage without deals | The DOM |
| The column scrolls | Page 2 at 11.0 s and page 3 at 12.3 s, each as the column's end came into view; 61 cards, 61 different | The requests; the card names collected while scrolling |
| A deal is dragged to "Qualificazione" | `PATCH` with `{"custom_fields":{"stage":"…76a"}}` alone, 200; the loaded pages read again | The request body; the requests |
| After the move | "Prospezione · 60", "Qualificazione · 2"; the 60 `[aura-misura]` deals across the two columns, 60 different, the moved one in "Qualificazione" only | The DOM, collected by scrolling |
| Pages are stable | Pages 1-3 of the stage read 4 times: the same 60 ids in the same order. Relaticle sorts by `-created_at`, then `id` (`app/Queries/Concerns/ListsEntity.php:60,76`), so deals created in the same second do not drift | The ids |
| Cleanup | The 60 deals deleted through `/api/crm`: `q=aura-misura` total 0; the stage totals back to the seed | The routes |

## Found by the run: SVAR's virtualized column loops at its end

The first build had `virtualizeCards` on, with `estimatedCardHeight: 96`. Scrolled to its end, the
column drew 11 and 17 cards on alternate animation frames, its height swinging between 5,042 and
6,181 px, and the browser threw its `scrollTop` back to 0. A deal card is 87 px with nothing
under its name and taller with a company, a contact or a date, so no estimate holds. The board now
draws every loaded card: a column holds only the pages scrolled to, and the subagent's measure
gives 95-152 ms for 1,000 cards drawn whole. With it off, the same run loaded pages 2 and 3 only
when scrolled to, and kept its place.

Tests: one read per stage by its option id and one for none; the next page as the end is reached,
and none after the last; a failed page offered again and read; a CRM that answers no stage said
missing; a deal two pages hold kept once, as its latest version; a stage's state off its pages.

## What this does not prove

- Not the lab VM, and not a phone (Task 3).
- Not two people moving deals at the same time: each sees the other's move at the next refetch.
- Not a column of several hundred deals scrolled to its end: drawn whole, its cost was measured on
  a test page, not on Aura's card.
- The export is still capped at 200 rows (Task 2).
