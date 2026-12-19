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

## Task 2: "Invia all'agente" and the agent fixes what was pinned (2026-12-18)

**Build under test.** `aura:lab-ccec8ecc8`, put on the lab VM with `scripts/lab_vm_deploy.sh aura` and no push. It carries ccec8ecc8.

**Driver.** The operator's Chrome through Claude in Chrome, at 1568 px, in the same conversation and on the same dashboard as Task 1, starting from v2 (asset 7c3fb450).

**How each round was scored.** Each round has three checks:
- a new version appears in the panel;
- the pinned element changed as asked;
- nothing else changed.

The second and third checks come from the render documents of the version before and the version after, each opened in its own tab. A script takes a fingerprint of every element that has its own text, and of every `svg`, `canvas` and `table`: tag, text, font size, color, width and height. It then lists the entries found in only one of the two versions. The pin's selector is also run against the new version.

**Round 1's packed text**, read from the composer before sending:

```
Pinned comments on magazzino-dashboard.html, version 2 of 2.
Delivered file: /workspace/artifacts/magazzino-dashboard.html. Change its source, rebuild, and send_file the same path.

Comment 1
Target: <h1> "Magazzino Nord"
Selector: div.min-h-screen.bg-\[\#efece4\]>header.border-b-4.border-\[\#1c1b19\]>div.max-w-6xl.mx-auto>div>h1.text-3xl.sm\:text-4xl
Note: [aura-misura] rendilo più piccolo, circa metà dell'altezza attuale
```

| Round | Pin and note | Versions | New version | Pinned element changed | Nothing else changed | Score |
|---|---|---|---|---|---|---|
| 1 | `<h1> "Magazzino Nord"`: "rendilo più piccolo, circa metà dell'altezza attuale" | v2 (7c3fb450) → v3 (7c6ba05a) | yes | font 36 → 18 px, block 40 → 28 px tall | 453 of 455 entries identical. The other one is the subtitle `p` above it: its width went 361 → 226 because it shares the title's box. Its font and color are unchanged | PASS |
| 2 | `<span> "12.934"`: "coloralo in verde" | v3 → v4 (abf3c802) | yes | color rgb(28,27,25) → rgb(4,120,87), size unchanged | 454 of 455 entries identical. The selector resolves to the green span in v4 | PASS |
| 3 | `<svg>` of the returns chart: "aggiungi una legenda sotto questo grafico" | v4 → v5 (56d2ee93) | yes | two legend `li` ("Resi di oggi", "Resi dei giorni precedenti") added inside the returns card, at top 266 px, under the svg's bottom edge at 262 px | All 455 entries of v4 are still in v5. No other card has a legend. The selector still resolves | PASS |

**Score: 3/3.**

**Also checked.**
- Each "Invia all'agente" left 0 pins in the list and `aria-pressed=false` on "Commenta".
- Round 3's pin was a click on the chart's empty space. The picker took the `svg` itself, not a bar.

**Found live.**
- **The bubble formats the message.** The sent message's bubble renders the packed text as markdown: `<h1>` and `<svg>` disappear from the Target line, and the selector loses its backslashes. The agent receives the raw text, as round 1 shows.
- **A missed "Commenta" click.** On the first try of round 2, a click on "Commenta" made right after switching back from the measurement tab did not register. The second click did.
- **The text-less pick, minor (b) of the Task 2 review.** For the svg pin, the list row shows the selector while the packed text says `<svg>`.

**What the measurement does not prove.** These are the spec's limits, plus the fingerprint's.
- Three pins on one dashboard do not show that pins beat a plain description on every artifact. They show that the agent finds and fixes a pinned element from the packed text. Free-text feedback stays available, and nothing is gated on pins.
- The fingerprint ignores elements with no text of their own, apart from `svg`, `canvas` and `table`. It also ignores backgrounds, borders and the inside of an svg. A change there would not show.
- Only one width, the measurement tab's, was compared. The agent says round 3 was also checked on mobile, but the 390 px drawer was not driven.
- Several pins in one message were not sent live. The unit tests cover their packing.

## Task 3: Pins and versions, and the held close (2026-12-18)

**Build under test.** `aura:lab-835682b90`, put on the lab VM with `scripts/lab_vm_deploy.sh aura` and no push. It carries 835682b90.

**Driver.** The operator's Chrome through Claude in Chrome, at 1584 px CSS. Same conversation and dashboard as Tasks 1 and 2, starting from v5 (asset 56d2ee93).

