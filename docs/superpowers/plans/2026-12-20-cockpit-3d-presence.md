# Aura in 3D at the top of the chat — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the 2D presence disc at the left of the chat toolbar with the 3D Aura loop at the centre of the chat header. A switch stops the motion, and the disc becomes the Activity panel's button once that panel exists.

**Architecture:**
- **The player.** `AuraLoop` is a two-layer `<video>` player keyed by the existing `PresenceState`. `derivePresenceState` and `useThreadRun` are untouched.
- **The presence.** `AgentPresence` becomes a column (disc, then line) in a three-zone grid row in `ChatWorkspaceControls`.
- **The switch.** "Anima Aura" is a localStorage setting exposed through `useSyncExternalStore`.

**Tech Stack:** React 19, TypeScript, Vite assets, Tailwind and plain CSS in `web/src/styles/`, vitest with Testing Library, react-i18next, Python and Pillow (asset cut, outside the bundle).

**Spec:** `docs/superpowers/specs/2026-12-20-cockpit-3d-presence-design.md`, approved by the operator on 2026-12-20. Read its "Builder check" section: its answers are binding here.

## Global Constraints

- **Loops.** `D:\tmp\aura3d\renders\square_v2_mp4\<state>.crema.mp4`: opaque H.264, 480×480, 4 s. The seven states are `idle`, `working`, `awaiting-approval`, `needs-input`, `queued`, `success` and `error`.
- **Posters.** Frame 0 of `D:\tmp\aura3d\renders\square_v2_rgb\crema\<state>\f_0000.png`, as a 480 px WebP at quality 82.
- **Disc.**
  - 56 px from `md` up, 44 px below.
  - Loop scaled `1.5` about `50% 48%`.
  - Cream backdrop in both themes.
- **Crossfade.** 250 ms, starting once the incoming layer fires `playing`.
- **Idle.** Plays its loop once per transition into idle, then rests on its poster. Every other state loops while it lasts.
- **Still.** Under `prefers-reduced-motion: reduce`, or with `aura.animate` = `off`, posters only and no video plays.
- **Words.**
  - `role="status"` always holds the state's words (`chat.presence.*`, idle included).
  - In idle that text is visually hidden, and the visible line is `chat.presence.name` with `aria-hidden`.
- **Files and tests.**
  - Every file ≤ 600 LOC. `AppShell.tsx` is at 585, and this plan does not add lines to it.
  - Web tests run on the Windows host from `D:\Aura\web`, touched spec files only: `npx vitest run <files>`.
- **Lab VM.** Each task closes after `bash scripts/lab_vm_deploy.sh aura` and a check with Claude in Chrome, then a stop with the operator. The push happens once, after Task 2.
- **Shared file.** Before editing `web/src/shell/ChatWorkspaceControls.tsx`, message the session "Idee di design da CopilotKit/OpenBot" (the Activity panel). Never edit it in parallel with them.
  - On 2026-12-20 their Task 1 started first. It adds `activityActive` and `onActivityToggle` to ChatWorkspaceControls and a minimal icon button.
  - This plan's Task 1 starts only after their commit lands (they send the SHA). It is built on top of that commit, so it moves the props onto the disc and removes their icon button.

## Review Focus

- **A state that flips back before the incoming layer plays** (working → idle within 100 ms). The player must end on the latest state, with no stale layer left showing. Covered by `AuraLoop` test `latest state wins a race`.
- **A video that fails to load** (404, or a codec missing in the browser). The disc must keep showing the state's poster, never an empty circle. Covered by `AuraLoop` test `error keeps the poster`.
- **Switching "Anima Aura" while a loop runs.** It stops at once in the same tab, without a reload. Covered by the `useAnimateAura` test `same-tab update` and the `AuraLoop` test `stops when animate turns off`.
- **A narrow phone (360 px).** The row must not overflow: the disc is 44 px and the right-hand controls keep their place. Covered by the Task 1 E2E phone check.
- **A screen reader across a turn.** It hears the state's words and never "Aura". Covered by the `AgentPresence` test `idle status says Disponibile`.

---

