# Aura in 3D at the top of the chat — live check on the lab VM (2026-12-20)

**Plan:** `docs/superpowers/plans/2026-12-20-cockpit-3d-presence.md`, Task 1.

**Commits:**
- 01f32ddd8: the 3D disc at the centre of the header, which is also the Activity button.
- 5ab4d9c08: phone layout fix.
- aab299a0f: the dist built from a clean archive of 5ab4d9c08.

**Deploy:** `bash scripts/lab_vm_deploy.sh aura`. The VM reported `aura health=healthy image=aura:lab-aab299a0f`.

**Driven with:** Claude in Chrome on https://192.168.101.158/, in the operator's signed-in Chrome, desktop window 1920 px.

## What was measured

A logger sampled the disc every 250 ms. For each sample it recorded:
- the front layer's video;
- `paused` and `loop`;
- the opacity of both layers;
- the `role="status"` text.

**Turn 1: a plain reply** (`[aura-misura] Rispondi solo con la parola "ok".`)

| t (s) | Front video | Layers | Status |
|---|---|---|---|
| 0.26 | idle, paused | 1/0 | |
| 8.27 → 8.51 | working | 1/0 → 0/1 | |
| 11.01 → 11.26 | success | 0.85/0.15 → 1/0 | |
| 12.50 → 12.76 | idle, loop=false | crossfade | |
| 16.50 | idle, paused at 0.0 | | |

- The success beat lasted 1.5 s, against `BEAT_MS` 1600.
- Idle played once (4 s), then rested on its poster frame.

**Turn 2: an approval card** (`[aura-misura]` mail to test@example.com, declined)

| t (s) | Front video | Status |
|---|---|---|
| 1.52 | idle | "Sto lavorando…" |
| 1.76 → 2.01 | working | crossfades in once the layer plays (≤ 250 ms behind the status) |
| 5.51 → 5.76 | success | "Fatto" |
| 6.25 → 6.50 | awaiting-approval | "Aspetto la tua approvazione" |
| 23.25 | after **Rifiuta** | "Sto lavorando…" |
| 23.51 | working | |
| 25.26 | success | |
| 26.75 → 27.00 | idle | "Disponibile" |
| 31.00 | idle, paused | |

- The card showed every argument: to, subject, body.
- The agent declined it with **Rifiuta**, the card's explicit button. Nothing was sent.

**Accessibility, desktop**
- `role="status"` is `sr-only`. In idle it reads "Disponibile". The visible "Aura" is `aria-hidden`.
- The disc is a `<button aria-label="Attività">`.
- Clicking it set `aria-pressed` to false and closed the panel ("Vedi tutte le attività" gone). Clicking again set it to true and reopened the panel.

**Phone, 356 px viewport** (a same-origin iframe 360 px wide, because Chrome kept the window maximized)
- The disc is at x 157–199.
- The right controls are at x 205–344 (Voice, Share, Artifacts), 6 px clear of the disc.
- The line "Aura" sits on its own row underneath, at y 120–134.
- `scrollWidth` 356 equals the viewport width.

**Size:** the disc measured 54.25 px wide at desktop. It is 3.5 rem, and the cockpit's root font is 15.5 px. The spec's "56 px" assumed a 16 px root.

## Found

