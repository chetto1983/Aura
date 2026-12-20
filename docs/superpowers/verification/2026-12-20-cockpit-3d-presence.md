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
- **Task 2:** the "Anima Aura" switch is not built yet.