### Task 1: The 3D disc at the centre of the header

**Files:**
- Create: `web/scripts/cut-presence-posters.py`, a one-off cutter documented in its header.
- Create: `web/src/chat/avatar/loops/<state>.mp4` and `<state>.webp` (7 of each).
- Create: `web/src/chat/avatar/loops/index.ts`
- Create: `web/src/chat/avatar/AuraLoop.tsx` and `web/src/chat/avatar/AuraLoop.test.tsx`
- Create: `web/src/styles/aura-loop.css`, imported in `web/src/styles/index.css` next to `presence.css`.
- Modify: `web/src/chat/presence/AgentPresence.tsx`, `web/src/chat/presence/AgentPresence.test.tsx`
- Modify: `web/src/shell/ChatWorkspaceControls.tsx` (the three-zone grid), `web/src/styles/presence.css`
- Modify: `web/src/chat/avatar/AuraAvatar.tsx`, `AuraAvatar.test.tsx`, `poses.ts`, `avatar.css`. Remove `crop`, `heads.json` and the head-square CSS, now dead. `PRESENCE_POSES` loses its last caller, so remove it too if nothing else imports it (grep first).

**Interfaces:**
- Produces:
  - `AuraLoop({ state: PresenceState, size: 'md' | 'sm', still?: boolean }): JSX.Element`. `still` defaults to `false`; Task 2 feeds it.
  - `PRESENCE_LOOPS: Readonly<Record<PresenceState, { video: string; poster: string }>>` from `loops/index.ts`.

- [x] **Step 1: Cut the assets.**
  - Write `web/scripts/cut-presence-posters.py <spike-dir> <out-dir>`. It copies `<state>.crema.mp4` to `<state>.mp4`, and saves frame 0 as a WebP (480 px, q82, method 6), the same logic as the site's `_tools/site-media.py`.
  - Run it into `web/src/chat/avatar/loops/`.
  - Expected: 14 files; the MP4s 134–171 KB and the WebPs about 9 KB.
- [x] **Step 2: Write the failing `AuraLoop` tests** in `AuraLoop.test.tsx`.
  - Stub `HTMLMediaElement.prototype.play` to resolve, and fire `playing` and `ended` by hand.

  ```tsx
  it('shows the state poster first', /* render idle → one <video> has poster === PRESENCE_LOOPS.idle.poster */);
  it('loops every state but idle', /* working → video.loop === true; idle → video.loop === false */);
  it('idle rests on its poster after one play', /* idle, fire ended → video paused, poster shown, no replay */);
  it('crossfades once the next layer plays', /* rerender working → back layer gets src working.mp4; after firing playing on it: data-front flips to it */);
  it('latest state wins a race', /* rerender working, then idle before playing fires → the front ends as idle, and no layer still holds working */);
  it('error keeps the poster', /* fire error on the incoming layer → its poster stays visible, data-front unchanged or moved to it, never empty */);
  it('still shows posters and never plays', /* still=true → play() never called, no src set */);
  it('stops when still turns on', /* playing working, rerender still=true → pause() called */);
  ```

- [x] **Step 3: Run them.**
  - Run: `cd D:\Aura\web; npx vitest run src/chat/avatar/AuraLoop.test.tsx`
  - Expected: FAIL, "Cannot find module './AuraLoop'".
- [x] **Step 4: Implement `AuraLoop` and `loops/index.ts`.**
  - **Layers.** Two layers with a `data-front` marker. A state change loads the back layer (`poster`, then `src`, then `play()`), and on its `playing` event marks it front. The CSS gives the front layer `opacity: 1` and the back `0`, with `transition: opacity 250ms linear`.
  - **Idle.** `loop={state !== 'idle'}`. On `ended` in idle, pause and keep the poster.
  - **Still.** `still` (or `matchMedia('(prefers-reduced-motion: reduce)')`) means no `src` at all, only the poster.
  - **Visuals.** Box size from `size` (56 / 44 px) and the zoom in `aura-loop.css`.
  - **Header comment.** Cite the spec and Muse's two layers.
