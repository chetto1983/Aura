# The CRM pipeline reads each stage by pages, and the export every record: verification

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

# Task 2: the export writes every record

## Tree and stack

The same stack, with this commit's bundle built into the daemon. The agent's turn is a cockpit turn
answered by hand (`.claude/skills/aura-model-in-the-loop`): this session played the model.

## What was measured

300 `[aura-misura]` contacts were created through `POST /api/crm/people`, 10 at a time: 300 × 200
in 118 s, the 429s waited out in the daemon. The cockpit list was searched for `aura-misura`
(300 records, 12 pages) and exported with Playwright.

| Run | What happened | Evidence |
|---|---|---|
| Export while the agent reads | 110 reads first, then the export and the agent's 12 parallel `crm__list-people-tool` calls (25 a page) at once. The export read pages 1-12 in 1.2 s; the agent's 12 calls were `ok` in 0.4-1.2 s and named the 300 contacts | `contatti-2026-12-06.csv`: 301 lines, 300 different names; `aura.tool_invocations` |
| Export with the minute spent | The limiter's window (`cache` row of `throttle:mcp`) waited out, then 130 reads at once. The export's first page waited about 56 s in the daemon, under "Esportazione in corso…" and a "Ferma" button; pages 2-12 followed in 1.2 s | 301 lines, 300 names; every page 200, no `crm_busy` |
| "Ferma" during that wait | The browser aborted page 1 (`ERR_ABORTED`); "Esportazione fermata: nessun file."; no file in the next 70 s, when the daemon's wait had ended | Screenshot; the download listener |
| Cleanup | The 300 contacts deleted through `/api/crm`: 300 × 200; `q=aura-misura` total 0 | The routes |

The first run saw no wait: Relaticle's window is a fixed minute from its first call, and the 110
reads had straddled two windows. The second run started the burst on a fresh window.

The run changed one thing: the first build said "Carico il CRM..." while the first page waited,
which reads as the list loading. It now says "Esportazione in corso…".

Tests: a whole list read page by page with its progress, past the 8 pages it once stopped at, and
stopped between pages; the button's "50 di 60", the file of 61 lines, a stop that hands over no
file, and a failed page named with where it stopped.

## What Task 2 does not prove

- Not the lab VM, and not a reverse proxy that cuts a request the daemon holds for up to 60 s.
- Not tens of thousands of rows: the file is built in the browser's memory.
- Not a real model: the agent's calls were written by hand.
