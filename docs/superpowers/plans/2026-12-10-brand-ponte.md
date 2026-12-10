# The Ponte mark replaces the raster logo: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every place the browser draws Aura's brand shows the Ponte mark, in vector and in theme colours: the header, the login, the update overlay, the tab, the PWA and the README.

**Architecture:**
- The masters and their VectorCraft command lists live in `public/brand/`.
- The cockpit draws the mark inline through one `BrandMark` component, with `currentColor`.
- Tab and app icons are static files in `web/public/`, revisioned by `auraPwaPlugin` as today.

**Tech Stack:** VectorCraft 0.25.3 headless CLI, `rsvg-convert`, Pillow (for the `.ico` only), React 19, Vitest.

**Spec:** [docs/superpowers/specs/2026-12-10-brand-ponte-design.md](../specs/2026-12-10-brand-ponte-design.md).

## Global Constraints

- Colours are tokens only: ink `#172026`, `#EEF2F6` on `#101214`.
- No glow, shadow or tile behind the mark in the cockpit.
- `web/public/logo.png` and `public/Logo.png` leave the tree in the task that removes their last reader.
- No AI attribution in commits. One commit per task.

## Review Focus

1. **The favicon stays on the pixel grid.** Its viewBox is `0 0 16 16` and it has no transform, so 16 px lands on whole pixels.
2. **The accessible names do not change.** The header and login images were "Aura" and the overlay's was empty; the mark keeps exactly that, and `AppShell.shell.test.tsx` already asserts the header's.
3. **The four `calm-prism` baselines.** They change on purpose, and the new ones come from the CI runner's render.

## Decisions taken while writing this plan

- **The `.vectorcraft` documents are not committed.** The `steps.json` lists rebuild them with `--export x.vectorcraft`, so committing both would duplicate the source.
- **The stacked lockup is not committed.** Nothing in the product uses it yet.
- **The motion of the working state is a later plan.** Its surface is an open question in the spec.

## File structure

- `public/brand/{aura-mark,aura-mark-16,aura-logotype,aura-logotype-reversed}.svg`, `public/brand/src/*.steps.json`: new.
- `public/Logo.png`: deleted.
- `README.md`: the logotype in a `<picture>`.
- `web/public/{favicon.svg,favicon.ico,apple-touch-icon.png,pwa-192.png,pwa-512.png,pwa-maskable-512.png}`: new or replaced.
- `web/public/logo.png`: deleted (Task 2).
- `web/index.html`, `web/vite.config.ts`: icon links and theme colours.
- `web/README.md`: "Brand & PWA icons" rewritten.
- `web/src/components/BrandMark.tsx` and `web/src/components/__tests__/BrandMark.test.tsx`: new (Task 2).
- `web/src/shell/ShellHeader.tsx`, `web/src/routes/LoginPage.tsx`, `web/src/update/SystemUpdateLayer.tsx`, `web/src/styles/update.css`: the mark replaces `<img src="/logo.png">` (Task 2).

---

### Task 1: The Ponte sources, the tab and app icons, and the README

- [x] **Step 1:** Copy the masters into `public/brand/`, in ink, with no editor metadata, and add the command lists to `public/brand/src/`.
- [x] **Step 2:** Render `web/public/` from the masters:
  - `favicon.svg` is the 16 px cut, adaptive to the colour scheme;
  - `favicon.ico` holds 16, 32 and 48 px renders of the 16 px cut;
  - `apple-touch-icon.png` (180) and `pwa-192.png` / `pwa-512.png` put the mark at 60% on a full-bleed `#101214` tile;
  - `pwa-maskable-512.png` puts it inside the 80% safe zone.
- [x] **Step 3:**
  - `index.html` links `/favicon.ico` (48×48), `/favicon.svg` and the touch icon. Its `theme-color` takes `#F8FAFB` / `#101214`.
  - The manifest's `background_color` and `theme_color` become `#101214`.
- [x] **Step 4:** `README.md` shows the logotype through `<picture>`. `public/Logo.png` is deleted. `web/README.md` documents how the icons are rebuilt.
- [x] **Step 5:** Verify:
  - `npx vite build --outDir <scratch>` (not `npm run build`: its output is the tracked `internal/webui/dist`, which no web change commits since PRD amendment #193), then check that `sw.js` precaches `favicon.ico` and `favicon.svg` with content revisions;
  - a Playwright render of `favicon.svg` at 16 px in light and dark;
  - `svg_audit.py` on the masters.
- [x] **Step 6:** Commit "Replace the raster logo's icons with the Ponte mark".

### Task 2: `BrandMark` draws the mark in the header, the login and the update overlay

- [x] **Step 1:** Write `BrandMark.test.tsx` first:
  - `draws the 256 master above 16 px`;
  - `draws the 16-pixel cut at 16 px and below`;
  - `is decorative without a label`;
  - `takes an accessible name when labelled`.
- [x] **Step 2:** `BrandMark.tsx`: an inline `<svg>` with one `<polygon>` and `fill="currentColor"`. Props: `size`, an optional `label`, `className`.
- [x] **Step 3:** Replace the three `<img src="/logo.png">`. In the header and the login, take out the glow. In `update.css`, `.update-orbit__core img` becomes `.update-orbit__core svg` at 60%, in `--color-text`. Delete `web/public/logo.png`.
- [x] **Step 4:** `vitest run` on the touched files, `tsc --noEmit`, `oxlint` on the touched files.
- [x] **Step 5:** Commit "Draw the Ponte mark inline where the raster logo was".

### After the tasks

- The `web-e2e` job's `calm-prism` comparisons fail on the header by design. Take the runner's `-actual` renders from the `web-e2e-screenshots` artifact as the new baselines, in the same branch, before the merge.
- Run the cockpit on the lab VM, look at the header, login, update overlay, tab and installed PWA, and record it in `docs/superpowers/verification/`.