| Scenario | Result |
|---|---|
| On v5 (the newest), pin `span "57"` with a note and do not send it. In the chat, ask the agent for an unrelated change (the date in bold). The agent delivers v6 (asset cb5c94cc). The panel stays on v5 ("v5 di 6"), keeps the pin and offers "v6 disponibile" in place of "Commenta" | PASS |
| The first press on "v6 disponibile" is held: still v5, pin kept, held line "Hai 1 pin non inviati: ripeti per scartarli." The second press moves to v6 ("v6 di 6"): pins cleared, the frame loads `/render?annotate=1`, "Commenta" is back | PASS |
| On v6 with one pin, the first ✕ is held: the panel stays, the pin stays, the held line shows. The second ✕ closes, back to the artifacts list the panel was opened from | PASS |
| Reopened from the list with one pin, the first "‹" is held on v6. After the hold, a desktop Escape with focus on a panel button is held once and the second closes | PASS |
| Reopened with one pin, the first "‹" is held, the second moves to v5: pins cleared, the frame loads `/render` with no `annotate`, no "Commenta" | PASS |

**Found live.**
- **The markers vanish when a newer version arrives.** Once v6 exists, v5 is no longer the newest, so its panel frame reloads without `annotate=1`. The pin stays in the list and can still be sent, but its marker on the dashboard disappears and comment mode ends. Task 4: keep `annotate` on the shown version while it holds unsent pins.
- **"1 pin non inviati".** The held line is plural with a count of 1, in both languages. Task 4: plural forms (`_one`/`_other`).
- **Escape with focus on `body`.** A desktop Escape with focus outside the panel does nothing. This is plan 2's behaviour, where Escape is scoped to the panel's focus. It is not a regression.

**Not shown live.**
- The 390 px drawer's Escape and backdrop. The unit tests cover both.
- A conversation change or another tenant discarding pins without asking. There is no unit test for it either, which is minor (g) of the Task 3 review, in Task 4.

## Task 4: The sweep of the minors (2026-12-18)

**Build under test.** `aura:lab-e18f05995` and `aura-ingest:lab-e18f05995`, put on the lab VM with `scripts/lab_vm_deploy.sh all` and no push of mine (the commits were already on origin through a peer's push). They carry 4a (88d7a15a8, 1e53fc289) and 4b (ec4fd15e7).

**Driver.** The operator's Chrome through Claude in Chrome: desktop at 1584 px CSS, then the drawer at 804 × 715 px. Same conversation and dashboard as Tasks 1-3, starting from v6 (asset cb5c94cc).

| Scenario | Result |
|---|---|
| On v6 (the newest), pin `<span> "57"`; the pin row now reads `<span> "57"`, the same target line as the packed text | PASS |
| Ask the agent for an unrelated change (the +14% in bold); it delivers v7 (asset 6328c9bf). The panel stays on v6 ("v6 di 7"), its frame stays `cb5c94cc…/render?annotate=1` (not reloaded), the marker on "57" stays visible, "Commenta" is gone and "v7 disponibile" is offered | PASS |
| The first press on "v7 disponibile" is held with "Hai 1 pin non inviato: ripeti per scartarlo." (singular); the second moves to v7 ("v7 di 7"), pins cleared, frame `6328c9bf…/render?annotate=1`, "Commenta" back | PASS |
| Drawer at 804 px: opening the dashboard from the list puts focus inside the drawer, on "Torna agli artefatti" | PASS |
| From the view root (`tabIndex=-1`), Shift+Tab lands on the drawer's last control ("Scarica magazzino-dashboard.html") and Tab on its first ("Torna agli artefatti"). Shift+Tab from the first wraps to the last | PASS |
| "Torna agli artefatti" swaps back to the list and focus stays inside the drawer, on "Chiudi pannello" | PASS |

**Seen during the run.** The updater's "Aggiornamento disponibile" dialog (offering `ec4fd15e7`) opened over the drawer at 804 px. It was closed with its ✕, nothing installed.

**Item 8 on the edge images.**
- **Why a second build.** `lab_vm_deploy.sh` does not rebuild the `aura-sandbox` image the browser relay lives in. After the rows above, the operator installed the pending update.
- **What the VM ran.** `aura:edge` and `aura-sandbox:edge`, whose `org.opencontainers.image.revision` labels both read `ec4fd15e7`. The relay inside the running browser box (`/usr/local/lib/aura/browser-relay.mjs`) has sha256 `2697b112…74df8`, the same as `docker/aura-sandbox/browser-relay.mjs` at ec4fd15e7.

| Scenario | Result |
|---|---|
| In a new chat, the agent opens https://example.com with its browser. The panel opens with the live view | PASS |
| Asked to close it, the agent calls `browser__agent_browser_close`. The panel reads "L'agente ha chiuso questo browser." (`stream_closed`), not "Il browser della sandbox non è in esecuzione." | PASS |

**Not shown live.**
- **A worker drawer's Tab order** (4a review Minor 1's caveat about a scroller that may be a tab stop): this conversation has no worker.
- **The mobile list auto-open with a hidden held browser and the `tools_profiles`-only session (4a items 9-10):** unit tests only.
- **Touch on a real phone (4b item 4):** jsdom only.

