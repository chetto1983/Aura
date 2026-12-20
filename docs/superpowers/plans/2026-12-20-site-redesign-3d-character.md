# Site redesign around the 3D character — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild the look of the gh-pages marketing site around the 3D plush Aura, following 2026 trends, then add the character to the README.

**Architecture:**
- **Site.** The site stays one `index.html` with inline CSS and a small inline script at the root of `gh-pages`. Media live in `assets/`. `_tools/build-localized.cjs` regenerates `it/` and `en/`.
- **Checks.** A Playwright check script, `_tools/check-site.cjs`, is the test: it loads the three pages and asserts what the spec requires.
- **Media.** `_tools/site-media.py` cuts the media from the spike's renders and the existing real screenshots.

**Tech Stack:**
- the site: HTML, CSS and vanilla JS;
- the check script: Playwright (Chromium) from `D:\Aura\web\node_modules`;
- the media script: Python with Pillow (the scratchpad venv);
- encoding: ffmpeg in WSL;
- design checks: the taste skill's scripts (`look.mjs`) and the `web-design-guidelines`, `cro` and `seo-audit` skills.

**Spec:** `docs/superpowers/specs/2026-12-20-site-redesign-3d-character-design.md`

## Global Constraints

- **Where the work goes.** The site work happens in the worktree `D:\tmp\aura-site` (branch `gh-pages`); the README work on `master`.
- **Copy.** It stays as written, IT and EN, through the `data-it` / `data-en` attributes. The cro skill may only tighten the opening's own lines.
- **Loops.** Opaque H.264 MP4 at 480×480, cream `240,233,222`, from `D:\tmp\aura3d\renders\square_v2_mp4\<state>.crema.mp4`, in the 7 states: `idle`, `working`, `awaiting-approval`, `needs-input`, `queued`, `success`, `error`.
- **Lines.** Each state's line is the cockpit's (`web/src/i18n/resources.presence.ts`).
- **Fonts.** Fraunces is the display face and Atkinson Hyperlegible Next the text face, copied from `D:\Aura\web\public\fonts\`, with their OFL files.
- **Motion.** Videos have `preload="none"`, a WebP poster, and start only when visible (IntersectionObserver). Under `prefers-reduced-motion: reduce` no video plays.
- **Scope.** Favicons and icons are unchanged, and the cockpit screenshots are not re-shot.

## Decisions taken while executing (2026-12-20)

- **Cards.**
  - The hero cards are 1:1 crops of the real screenshots, never downscaled: the screenshots are DPR 1 and their text is 13 px.
  - On a phone (≤700 px) the crops would overflow, so there they are fitted to the width, whole. The full text stays one tap away in the lightbox.
  - The cards are not rebuilt in HTML, because the caption says "Schermata reale".
- **Hero story.** The hero disc tells `working` → `awaiting-approval` and the approval card then appears. It does not show `idle`, because the real screenshot's header says "Aspetto la tua approvazione".
- **Motion.**
  - Only the large disc of `#stati` loops; the six small ones move on hover. This follows "motion for signage, not fireworks" (bbdirector 2026 trends, trend 8, sent by the operator).
  - A pause button stops every loop and the choice is remembered (WCAG 2.2.2, from the `web-design-guidelines` review).
- **README image.** It is an animated WebP with a soft circular alpha edge (240 px, 379 KB) instead of a GIF. A GIF has 1-bit transparency, which leaves a jagged disc edge.
- **Browser.** Both Playwright tools fall back to the installed Chrome, because the Chromium build pinned by `web/` is not installed.

## Review Focus

- **A phone at 360 px.** The opening must not overflow sideways, and the disc and cards stay readable. Covered by the `check-site` viewport case.
- **Reduced motion.** Posters only, and zero videos playing. Covered by the `check-site` reduced-motion case.
- **Language.** The EN page must show English state lines, never the Italian ones. Covered by `check-site` on `en/`.
- **The dark theme.** The band and cards keep contrast. Checked with `look.mjs` screenshots in both schemes.
- **A missing asset.** Any 404 on the page fails. Covered by `check-site`'s failed-request assertion.

---

### Task 1: Site media and the failing check

**Files:**
- Create: `_tools/site-media.py`, `_tools/check-site.cjs` in `D:\tmp\aura-site`
- Create: `assets/aura/<state>.mp4`, `assets/aura/<state>.webp` (poster, 480 px), `assets/ui/digest-{light,dark}.webp`, `assets/ui/approval-{light,dark}.webp`, `assets/fonts/*.woff2` + `OFL-*.txt`

**Interfaces:**
- Produces: the asset paths above, used by Tasks 2–4.

- [ ] **Step 1: Write `_tools/check-site.cjs`.**
  - It serves the site root on a free port, the same way `build-localized.cjs` does.
  - It asserts on `/`, `/it/` and `/en/`:
    - `h1` is visible;
    - `[data-aura-state]` count is 7, each with a `poster`;
    - no request fails (status ≥ 400);
    - no console error;
    - at 360×780, `document.documentElement.scrollWidth <= 360`;
    - with `reducedMotion: 'reduce'`, the count of videos that are not paused is 0;
    - `/en/` contains `Waiting for your approval` and `/it/` contains `Aspetto la tua approvazione`.
  - It exits non-zero on any failure.
