# The Ponte mark replaces the raster logo: design

Date: 2026-12-10. Status: **approved by the operator in chat on 2026-12-10** ("sì, porta il kit nel
repo"), after reviewing the kit and the motion prototype. The working-state motion lands in its own
plan, `docs/superpowers/plans/2026-12-10-working-line.md`, on the surface the operator chose (§The
working line).

## Intent

Aura's logo becomes a vector mark that reads at 16 px, works in one colour, and no longer looks
like Azure. It is drawn as **Ponte**: a 60-degree A, cut by a slot that runs from the foot of the
bar up the left inner edge and stops one bridge short of the outer edge. Because the outline stays
a whole triangle, the mark does not have Azure's step.

**Non-goals.**
- The UI's colours, fonts and density do not change.
- The "Aura" wordmark set in Fraunces in the header stays as it is.

**Anti-goals.**
- No raster logo anywhere the browser draws the brand.
- No blue in the mark: a blue triangle reads as Azure again.

## What exists, inventoried (2026-12-10)

| Place | Today | Problem |
|---|---|---|
| `public/Logo.png` | The 3664×3688 raster source, used by `README.md` | Not square. `web/README.md` says 1024×1024. Neon, bevel and swoosh, illegible at 16 px |
| `web/public/logo.png` | Tab icon (`index.html`); `<img>` in `ShellHeader.tsx`, `LoginPage.tsx` and `SystemUpdateLayer.tsx` | Raster. The header and login add a blue glow (`rgb(26 115 232)`) that no token defines |
| `web/public/favicon.svg` | A base64 64×64 PNG inside an SVG | Linked nowhere (`index.html` points at `logo.png`) |
| `web/public/apple-touch-icon.png`, `pwa-{192,512,maskable-512}.png` | Derived from `Logo.png` with sharp | Same drawing as the logo |
| `index.html` `theme-color`, `vite.config.ts` manifest | `#FDFCFC` / `#131314` | Not the `--color-bg` tokens (`#F8FAFB` / `#101214`), so the PWA splash is a different black from the icon tile |
| PWA icon cache | `auraPwaPlugin` revisions every `public/` file by its SHA-256 | **Exists**: a changed icon reaches installed PWAs without extra work |
| "Working" motion | `.aura-thinking-shimmer` in `styles/motion.css`: 2200 ms, `text-muted → accent-text`, off under reduced motion | **Exists**. The mark's motion reuses it |

## LibreChat / Hermes

Read on 2026-12-10 (LibreChat `01941b5`, Hermes `0e8f424d`):
- **LibreChat** has one `components/Brand/Logo.tsx`, which every place the logo sits renders. It
  ships `assets/logo.svg` plus PNG favicons at 16 and 32 px. It gives its icons content revisions
  in the service-worker precache, so a rebranded icon reaches an installed PWA (`client/vite.config.ts`).
  - **Aura takes:** the single component. Aura already has the content revisions (`auraPwaPlugin`).
- **Hermes** has a generic braille spinner in its CLI (`cli.py`, `_COMMAND_SPINNER_FRAMES`), and its
  brand plays no part in it.
  - **Aura takes:** nothing.

## Design

**Sources, in the repo.**
- `public/brand/` holds the masters, in ink `#172026`:
  - `aura-mark.svg`, on a 256 canvas;
  - `aura-mark-16.svg`, the small-size cut on a 16-pixel grid;
  - `aura-logotype.svg`, AURA whose first A carries the slot;
  - `aura-logotype-reversed.svg`, the logotype in `#EEF2F6`, for dark backgrounds.
- `public/brand/src/*.steps.json` are the VectorCraft 0.25.3 command lists that build them
  (`vectorcraft-cli run --commands <f> --export <svg>`). They are data, not code, and they rebuild
  the masters exactly.
- `public/Logo.png` is deleted.

**Geometry**, recorded so it can be checked:
- Every slanted edge is at exactly 60°.
- The slot is 16 units wide, measured square, and the bridge is 24.
- The base sits 6 units above the geometric fit, at the triangle's optical centre.
- The 16 px cut moves every horizontal edge onto a whole pixel, and widens the slot and the bridge
  to 1.25 and 1.5 pixels.

**Colours.** All of them are existing tokens:
- the mark is `currentColor`, the text colour (`--color-text`);
- app icons put `#EEF2F6` on a `#101214` tile.

**Web.**
- One `BrandMark` component (`web/src/components/BrandMark.tsx`) draws the polygon inline with
  `fill: currentColor`.
  - At 16 px and below it uses the 16-pixel cut.
  - It is decorative unless given a label. Each place keeps the accessible name its image had: "Aura" in the header and the login (`AppShell.shell.test.tsx` asserts the header's), none in the update overlay.
- It replaces the three `<img src="/logo.png">`:
  - **header**: 40/44 px, no glow, no tile;
  - **login**: 96/112 px, no glow;
  - **update overlay**: the mark in the orbit's core.
- `web/public/logo.png` is deleted.

**Tab and app icons.**
- `favicon.svg` is the 16-pixel cut on a 16 viewBox. Its colour is ink, or `#EEF2F6` under
  `prefers-color-scheme: dark`, so it reads on dark tab strips.
- `favicon.ico` (16, 32, 48) is new: it serves the browsers' bare `/favicon.ico` request and old
  browsers.
- `apple-touch-icon.png`, `pwa-192.png`, `pwa-512.png` and `pwa-maskable-512.png` are re-rendered
  from the mark on the `#101214` tile.
- `index.html` links the ico, the svg and the touch icon. `theme-color` and the manifest's
  `background_color` and `theme_color` take the `--color-bg` tokens.

**README.** The logotype in a `<picture>`: ink on light, reversed under `prefers-color-scheme: dark`.

**The working state.**
- While a run is live, the mark dims to `text-faint`, and a band in `accent-text` crosses it at
  120°, parallel to the slot.
- It runs on the same 2200 ms linear cycle as `.aura-thinking-shimmer`, a fifth of a cycle ahead
  of the label, so the light passes from the mark into the text.
- It is CSS only. Under `prefers-reduced-motion` it is still.
- Measured on the prototype (2026-12-10):
  - with `text-muted` as the base, the band shows at about 1.2:1 against it in dark mode, so it
    vanishes; `text-faint` gives about 1.9:1;
  - a frame-by-frame alternative, the bridge growing until the slot shuts, was dropped: after the
    third frame the slot lies inside the counter, and at 24 px no change is visible.

## Measurements behind the choice

- `svg_audit.py` from the logo-design skill: 99/100 for the mark and 99/100 for the 16 px cut.
  Both are single-colour, square and free of transforms.
- Renders at 256, 64, 32 and 16 px, light and dark: the slot reads down to 24 px. At 16 px only the
  dedicated cut is crisp, and even there the slot is a hint, not a shape.
- The Azure comparison was judged by eye on a shelf test. An IoU silhouette score was tried and
  dropped, because it ranked the shapes against perception.

## The working line (operator, 2026-12-10)

The operator chose a status line at the foot of the running turn, in the manner of Claude Code's
spinner row, over the header mark.

**Measured before designing it** (2026-12-10, `aura serve` with the model-in-the-loop skill, a
turn parked on the hand endpoint, Chromium at 1280×800): the chat already has a running row. While
`isRunning` holds, `ExternalStoreChat.tsx` draws `<p role="status">Running...</p>` between the
thread and the composer, in 12 px `text-muted`. The earlier "Open" note, which said no such line
existed, was wrong: it read `ReasoningPill` and `RuntimeFooter` and missed this row. The working
line therefore replaces that row; it adds no new surface.

**Design.**
- `WorkingLine` (`web/src/chat/WorkingLine.tsx`) takes the row's place: the 16 px mark with the
  sweep, the label, and the seconds since the line appeared.
- The label keeps the key `chat.running`, reworded "Working…" / "Sto lavorando…", in the voice of
  `ReasoningPill`'s "Sto pensando…". It carries `.aura-thinking-shimmer`.
- The seconds go through `formatElapsed` (`web/src/chat/durationFormat.ts`), the formatter the tool
  rows and `ReasoningPill` use, in whole seconds: `7 s`, then `1 min 5 s`. They are `aria-hidden`:
  inside `role="status"` a ticking number would be announced every second. Screen readers hear the
  label once.
- The sweep is drawn inside `BrandMark` (`sweep` prop): a rect filled with a 120° gradient whose
  edges are transparent and whose centre is `accent-text`, clipped by the mark's own polygon and
  translated by `@keyframes aura-mark-sweep`. The spec's first draft named a `mask-image`; a clip
  path inside the inline SVG reuses the polygon instead of copying the geometry into CSS. The
  travel, ±(95%, 55%) of the viewBox, takes the band fully off the mark at both ends, so the loop
  has no visible jump; the prototype's ±(78%, 45%) left it on a corner.
- Under `prefers-reduced-motion` the rect is not drawn and the label is plain `text-muted`.
- No "Esc to interrupt": the chat has no Escape handler, and the composer's Stop button is the
  interrupt.

**What the seconds are.** They count from the moment the line mounts in this view, not from the
run's start. Reopening a conversation whose run is live starts again from 0 s. The run's start
time is not on the client today; carrying it would change the AG-UI contract for a cosmetic
number.

## What this design does not prove

- **Real devices.** That the icons look right on a real iOS home screen, an Android launcher or a
  Windows taskbar. Only renders were checked.
- **Trademark.** That the mark is free of every existing trademark. Only Azure was compared.
- **The CI baselines.** The four `calm-prism` visual baselines show the header, so they change. The
  new baselines must be the CI runner's own render (`ci.yml`, "Keep the screenshots of a failed
  visual check"), which exists only after a run on `master` or on a PR.
