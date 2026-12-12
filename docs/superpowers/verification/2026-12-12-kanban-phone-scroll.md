# The board and the CRM pipeline scroll on a phone: verification

Commits `7d8422f7e` (the stacked layout) and `c7a0e9126` (the empty states). No plan: a defect the
operator reported, "the Kanban cannot be scrolled on a phone".

## Tree and stack

- The lab VM, updated by its own updater after the operator's consent, at three revisions:
  `e39c055c0` (before the fix), `843b056fb` (the stacked layout), `9ed499cf0` (with the empty states).
- The operator's account on the VM's HTTPS cockpit, driven by Playwright: headless Chromium as a
  Pixel 5, Italian, real touch events through CDP (`Input.dispatchTouchEvent`), 12 moves over 220 px.
- Each board run created its own `[aura-misura]` cards. The CRM run created 30 `[aura-misura]`
  deals. Any write to another card or deal was aborted in the browser; none was attempted.

## What was measured

| Step | `e39c055c0` | `9ed499cf0` |
|---|---|---|
| Swipe up on a card | The card is dragged; `PUT /api/board/cards/{id}/move` sent | The board scrolls 1698 → 1961; no drag, no write |
| Swipe down on a card | Dragged; `PUT …/move` sent | Scrolls 1838 → 1575; no drag, no write |
| "Sposta in: …" in the card's menu | Not there | `PUT …/move`; the server holds the card in `doing` |
| "Nuova scheda" in the header | Not there | `POST /api/board/cards`; the editor opens |
| Swipe up on a deal | Not tried: a drag would have written to the CRM | The pipeline scrolls 0 → 263; no drag, no write |
| 14 more swipes on the pipeline | Not tried | 25 → 30 deals: the second page is read; no write |
| A tap on a deal | Not tried | Its panel opens |
| A CRM without deals | Not tried | "Ancora nessun record." |

Cleanup, read back from the server: 0 test cards and 0 test deals left. No approval card was raised.

## Found by the run: nothing to show was a blank panel

At `843b056fb` the pipeline was an empty grey panel. The VM's CRM has no deals, and SVAR's stack
layout leaves out every column without cards. The tests had always used data. `c7a0e9126` says so
instead, on the pipeline and on the board, where a filter that matches nothing gives its own line.

A phone still leaves out a single empty column among full ones ("Fatto" until it holds a card). The
operator was told why and accepted it.

## What this does not prove

- Not a real phone, and not iPhone or Safari: Chromium emulation only.
- Not a screen above 767 px. A tablet, or a large phone held sideways, keeps the columns side by
  side, where a swipe on a card still drags it.
- Not the board's own two lines on the VM (no cards, no match for the filter): unit tests only.
- Not the Playwright specs changed with the fix (`web/e2e/board*.spec.ts`): this run used its own
  driver.
- The driver's check that the stored order did not change passed at `e39c055c0` too, where the
  moves were sent, so it proves nothing. The evidence is the requests.
