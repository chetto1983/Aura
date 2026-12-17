# Aura's avatar, plan 1: voice overlay and chat presence — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The voice overlay shows Aura's pose for the voice phase, with a halo that swells with the microphone. Then the chat shows Aura's face and the agent's state at the left of its toolbar row.

**Architecture:**
- **Poses.** The poses are WebP stills, cut from the operator's sheet by a PhotoCraft script, and imported as ES modules.
- **Component.** One presentational component, `AuraAvatar`, stacks the shipped poses and shows one.
- **Motion and halo.** CSS animates it per pose. The voice stage around it carries the level.

**Tech Stack:** React 19, TypeScript, Vite, CSS (`web/src/styles/`), vitest with jsdom, Playwright (`web/e2e`), headless PhotoCraft 0.24.6 and Pillow for the asset build.

**Spec:** `docs/superpowers/specs/2026-12-17-aura-avatar-design.md`.

## Global Constraints

- **No new strings in Task 1.** The avatar is `aria-hidden`, and the status line already speaks the phase.
- **Reduced motion.** Every animation sits under `@media (prefers-reduced-motion: no-preference)`.
- **Tokens only.** Colours come from theme tokens (`--color-ring`, `--color-danger`, `--color-accent`), never fixed values.
- **Assets.** A task ships only the poses it renders. Their source and build script live in `public/brand/src/avatar/`.
- **File size and dead code.** Every file is ≤ 600 LOC. `VoiceOrb` is deleted with its test and CSS.
- **Where tests run.**
  - The touched specs: `npx vitest run <files>`.
  - Then once per task: `npm run typecheck`, `npm run lint`, `npm run format:check` and `npx knip`.
  - The voice e2e spec runs with Playwright.
  - `npm run build` writes `internal/webui/dist`, which is committed with the task.
- **Live checks.**
  - Each task goes on the lab VM with `scripts/lab_vm_deploy.sh aura`, with no push. The push happens once, at plan end.
  - The check drives the operator's Chrome with Claude in Chrome.
  - The run's file is `docs/superpowers/verification/2026-12-17-aura-avatar.md`.
  - After each task's E2E, stop for the operator.
- **Models.** Nothing here is risky (no gateway, approvals or concurrency). Implementers and reviews run on `sonnet`.

## Review Focus

- **A non-finite or out-of-range level.** The halo scale stays within 1..1.28, and nothing throws. *Test in Task 1:* `clamps the level onto the stage and survives a non-finite sample`.
- **A pose change.** No image is fetched at the switch: every shipped pose is already in the DOM, and exactly one is visible. *Test in Task 1:* `renders every shipped pose and shows only the current one`.
- **Assistive tech.** The avatar and its images stay out of the accessibility tree. *Test in Task 1:* `hides the avatar from assistive tech`.

## Decisions taken while writing this plan

- **ES-module imports, not `public/avatar/`.** Vite hashes them and the PWA plugin precaches them with the bundle. `publicAssetEntries` would skip a sub-folder of `public/`.
- **The halo belongs to the voice stage, not to `AuraAvatar`.** The chat presence has no microphone level, so the avatar stays reusable without a prop it would ignore.

## File structure

| File | Task | What |
|---|---|---|
| `public/brand/src/avatar/{sheet.webp,poses.json,build.py,README.md}` | 1 | Source sheet and the reproducible cut |
| `web/src/chat/avatar/poses/*.webp` | 1, 2 | Shipped poses |
| `web/src/chat/avatar/AuraAvatar.tsx` | 1 | Stacked poses, `data-pose` |
| `web/src/chat/avatar/AuraAvatar.test.tsx` | 1 | Component contract |
| `web/src/styles/avatar.css` | 1 | Motion per pose, crossfade |
| `web/src/styles/voice.css` | 1 | The orb's CSS becomes the voice stage and its halo |
| `web/src/chat/voice/VoiceOverlay.tsx` | 1 | Stage with `AuraAvatar` in place of `VoiceOrb` |
| `web/src/chat/voice/VoiceStage.tsx`, `VoiceStage.test.tsx` | 1 | Level clamp and the halo carrier |
| `web/src/chat/voice/VoiceOrb.tsx`, `VoiceOrb.test.tsx` | 1 | Deleted |
| `web/e2e/voice.spec.ts` | 1 | `voice-orb` → `voice-stage` |

## Task 1: Aura in the voice overlay

- [x] **Assets.**
  - Copy the sheet, `poses.json` and `build.py` into `public/brand/src/avatar/`, with a README giving the command.
  - Run the build.
  - Commit the six voice poses (idle, listening, transcribing, thinking, speaking, error) to `web/src/chat/avatar/poses/`.
- [x] **Failing tests first.**
  - `AuraAvatar.test.tsx`:
    - renders every shipped pose and shows only the current one;
    - publishes `data-pose`;
    - hides the avatar from assistive tech.
  - `VoiceStage.test.tsx`:
    - clamps the level onto the stage and survives a non-finite sample;
    - publishes the phase.
  - Run them to see them fail.
- [x] **Implement.**
  - Write `AuraAvatar`, `VoiceStage`, `avatar.css`, and the voice stage and halo in `voice.css`.
  - Wire `VoiceOverlay`, then delete `VoiceOrb` and its test.
- [x] **Run the checks.** The touched vitest specs, then typecheck, lint, format and knip, then the voice e2e spec, then `npm run build`.
  - 2026-12-17, in the cloud session:
    - green: vitest (`src/chat/avatar`, `src/chat/voice`: 14 files, 107 tests), typecheck, lint, prettier, knip, `npm run build`, and `go test -race ./internal/webui/`;
    - the voice e2e spec, run later the same day on a local compose stack: 10 passed on `chrome` and `mobile-chrome` (verification file, Task 1).
  - A Vite harness screenshotted every phase in both themes, at 600 and 393 px, with reduced motion emulated. Under reduced motion the figure has no animation; with motion on, speaking runs `aura-avatar-bob`.
- [x] **Commit.** One atomic commit, `internal/webui/dist` included.
- [ ] **Live run on the lab VM.**
  - Deploy with `bash scripts/lab_vm_deploy.sh aura`.
  - Open voice mode in the operator's Chrome through Claude in Chrome, and drive listening → transcribing → thinking → speaking.
  - Check the halo swells with the voice in both themes and at phone width.
  - Check the figure is still with reduced motion emulated.
  - Write the verification file.
- [ ] **Stop for the operator.** Collect the three open decisions of the spec for Task 2.

## Task 2: chat presence (outline; detailed after Task 1's stop)

- Read LibreChat and Hermes first (spec, section "LibreChat / Hermes"), and record the commit read.
- Ship the six remaining poses, and face-centred head crops for the disc.
- Derive the agent state from run status, pending approvals, pending input and swarm worker status. Then add the presence to the chat toolbar row, and `WorkingLine` per the operator's decision.
- Add new strings for the state lines in English and Italian (Italian uses "tu").
- Live run on the lab VM, then stop. Push at plan end.
