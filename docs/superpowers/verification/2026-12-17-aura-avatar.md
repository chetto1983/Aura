# Aura's avatar: acceptance runs

The plan closed on 2026-12-24 and is in git. The figure below was replaced by the 3D one: the chat's on 2026-12-20
([run](2026-12-20-cockpit-3d-presence.md)), the voice overlay's on 2026-12-24, checked on the lab VM and a phone
([run](2026-12-24-settings-redesign-2a.md)).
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
- **Phone width.** The figure was 149 px wide at 393 px and 213 px at 1440 px. Nothing overlapped the status line or the controls.

### Second run, after the size and halo fix (same day, same stack)

Two findings of the first run were fixed in `voice.css`:
- **Phone width.** The figure was 149 px wide at 393 px, with the dialog half empty below it.
- **Dark theme.** The halo was faint.

The stage is now `clamp(min(10rem, 30dvh), min(52vw, 30dvh), 15rem)`: 204 px on the phone, 240 px on desktop. The floor is capped at 30dvh too (CodeRabbit on #384), so a short landscape window keeps the figure at a third of its height: 117.9 px at 851×393, measured in Chromium, where the bare `10rem` floor gave 160 px (41%).
The halo mixes 52% of the hue in the dark theme (30% before) and 32% in the light theme (30% before).

`e2e/voice.spec.ts` and the throwaway spec ran again on `chrome` and `mobile-chrome`: 18 passed
(56.1 s). At 393×852 the status line, the controls and the hint stay on screen, in both themes.

### What this does not prove

- **Not the lab VM.** It is not the lab VM, and not the operator's Chrome through Claude in Chrome. That run is still owed before Task 2.
- **No real speech.** The microphone was Chromium's synthetic tone. A voice, a phone and Safari were not tried.
- **Reduced motion.** It was checked in a Vite harness (computed `animation-name: none` on the figure), not on a device with the setting on.
- **The rest of the suite.** The other Playwright specs and the visual baselines were not run. The baselines are renders from the CI runner's branded Chrome, which this container's Chromium does not match pixel for pixel.

## Task 2: the chat presence (2026-12-18, local stack, not the lab VM)

### Build under test

- **Tree.** The Task 2 commit on `claude/focused-hopper-c067vg`, with `internal/webui/dist` rebuilt in it.
- **Stack.** The same as Task 1's: Postgres with 149 migrations, ArcadeDB, Garage on the IPv4 config, `aura serve` behind `scripts/web_e2e_ci.sh`'s TLS proxy, Chromium 158.0.8127.88.

### The runs

| Run | What | Result |
|---|---|---|
| `npx vitest run` | The whole web unit suite | 507 files, 5017 tests passed |
| `e2e/chat.spec.ts`, `e2e/voice.spec.ts`, `e2e/approval-card-reach.spec.ts`, projects `chrome` and `mobile-chrome`, `CI=true` | A turn streamed, parked on an `ask_user`, answered and resumed; the voice lane; the approval cards | 18 passed (23.2 s) |
| A throwaway spec (not committed), project `chrome` | `chat.spec.ts`'s golden routes, with `/agent/run` held open, then a third run ending in `RUN_ERROR` | 4 passed (22.6 s), 40 screenshots |
| `e2e/chat-calm-prism.spec.ts` | The four visual baselines | 4 failed, as expected: see below |

The throwaway spec drove one thread through every state the cockpit can reach without a worker, and read the presence's `data-state` at each step. In all four variants (1440×900 and 393×852, light and dark, reduced motion on):

- `idle` ("Available") on opening;
- `working` ("Working…") as soon as the prompt was sent, with the seconds counting (`2 s` after 2.2 s);
- `awaiting-approval` ("Waiting for your approval") once the run parked, not `success`: the parked run's stream had ended, and the ranking kept the wait above the beat;
- `success` ("Done") after the answer resumed the run, then `idle` again;
- `error` ("Something went wrong") after the failing run, then `idle` again.

Measured in the screenshots: each state shows its own face, centred in the disc on the accent plate, in both themes. The name and the state line fit at 393 px, with the row's share and document buttons on the right.

**The visual baselines.** `chat-calm-prism.spec.ts` photographs the toolbar row, where the presence now sits. Its diff is red only there (1239 to 1704 pixels, under 1% of the image); the rest is yellow anti-aliasing, which Playwright does not count. The baselines are the CI runner's own render (`ci.yml`, "Playwright E2E"), so the new ones come from the failed CI run's `-actual` screenshots, not from this container's Chromium.

On #385's first CI run (Actions run 50245515504, head `be361e0`), `Web E2E` failed on those four and nothing else: 4 failed, 223 passed. In the runner's `-actual` renders the difference from the old baselines is confined to the presence (244,71 to 433,114 on desktop; 12,69 to 201,111 on the phone), which reads "Waiting for your approval" over the matrix's pending approval. The retry rendered the same images, except 4 sidebar pixels one level apart in desktop-dark. Those first-attempt renders are the new baselines.

`queued` and `needs-input` were not reached in this run: the golden frames have no worker and no question card. Both are covered by `AgentPresence.test.tsx` and `presenceState.test.ts` (a worker queued, a worker asking, an open question).

### What this does not prove

- **Not the lab VM.** The run through the operator's Chrome on the lab VM is still owed, for Task 1 and Task 2.
- **No real model.** The turns are the golden captured frames. A real run's length and a real worker were not watched.
- **Reduced motion off.** The screenshots were taken with reduced motion on, so the breathing and the dot's pulse were not photographed.