- **A "Fatto" beat appears before an approval card** (turn 2, t 5.51–6.25, about 0.7 s).
  - `derivePresenceState` shows success when the planning step ends, then awaiting-approval when the card arrives.
  - The logic predates this plan (#385) and is unchanged. The 3D loop makes the short celebration easier to notice than the 2D pose did.
  - It is not fixed here; it goes to the operator.

## What this does NOT prove

- **Phone, long lines:** at 360 px only the idle line was measured live. The longest Italian and English lines (approval, question, working with elapsed time) were measured on a local harness during fix round 1, not on the VM.
- **States not driven live:** needs-input, queued and error.
- **Reduced motion:** `prefers-reduced-motion` was covered by unit tests only.
- **Browsers:** no Safari or iOS run, so the H.264 playback there is unmeasured.
- **Idle at rest:** it shows frame 0 of the MP4, not the WebP poster. The two come from the same render frame, but they were not compared pixel by pixel.

# Task 2 — live check on the lab VM (2026-12-20)

**Commits:**
- daec2e8b3: no success beat when a run parks on an approval.
- 911d34f68: the "Anima Aura" switch.
- 1bdc26021: the dist built from a clean archive of 911d34f68.

**Deploy:** `bash scripts/lab_vm_deploy.sh aura`, which reported `aura health=healthy image=aura:lab-1bdc26021`.

**Driven with:** Claude in Chrome. The disc was sampled every 100 ms.

## Approval card, after the fix

The turn was an `[aura-misura]` mail to test@example.com, declined with **Rifiuta**. Nothing was sent.

| t (s) | Front video | Status |
|---|---|---|
| 7.81 → 8.20 | working | "Sto lavorando…" |
| 12.32 → 12.61 | idle | "Disponibile" (the run parked: no beat) |
| 13.01 → 13.30 | awaiting-approval | "Aspetto la tua approvazione" |
| 33.00 | working | after Rifiuta |
| 34.80 | success | "Fatto": the run really ended |
| 36.40 → 40.40 | idle | played once, then paused |

- The "Fatto" beat before the card is gone.
- In its place there is a **0.7 s idle** ("Disponibile") between the parked end of the stream and the approval query's answer. This is reported to the operator.

## Anima Aura

**Switching it off.** Impostazioni → Il tuo profilo → "Anima Aura" switch.
- `aura.animate` became `off` and `aria-checked` became `false`.

**After a full reload, with a turn.**
- Both layers had no `src`.
- The posters followed the state: idle → working → success → idle.
- Every sample was paused.

**Switching it back on.**
- In the same tab, without a reload, `aura.animate` became `on` and both layers got `idle-*.mp4`.
- The operator's setting is restored to on.

## What the Task 2 run does NOT prove

- **Other tabs:** they were not checked; the `storage` event is optional by design.
- **The 0.7 s idle** before the card is measured, not fixed.
- **Parked questions** (ask_user) were not driven. They also end in an interrupt, so they get no beat by the same rule.

# Task 3 — live check on the lab VM (2026-12-20)

**Commits:**
- 8b90bcf9b: hold `working` while a parked run waits for its card.
- f279b1108: the sweep of the minor findings.
- 4e162fc8d: dist built from a clean archive of 48b9126b0.

**Deploy:** `bash scripts/lab_vm_deploy.sh aura`, reported as `aura health=healthy image=aura:lab-4e162fc8d`. The image also carries aura-c9's 0d78265fa and migration 0185, with their agreement.

## Approval card, after the hold

The turn was an `[aura-misura]` mail to test@example.com, declined with **Rifiuta**. Nothing was sent. The disc was sampled every 100 ms.

| t (s) | Front video | Status |
|---|---|---|
| 9.61 | working | "Sto lavorando…" |
| 16.70 → 16.81 | working → awaiting-approval | "Aspetto la tua approvazione". There is no idle frame in between. |
| 30.90 | working | after Rifiuta |
| 32.70 | success | "Fatto" |
| 34.30 → 38.30 | idle | played once, then paused |

The 0.7 s idle measured after Task 2 is gone.

## Header width (same-origin iframe)

| Viewport | Disc x | First control x | scrollWidth |
|---|---|---|---|
| 390 | 174–216 | 239 | 390 |
| 360 | 159–201 | 209 | 360 |
| 300 | 139–181 | **169** (overlap) | **320** |

- At 360 and 390 the disc and the controls stay clear of each other.
- **Corrected 2026-12-20 (final review I1):** the "300" row is the 320 px layout, because `body { min-width: 320px }` (`atmosphere.css:17`); the 320 `scrollWidth` is that minimum, not a header overflow, and `min-w-0` could not help. The overlap was real (three 44 px buttons spill out of a 123 px track). Below 360 the right column now takes its content width; measured in Chrome on a harness of the real row, the disc ends at 164 and the voice button starts at 168, with `scrollWidth` equal to the viewport. The disc is 18 px off centre there; at 360 and 390 nothing moved. This does not prove widths between 320 and 359 on a real phone.

## What the Task 3 run does NOT prove

- **The 360 px Playwright spec** (`web/e2e/displays.spec.ts`) has not run yet; CI runs it on the push.
- **A parked question** (ask_user) was not driven.
- **The 5 s fallback** for a card that never arrives is covered by unit tests only.

# Final-review fix wave — live check on the lab VM (2026-12-20)

**Commits:**
- 6ba3b39e0, which fixes the final-review findings:
  - I1: the 320 px overlap.
  - I2: the #385 e2e test still asserted the old row.
  - The thread-scoped parked hold.
  - AuraLoop now fronts a layer by its state.
- 2ddbb6ac2, the dist built from a clean archive of 217f0d7b2. Its web tree is the same as 6ba3b39e0's.

**Deploy:** `bash scripts/lab_vm_deploy.sh aura`, which reported `aura health=healthy image=aura:lab-2ddbb6ac2`.

**e2e run.** `web/e2e/displays.spec.ts` ran against the VM through an SSH tunnel to `127.0.0.1:9080`, signed in with the operator's account.
- The VM's real "Update available" dialog covers the page. The first run failed 18 of 24 tests on that dialog, including tests unrelated to the header.
- A throwaway copy of the spec, which stubs `**/api/system/update` with `{"managed":false}` and was deleted afterwards, passed **24/24** on `chrome` and `mobile-chrome` (47 s). The 24 include:
  - the rewritten #385 test, "a phone header keeps Aura's face and state whole beside a busy team";
  - the 320 px and 360 px tests that keep Aura clear of every control with no sideways scroll.
- The two Authula sessions the runs opened (ip 172.19.0.1) were deleted afterwards.

**Header at 320 px** (the cockpit's `body` minimum; the earlier "300" row was this layout). Measured on the harness during the fix:
- the disc is at x 120–164;
- the first control starts at x 168;
- `scrollWidth` equals the viewport width.

Below 360 px the disc sits 18 px off centre, by design. From 360 px up the layout is unchanged.

## What the fix-wave run does NOT prove

- **Calm Prism screenshots:** the calm-prism baselines (`web/e2e/__screenshots__`) were not run here. The header change will turn them red in CI, and they are rebaselined from the runner's renders, as in e71160634.
- **The real update dialog:** the spec passes only with the update API stubbed. With an update pending on the VM, the real dialog still covers the page.