## Final review fix wave (2026-12-18)

**What changed.** The final whole-branch review found two Important seams; both are fixed in code and unit-tested, then checked live (below).
- **I1, a deep mark in a repeated card.** The picker's selector now climbs until it finds the picked element and nothing else (`querySelectorAll` returns exactly that element; the first match is not enough, since the first of several identical cards would match them all). There is no 5-level cap. Classes are dropped before levels to fit 180 characters, ids are skipped in the structural pass because a page can repeat one, and no selector is sent when no fitting path names the element alone. A pin that still has no selector packs a `Position:` line (page x, y and size) for the agent, and its marker follows the element. Measured in jsdom only: three identical cards with a `section › div › svg › g › g › rect` mark each get a selector that finds their own mark.
- **I2, crossing the `lg` breakpoint.** The unsent pins, notes and numbering are kept above the desktop panel and the drawer, so the remount at the breakpoint finds them; going down with pins opens the drawer. Comment mode ends on the swap. Another tenant, a conversation change and a close that went through still discard them. Measured in jsdom through the real `AppShell`.

### Live check on `aura:lab-091082b7f` (2026-12-18)

**Driver.** The operator's Chrome through Claude in Chrome, desktop at 1445 px CSS. New conversation 01a28908-4302-7691-b34b-2a95c3473681. The agent hand-wrote `/workspace/artifacts/schede-ripetute.html`: three identical cards, class `card`, no ids, each `section > div.card > svg > g > g > rect` with 4 bars (asset 1bbc1038, v1).

| Check | Result |
|---|---|
| I1: a pin on the 2nd bar of the 2nd card packs `Selector: section:nth-of-type(2)>div.card>svg>g>g>rect:nth-of-type(2)` | PASS |
| I1: on the asset's own HTML (DOMParser), that selector matches 1 of the 12 rects, index 5 (2nd card, 2nd bar); the path without the card level matches 3 | PASS |
| I1: the agent, sent the pin, changed only that rect to red and re-sent the same path: the panel shows "v2 di 2", 11 bars blue, card 2's 2nd bar red | PASS |
| I2 (on `aura:lab-9f679d91d`, which carries 091082b7f): a pin with a note on the desktop panel at 1920 px, then the operator restores the window to 844 px. Same page load (no reload), the drawer opens by itself with focus inside it, marker 1 on the same bar, the note intact, still "v2 di 2", comment mode off | PASS |
| I2: in that drawer the first ✕ is held ("Hai 1 pin non inviato: ripeti per scartarlo."), the second closes it and discards the pin | PASS |

**Seen during the run.** The I1 check ran on `aura:lab-091082b7f`. The I2 check needed three tries, none of them the code's fault. My second deploy hung the VM with a cold build cache (load 10, no ping); the operator hard-reset it. After every boot or Docker restart `aura.service` loops `docker compose up` on ghcr `edge`, which refuses the database (`migration tracker incompatible: version=179 want=177`, migrations 0178/0179 not pushed yet), so a lab image does not survive a restart; the unit was stopped by hand before each redeploy. An `apt upgrade` at the VM's console restarted Docker once more. A page reload during those restarts dropped the first I2 pin, which is the designed behaviour for unsent pins. Claude in Chrome could not resize a maximized or snapped window, so the operator flipped the breakpoint by hand.

**Not shown live.** Crossing the breakpoint upward (drawer → desktop) with unsent pins: the window could not be maximized under the tool while the pins were alive. Touch on a real phone, as before.
