# Chat side panel, plan 3: pins on the artifact — live verification

Plan: `docs/superpowers/plans/2026-12-17-chat-side-panel-pins.md`. Spec: `docs/superpowers/specs/2026-12-16-chat-side-panel-design.md` (Pins).

## Task 1: Pins in the panel (2026-12-18)

**Build under test.** `aura:lab-12baef690`, put on the lab VM with `scripts/lab_vm_deploy.sh aura` and no push. It carries 289ca4a67 and 13f89987d.

**Driver.** The operator's Chrome through Claude in Chrome, at 1568 px.

**The artifact.** In conversation 01a28826-1989-7448-9602-b3f64e852cc0, the agent built `magazzino-dashboard.html` with web-artifacts-builder: v1, asset f87a3e94. It then changed the title to "Magazzino Nord" and re-sent the file to the same box path: v2, asset 7c3fb450.

| Scenario | Result |
|---|---|
| v2 (the newest) opened from the list shows "Commenta". Its panel frame loads `/api/assets/7c3fb450…/render?annotate=1` | PASS |
| With "Commenta" pressed (`aria-pressed=true`), a click on the title gives pin ① with target `h1 "Magazzino Nord"` and a numbered marker on the element. A click on the stock chart gives pin ② | PASS |
| After scrolling the frame down to the movements table, a click on a row gives pin ③ ("SKU-1042 Cuscinetto 6204-2RS"). A drag over the returns chart gives pin ④, "Area 272×76", with its rectangle drawn | PASS |
| Notes typed in the cockpit for ① and ③ stay in place. Removing ② keeps ①, ③ and ④ with their numbers and notes | PASS |
| After a pick (focus inside the frame), Escape ends comment mode: `aria-pressed=false` | PASS |
| With comment mode off, the artifact's own "Uscita" filter works: the table shows 34 rows, and the markers stay | PASS |
| Stepping back to v1 shows no "Commenta", and the panel frame loads `/render` with no `annotate` | PASS |
| The chat cards' inline frames of v1 and v2 load `/render` with no `annotate` | PASS |
| The picker's inline script ran under the sealed CSP: picks, markers and Escape all worked | PASS |

**Found live, for the next tasks.**
- **Pins lost on a step.** Stepping to v1 discarded the four unsent pins and their notes without asking. Task 3 adds the hold.
- **The frame shrinks as pins are added.** The pin list grows with each pin and squeezes the frame; with five pins the frame is about 300 px tall. Task 2 touches `PinList`: cap the list's height and scroll it.
- **A stale hover outline.** After a wheel scroll in comment mode, the hover outline stays at its old place until the mouse moves.
- **Labels and selectors.**
  - A pin on a table row shows only its text, with no tag, unlike `h1 "…"`.
  - A pin on a chart picks the deepest `polygon`, and its selector carries escaped Tailwind classes. Task 2's measurement shows whether the agent still finds it.

**Not shown live.**
- Dragging the scrollbar in comment mode.
- The 390 px drawer.
- A CSP violation report. Chrome does not list its own CSP messages to the extension; the evidence is that the picker worked.
