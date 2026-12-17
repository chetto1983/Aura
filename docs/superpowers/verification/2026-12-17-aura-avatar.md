# Aura's avatar: acceptance runs

Plan: [2026-12-17-aura-avatar.md](../plans/2026-12-17-aura-avatar.md).
Spec: [2026-12-17-aura-avatar-design.md](../specs/2026-12-17-aura-avatar-design.md).

## Task 1: Aura in the voice overlay (2026-12-17, local stack, not the lab VM)

### Build under test

- **Commit.** `b6441d5` on branch `claude/focused-hopper-c067vg`, with `internal/webui/dist` rebuilt in the same commit.
- **Binary.** `aura`, built with `go build -o aura ./cmd/aura` from that tree.
- **Stack.** Run in a cloud session's container, the way CI's `web-e2e` job runs it:
  - Postgres 18.7, migrated with 149 migrations, with the Authula E2E operator seeded;
  - ArcadeDB, healthy;
  - Garage on `docker/garage/garage.ipv4.toml`, because the container has no IPv6 and the default `[::]` bind panics. `aura objectstore bootstrap` ran.
  - `aura serve` started by `scripts/web_e2e_ci.sh`, behind its TLS proxy.
- **Browser.** Chromium 158.0.8127.88, which Playwright 1.66 reached through a browsers directory linking the preinstalled build. The CI runs branded Chrome instead.

### The runs

| Run | What | Result |
|---|---|---|
| `e2e/voice.spec.ts`, projects `chrome` and `mobile-chrome`, `CI=true` | The committed voice lane, its `voice-stage` assertion included | 10 passed (10.1 s) |
| A throwaway spec (not committed), project `chrome` | The hands-free overlay through every phase in 4 variants, with one screenshot per phase | 4 passed (35.7 s), 24 screenshots |

The throwaway spec:
- **Fixtures.** It reused `voice.spec.ts`'s fixtures. It held `getUserMedia`, `/api/stt` and `/agent/run` open, so each phase could be photographed.
- **Variants.** 1440×1000 and 393×852, each in the light and dark themes.
- **Phases.** Opening, listening, transcribing, thinking and answering, then a failed transcription.

Measured in those screenshots:

- **Poses.** Every phase shows its own pose. Only the active pose is visible.
- **Halo colour.** The halo is in `--color-ring`, and in `--color-danger` on the failed transcription.
- **Level.** The stage's `--voice-level` was sampled 12 times, every 150 ms, while listening on Chromium's fake microphone tone. It moved between 0.019 and 1 in all four variants, so the level reaches the halo.
- **Phone width.** The figure is 149 px wide at 393 px and 213 px at 1440 px. Nothing overlaps the status line or the controls.

### What this does not prove

- **Not the lab VM.** It is not the lab VM, and not the operator's Chrome through Claude in Chrome. That run is still owed before Task 2.
- **No real speech.** The microphone was Chromium's synthetic tone. A voice, a phone and Safari were not tried.
- **Reduced motion.** It was checked in a Vite harness (computed `animation-name: none` on the figure), not on a device with the setting on.
- **The rest of the suite.** The other Playwright specs and the visual baselines were not run. The baselines are renders from the CI runner's branded Chrome, which this container's Chromium does not match pixel for pixel.
