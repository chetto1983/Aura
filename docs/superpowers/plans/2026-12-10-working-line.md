# The working line: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** While a run is live, the row above the composer shows the Ponte mark with a light crossing it, a shimmering "Sto lavorando…" and the seconds elapsed, instead of a plain "Running...".

**Architecture:**
- `WorkingLine` replaces the running `<p role="status">` in `ExternalStoreChat.tsx`.
- `BrandMark` gains a `sweep` prop that draws a clipped, gradient-filled rect over the mark.
- The motion is CSS in `web/src/styles/motion.css`, beside `.aura-thinking-shimmer`, and only under `prefers-reduced-motion: no-preference`.

**Tech Stack:** React 19, Vitest with fake timers, CSS keyframes on an SVG element.

**Spec:** [docs/superpowers/specs/2026-12-10-brand-ponte-design.md](../specs/2026-12-10-brand-ponte-design.md), §The working state and §The working line.

## Global Constraints

- Colours are tokens only: `text-faint`, `accent-text`, `text-muted`.
- No new i18n key: `chat.running` is reworded in both languages.
- Nothing moves under reduced motion.
- `internal/webui/dist` is built only for the live check and restored before the commit.
- No AI attribution in commits.

## Review Focus

1. **The live region stays quiet.** Only the label is announced; the seconds are `aria-hidden`.
2. **Two marks, two ids.** The clip path and gradient ids come from `useId`, so two sweeping marks on one page do not share a definition.
3. **The interval stops.** The ticker clears on unmount, when the run ends.

## Decisions taken while writing this plan

- One task: the line is one vertical slice, checked live on its own.
- The seconds count from mount (spec, §What the seconds are).
- The seconds reuse `formatElapsed` and `useNow` rather than a new formatter or ticker.

## File structure

- Create `web/src/chat/WorkingLine.tsx` and `web/src/chat/__tests__/WorkingLine.test.tsx`.
- Modify `web/src/components/BrandMark.tsx` and its test, `web/src/styles/motion.css`, `web/src/chat/ExternalStoreChat.tsx`, `web/src/i18n/resources.ts`.

## Task 1: The working line

- [x] **Step 1: Failing tests.**
  - `BrandMark` with `sweep`: one `clipPath` holding the polygon, one rect with class `aura-mark-sweep` clipped by it, filled by a gradient; two instances use different ids; without `sweep` nothing of this renders.
  - `WorkingLine`: `role="status"` holds the label; the seconds are `aria-hidden` and read `0 s`, then `7 s` after 7 s, then `1 min 5 s` after 65 s, through the shared `formatElapsed`; unmounting clears the interval.
- [x] **Step 2: Implement** `BrandMark`'s sweep, `WorkingLine`, the CSS and the wording; swap the row in `ExternalStoreChat.tsx`.
- [x] **Step 3: Gates on the touched files.** `npx vitest run` on the two test files and the `ExternalStoreChat` suites, `npx tsc -b`, oxlint, prettier, `scripts/check-file-size.sh`, `scripts/check-dup.sh`.
- [x] **Step 4: Live.** Build the web into `internal/webui/dist`, rebuild `aura`, run it with the model-in-the-loop skill, park a turn and capture the line in dark, light and reduced motion, then answer the turn and check that the line goes. Restore `internal/webui/dist`.
- [x] **Step 5: Commit, verification file, push.**