- [ ] **Step 2: Run it on the current site.**
  - Run: `node _tools/check-site.cjs`, with `NODE_PATH=D:/Aura/web/node_modules`.
  - Expected: FAIL on `[data-aura-state] count 0 != 7`.
- [ ] **Step 3: Write `_tools/site-media.py`.**
  - It copies the 7 crema MP4s.
  - Posters: frame 0 of each `renders/square_v2_rgb/crema/<state>/f_0000.png`, as a 480 px WebP at quality 82.
  - UI cards: crops the digest and the approval card from `assets/hero-tight-{light,dark}.webp`, with boxes measured on the 1000 px image. They go out as 720 px WebP.
  - Fonts: copies them with their OFL files.
- [ ] **Step 4: Run it.** Check that every listed asset exists, by eye on the card crops.
- [ ] **Step 5: Commit on gh-pages:** `Add the 3D Aura media, UI card crops and the site check`.

### Task 2: The opening

**Files:**
- Modify: `index.html` (the `<style>` tokens and fonts, the `.hero` block, the preload links)

**Interfaces:**
- Consumes: `assets/aura/idle.mp4` and its `.webp`, and `assets/ui/*` from Task 1.
- Produces: the CSS tokens `--font-display` (Fraunces) and `--font-sans` (Atkinson); the band classes; the JS function `auraLoops()` that Task 3 reuses.

- [ ] **Step 1: The band.**
  - Run the taste skill's `gradient.mjs` with Aura blues and cream: `--at high-center --seed 3663132236`.
  - Keep a WebP plus a slow CSS drift, and no WebGL.
  - Check the light and dark crops.
- [ ] **Step 2: Rebuild `.hero`.**
  - **Desktop:**
    - the large Fraunces headline on the left;
    - one lead line and the existing mail CTA;
    - on the right, the digest card and the approval card layered;
    - the Aura disc (about 240 px) in front of them, playing `idle` and then `working`, in step with the cards.
  - **Phone:** the disc above the headline at about 132 px, with the cards below.
  - The full cockpit screenshot moves to the `#cockpit` section.
- [ ] **Step 3: Tighten the opening's copy with the cro skill.** Headline, lead line and CTA only, IT and EN, with no new claims.
- [ ] **Step 4: Check the opening.**
  - Run `look.mjs index.html --kind software` and read `.taste-skill/look/` for desktop and phone, light and dark.
  - Fix the weakest view.
- [ ] **Step 5: Commit:** `Rebuild the opening around the 3D Aura and real cockpit cards`.

### Task 3: "What Aura is doing" and the page rhythm

**Files:**
- Modify: `index.html` (a new section after `#cosa-fa`; spacing and type across the existing sections)

**Interfaces:**
- Consumes: `auraLoops()` and the tokens from Task 2, and the 7 assets from Task 1.

- [ ] **Step 1: Add the section** `#stati` with 7 `<video data-aura-state>` discs, each with its cockpit line (IT and EN), loaded through `auraLoops()`.
- [ ] **Step 2: Rhythm.**
  - Change scale midway, following the skill's "Change scale midway".
  - Remove eyebrows, uppercase labels, decorative rules and card trios where they exist.
  - Keep every word.
- [ ] **Step 3: Run the check.** `node _tools/check-site.cjs` on the root page must PASS: the per-language assertions wait for Task 4.
- [ ] **Step 4: Run the `web-design-guidelines` review** on `index.html`, and fix every finding.
- [ ] **Step 5: Commit:** `Show the seven states and retune the page rhythm`.

### Task 4: Languages, link preview, publish

**Files:**
- Modify: `assets/og-aura.jpg`, `it/index.html`, `en/index.html` (generated), `sitemap.xml` (`lastmod`), the JSON-LD `dateModified`

- [ ] **Step 1: Rebuild `og-aura.jpg`** at 1200×630: the headline, the Aura disc and the approval card.
- [ ] **Step 2: Run `node _tools/build-localized.cjs`,** then `node _tools/check-site.cjs`. Expected: PASS on `/`, `/it/` and `/en/`.
- [ ] **Step 3: Run the `seo-audit` checks for hreflang, canonical and title** on the three pages, and fix the findings.
- [ ] **Step 4: Commit and push `gh-pages`.**
- [ ] **Step 5: Check the live site.**
  - Open `https://chetto1983.github.io/Aura/` in Claude in Chrome once Pages has deployed.
  - Look at desktop and phone, light and dark.
  - Record the result in `docs/superpowers/verification/2026-12-20-site-redesign-3d.md` on master.

### Task 5: README

**Files:**
- Create: `public/brand/aura-3d-idle.gif` (master)
- Modify: `README.md` (the header block)

- [ ] **Step 1: Make the GIF:** the idle loop as a cream disc on a transparent corner, 160 px, at most 400 KB, with ffmpeg palettegen.
- [ ] **Step 2: Put it beside the logotype** in the centred header, with `alt="Aura, the 3D A-shaped mascot"`.
- [ ] **Step 3: Check it renders,** using `gh markdown` preview or the pushed README on GitHub.
- [ ] **Step 4: Commit on master by pathspec** together with the spec, the plan and the verification file, then push with the WSL recipe.
