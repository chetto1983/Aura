# 2026-12-20 — Site redesign around the 3D Aura, live check

Plan: `docs/superpowers/plans/2026-12-20-site-redesign-3d-character.md`.
Spec: `docs/superpowers/specs/2026-12-20-site-redesign-3d-character-design.md`.
Site commit: `gh-pages` 803b4fd37, published by GitHub Pages (build status `built`).

## What was measured

- **Local check.** `_tools/check-site.cjs` (Playwright, installed Chrome) passes on `/`, `/it/` and `/en/`. Its cases:
  - **Desktop 1280×860.**
    - The `h1` is visible.
    - `#stati` holds 7 `[data-aura-state]` videos, each with `poster`, `muted` and `playsinline`.
    - The right state line shows and the other language's line is absent.
    - Every video and poster URL answers below 400.
    - At least one `#stati` video plays once in view.
    - No failed request and no console error.
  - **Phone 360×780.** `scrollWidth` ≤ 360.
  - **Reduced motion.**
    - No video plays.
    - The approval card's opacity is 1.
    - The hero line is "Aspetto la tua approvazione" / "Waiting for your approval".
- **Pause control** (local Playwright, 1440 px):
  - Pausing stops every video and the band, and sets `aria-pressed` to true.
  - After a reload with the pause saved, the approval card shows and nothing plays.
  - Resume plays the hero again.
- **Live site, Claude in Chrome** (`https://chetto1983.github.io/Aura/it/` and `/en/`, operator's Chrome, desktop, light):
  - The hero ran from "Sto lavorando…" to "Aspetto la tua approvazione", and the approval card appeared (opacity 1).
  - One hero video was playing.
  - The 14 video and poster URLs all answered below 400.
  - Fraunces loaded, and the console had no errors.
  - On `/en/`, `#stati` shows the seven English lines.
- **Design checks.**
  - The `design-taste-frontend` `look.mjs --full` run was read. Its remaining notes:
    - the headline is 3 lines (IT) and 4 lines (EN);
    - the serif is kept because it is the cockpit's own;
    - the three blocks in `#dati` come from the existing copy;
    - the opening holds many text groups.
  - `web-design-guidelines`: its one finding, autoplay longer than 5 s without a pause (WCAG 2.2.2), is fixed.
  - `cro`: the opening passes the three-answers test, and "approval" is restored in the lede.

## What this does not prove

- **Live views.** The phone and dark-theme views were checked only locally (Playwright screenshots), not on the live site.
- **Phone readability.** On a phone the hero cards are fitted to the width, so the digest text is about 7 px. The cards are whole, but reading them needs the lightbox. The real fix is a narrow-viewport re-shoot of the cockpit chat, which is not done.
- **Link preview.** `og-aura.jpg` has an Italian headline, also on the EN page's preview.
- **README.** The animated WebP in the README was not seen rendered on GitHub at the time of writing.
- **Other browsers.** No Safari, Firefox or real iOS/Android device was tried.