- [x] **Step 5: Run the tests.** The same command. Expected: PASS (8).
- [x] **Step 6: Write the failing `AgentPresence` tests** (rewrite the pose and crop assertions in `AgentPresence.test.tsx`).

  ```tsx
  it('idle status says Disponibile and shows the name', /* role=status textContent === 'Disponibile' (visually hidden class), visible text 'Aura' with aria-hidden */);
  it('working shows its words and the elapsed time', /* existing assertion, kept */);
  it('renders the 3D loop of the state', /* data-state on the presence; AuraLoop poster === PRESENCE_LOOPS[state].poster */);
  ```

  Keep the existing ranking tests: they test the state, not the drawing.
- [x] **Step 7: Run them.** Run: `npx vitest run src/chat/presence/AgentPresence.test.tsx`. Expected: FAIL on the new assertions.
- [x] **Step 8: Implement.** If the panel's commit is in, this step also does Task 2's button part: the disc gets `activityActive` and `onActivityToggle`, and the panel's icon button goes. Its test, `is a button only with both activity props`, then moves here from Task 2.
  - **`AgentPresence`.** A column: `AuraLoop`, then the line. Status words go in `role="status"`, which is visually hidden in idle. The visible name is shown in idle with `aria-hidden`.
  - **`ChatWorkspaceControls`.** A grid `minmax(0,1fr) auto minmax(0,1fr)`: the workers on the left, the presence in the centre, the controls on the right.
  - **`presence.css`.** Keep the dot colours.
  - **Dead code.** Remove `crop`, `heads.json` and the head CSS, and rewrite the `AuraAvatar.test.tsx` crop assertions, with the reason in the commit body.
- [x] **Step 9: Run the touched specs.**
  - Run: `npx vitest run src/chat/avatar src/chat/presence src/shell`, then `npm run typecheck`, `npm run lint` and `npx knip`.
  - Expected: all green.
- [x] **Step 10: Commit.** `Put the 3D Aura at the centre of the chat header`, with a body naming the removed 2D head crop and why its tests changed.
- [x] **Step 11: E2E on the lab VM.**
  - Run `bash scripts/lab_vm_deploy.sh aura`.
  - In Claude in Chrome, on the VM cockpit:
    - send a chat turn and log the video swaps every 250 ms, as done on Muse (`document.querySelectorAll('.aura-loop video')`);
    - expect idle → working → success → idle with no empty frame;
    - ask for something that raises an `[aura-misura]` approval card → awaiting-approval, then decline it;
    - check a 360 px window for overflow.
  - Write `docs/superpowers/verification/2026-12-2x-cockpit-3d-presence.md`.
  - **Stop and review it with the operator.**

### Task 2: "Anima Aura", and the disc as the Activity button

**Files:**
- Create: `web/src/theme/animate.ts` and `web/src/theme/animate.test.ts`
- Modify: `web/src/settings/ProfilePanel.tsx` (a new small section with the `components/ui/switch.tsx` switch) and `web/src/i18n/resources.profile.ts` (IT and EN)
- Modify: `web/src/chat/presence/AgentPresence.tsx` (`still`, and an optional button)
- Modify: `web/src/shell/ChatWorkspaceControls.tsx` (optional `activityActive` and `onActivityToggle`), after messaging the panel's session
- Modify: `web/src/i18n/resources.presence.ts`. If the panel has not landed, add `activity.toggleAria` here or where that plan puts it; ask its session.

**Interfaces:**
- Consumes: `AuraLoop({ state, size, still })` from Task 1.
- Produces:
  - `getAnimate(): boolean`
  - `setAnimate(on: boolean): void`
  - `useAnimateAura(): boolean`
  - The key is `ANIMATE_STORAGE_KEY = 'aura.animate'`, with values `'on' | 'off'`.

