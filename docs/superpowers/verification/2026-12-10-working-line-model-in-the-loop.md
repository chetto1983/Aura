# The working line, driven live: 2026-12-10

**Plan:** [2026-12-10-working-line.md](../plans/2026-12-10-working-line.md), Task 1.
**Spec:** [2026-12-10-brand-ponte-design.md](../specs/2026-12-10-brand-ponte-design.md), §The working line.

## Tree and stack

- Branch `ccr-c3ae6671-zs3r43`. The web was built into `internal/webui/dist` and embedded in a
  fresh `aura` binary; the dist was restored before the commit.
- A cloud container, not the lab VM: `aura serve` natively against `aura-postgres`,
  `aura-arcadedb` and `aura-llama-embed` from `compose.yaml` + `.github/compose.ci-cache.yaml`, on
  the disposable database `aura_e2e` (146 migrations). Garage and the sandbox image were absent, so
  the runtime read "Degraded"; neither is on this path.
- Chromium (Playwright) at 1280×800, device scale 2.

## Method

The `aura-model-in-the-loop` skill: the LLM is `hand_llm.py`, which parks each completion until it
is answered by hand. A turn sent from the cockpit stays live for as long as its request is parked,
which is what let the line be captured at rest.

## Measured

| Check | Result |
|---|---|
| Before the change, a parked turn | Only `<p role="status">Running...</p>` above the composer, 12 px `text-muted`. This contradicted the spec's "Open" note, which the spec now corrects. |
| The line appears with the run | `role="status"` "Working…" visible about 1 s after Enter. |
| The sweep runs | Computed style of `.aura-mark-sweep`: `display: inline`, `animation-name: aura-mark-sweep`, `2.2s`, delay `-0.44s`; mid-cycle `transform: matrix(1,0,0,1,5.62,3.25)`. |
| The band crosses and leaves | Eight frames 275 ms apart, the mark magnified: the band enters lower left, crosses at 120°, and frames 3–5 show the mark clean, so the loop has no jump. |
| The label shimmers | Computed `animation-name: aura-thinking-shimmer` on the label. |
| The seconds | `5 s` at 5 s, `9 s` at 9 s, in whole seconds. Reopening the conversation in a second page showed `2 s`: they count from the mount, as the spec says. |
| Light theme, Italian | Through the cockpit's own toggles: "Sto lavorando…", a navy band on the grey mark. |
| Reduced motion | `.aura-mark-sweep` computed `display: none`; the label's colour `rgb(200, 208, 216)`, `text-muted` in dark, with no gradient clip. |
| The line goes with the run | After the agent turn was answered, the line detached; the only status left was "Run complete. Tokens 2, …". |

Gates on the touched files: Vitest on `src/chat`, `src/components` and `src/i18n` (189 files,
1592 tests) green; `tsc -b`, oxlint and prettier clean; `check-file-size.sh` and `check-dup.sh`
clean (0 clones).

## What this does not prove

- **No real model.** The turn's replies were written by hand; the line depends only on
  `isRunning`, but a real model's timing was not seen.
- **Not the lab VM**, and no browser but Chromium: the sweep is CSS `transform` on an SVG `rect`
  with `transform-box: fill-box`, unseen in Safari and Firefox here.
- **A screen reader.** That the label is announced once and the seconds never was read from the
  DOM (`aria-hidden`), not heard.
- **The CI baselines.** No `calm-prism` screenshot shows a running turn, so none should change for
  this task; only CI on a PR or `master` would confirm it.