- [x] **Step 1: Write the failing tests.**

  ```ts
  it('defaults to on', () => expect(getAnimate()).toBe(true));
  it('persists off', () => { setAnimate(false); expect(localStorage.getItem('aura.animate')).toBe('off'); expect(getAnimate()).toBe(false); });
  it('survives a storage that throws', /* stub getItem to throw → getAnimate() === true */);
  it('same-tab update', /* renderHook(useAnimateAura) → true; act(() => setAnimate(false)) → false, no storage event fired */);
  ```

  `AgentPresence.test.tsx`:

  ```tsx
  it('stills the disc when Anima Aura is off', /* setAnimate(false) → AuraLoop gets still, so no video has src */);
  it('is a button only with both activity props', /* without props: no role=button; with activityActive=false + onActivityToggle: button named 'Attività', aria-pressed=false, click calls the toggle */);
  ```

- [x] **Step 2: Run them.**
  - Run: `npx vitest run src/theme/animate.test.ts src/chat/presence/AgentPresence.test.tsx`
  - Expected: FAIL.
- [x] **Step 3: Implement.**
  - **`animate.ts`.** Same shape as `applyTheme.ts` (try/catch read, default on). Add a module-level listener `Set`, which `setAnimate` notifies, and `useAnimateAura = useSyncExternalStore(subscribe, getAnimate)`.
  - **`ProfilePanel`.** A section "Anima Aura" / "Animate Aura", with one line: "Ferma le animazioni di Aura nella chat." / "Stops Aura's animations in the chat.", and the switch.
  - **`AgentPresence`.** `still = !useAnimateAura()`. With both activity props, wrap the disc in `<button type="button" aria-label={t('activity.toggleAria')} aria-pressed={activityActive}>`.
  - **`ChatWorkspaceControls`.** Pass the props through. If the panel already added its own icon button, remove it here (the spec's "whichever lands first" rule).
- [x] **Step 4: Run the touched specs and the gates.**
  - Run: `npx vitest run src/theme src/chat/presence src/settings`, then `npm run typecheck`, `npm run lint` and `npx knip`.
  - Expected: all green.
- [x] **Step 5: Commit.** `Let the operator still Aura, and open the Activity panel from her face`. Or `Let the operator still Aura` if the panel is not there yet.
- [x] **Step 6: E2E on the lab VM.**
  - Run `bash scripts/lab_vm_deploy.sh aura`, then check in Claude in Chrome:
    - with Anima Aura off, a turn plays no video;
    - after a reload it is still off;
    - back on, the loops return;
    - if the panel exists, the disc opens and closes it, and `aria-pressed` follows.
  - Update the verification file, and stop with the operator.
- [x] **Step 7: Push.**
  - Run a final whole-branch review first.
  - Then push from WSL with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks push origin master`, and check CI on the pushed SHA.
  - This push also carries the site plan's unpushed master commits (README, the Fraunces licence, its verification file), which the operator held on 2026-12-20.

## Decisions taken while executing

**Plan rulings:**
- **`AuraLoop` takes no `size` prop.** The disc is 56 px from `md` up and 44 px below, set by a media query in `aura-loop.css`, because a prop cannot follow the viewport. The cockpit's 15.5 px root makes it 54 px.
- **A video that fails to load still fronts its layer**, with the new state's poster and no playback.
- **The controller rebuilt `internal/webui/dist` from a clean `git archive` before each VM deploy.** Implementers never ran `npm run build` in the tree they shared with the Activity-panel and PIM-removal sessions.
- **Task 1 started before the Activity panel's commit (5286e54e7) landed**, and finished on top of it. The disc took over its `activityActive`/`onActivityToggle` props, and its `ActivityToggle` was deleted. So Task 2 shipped only "Anima Aura".

**Added by the operator:**
- **Task 2: no success beat before an approval card.** The operator: "sistema il Fatto".
- **Task 3: hold `working` while a run is parked.** The operator: "togli il riposo". The hold has a 5 s cap and is scoped to its thread.
- **Task 3: sweep the review minors.**
- **The 320 px header.** The operator: "sistema anche i 300 px". Below 360 px the right column takes its content width, so the disc sits 18 px off centre and stays clear of the controls.

**Push:**
- **The first push, of 6ba3b39e0, was refused by the pre-push web gate.** The cause was Prettier on another session's file. The fix lands with that session's Task 4, which pushes everything together.
- **The Calm Prism baselines are rebaselined from the CI runner's renders after the push.**
