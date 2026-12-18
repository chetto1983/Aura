# Aura's avatar: a face for the agent's state

Date: 2026-12-17. Status: approved by the operator for Plan 1 Task 1 (voice overlay), 2026-12-17.
The chat presence (Task 2) waits for the operator's three decisions listed under "Open". LibreChat
and Hermes were read for it on 2026-12-18.

## Why

The operator (2026-12-17) asked to integrate the avatar package
(`Pacchetto_integrazione_avatar_Aura_corretto_1.zip`), taking Meta's Muse app as the model: an
avatar that shows who is working and in what state. The package was not usable as delivered:

- **Backgrounds.** Its 12 poses had opaque dark backgrounds.
- **Video.** Its 3 mp4 clips (27 MB with audio) would sit in the embedded `internal/webui/dist`.
- **A false claim.** Its "halo swell" scaled the whole image.
- **Missing pieces.** It had no tests.

The operator then supplied a 12-pose sheet on flat magenta (1424×1584). The poses in this spec are
cut from that sheet.

Today the voice overlay draws `VoiceOrb` (`web/src/chat/voice/VoiceOrb.tsx`): a circle with a
Lucide glyph per phase. The chat shows no agent state outside the `WorkingLine` sweep
(`web/src/chat/WorkingLine.tsx`).

## Goals

1. **Voice overlay (Plan 1, Task 1).** The overlay shows Aura's pose for the voice phase instead of
   the orb. The live microphone level swells a halo behind it, not the figure.
2. **Chat presence (Plan 1, Task 2).** A 44 px disc with Aura's face, the name and a one-line state
   sits at the left of the chat toolbar row. It shows the agent's derived state (working,
   awaiting approval, needs input, done, error).
3. **Motion without video.** The figure breathes, sways and bobs per phase in CSS. It is still under
   `prefers-reduced-motion: reduce`.

## Non-goals

- **No real-time 3D.** A Blender spike on 2026-12-17 rigged and animated a scripted model and ran it
  in three.js. Its quality is below the 2D render, which a 3D artist would have to close.
  - **Measured:** 175 KB GLB with Draco, 160 KB gzip of three.js, 15 draw calls, 44.7k triangles,
    21.5 fps under software WebGL.
  - **Not measured:** fps on a real GPU.
  - **Status:** shelved as an asset to commission, not as code.
- **No generated video avatar.** This is Muse's approach: an audio-driven diffusion transformer on
  GB200 servers. It does not fit a self-hosted Aura.
- **No lip sync.** The stills have one mouth per pose.

## Anti-goals

- **Not the brand mark.** The avatar never replaces `BrandMark` or the logotype
  (`2026-12-10-brand-ponte-design.md`: no raster logo).
- **Not information by itself.** At 44 px the state is carried by the words and the status dot.
  The pose is character. The FigCraft board of 2026-12-17 showed that only four expressions are
  distinguishable at that size.
- **Not decoration for screen readers.** The avatar is `aria-hidden`. The overlay's `role="status"`
  line already speaks the phase.

## Approaches (operator chose A, 2026-12-17)

| | Approach | Weight | Verdict |
|---|---|---|---|
| A | Stills per pose with CSS motion and a crossfade between poses | 6 poses × ~12 KB in Task 1 | Chosen. Ships now, costs nothing at rest |
| B | Rive state machine (the Duolingo pattern) | tens of KB | Needs the character redrawn in vector by a Rive animator. The vector redraw tried on 2026-12-16 was rejected |
| C | glTF with three.js (spike above) | ~335 KB, plus the Draco decoder | Pipeline proven; model quality is the gap |
| D | Video loops per state (the package) | MBs per state | Too heavy for the embedded dist. Alpha video needs a second codec for Safari |

## Ecosystem search (2026-12-17)

Queries:
- "Meta Muse app avatar 3D animated how it was made rig real-time"
- "Rive state machine animated AI assistant mascot character lip sync production 2026"

Candidates:

| Candidate | Licence | What it covers | Verdict |
|---|---|---|---|
| Meta Muse Realtime Avatar (research.meta.ai, "bringing your muse to life") | proprietary | The model: a generated video avatar, served on GB200 | Left: hosted model, not a component |
| Rive runtime with a state machine | MIT runtime, proprietary editor | Mascots with inputs for state and mouth | Left: needs a Rive-authored character (approach B) |
| three.js with `GLTFLoader` and `AnimationMixer` | MIT | Rigged glTF clips with crossfade and morph targets | Proven in the spike, shelved (approach C) |

No package ships a state-driven avatar component for a React chat that takes still poses. What
Task 1 needs is about 60 lines of component and CSS.

## LibreChat / Hermes

Read on 2026-12-18 from shallow clones: LibreChat at `b3701195f` (2026-12-15), Hermes Agent at
`5b65d74cc` (2026-12-18). Task 1 needed no reading: it swaps the decoration inside an existing
overlay. Task 2 adds a new surface, an agent-state presence in the chat, so the questions were how
each one shows who the agent is and what it is doing.

### LibreChat

- **Identity is static and lives apart from state.**
  - The agent's avatar is a 40 px disc centred above its name only on an empty chat
    (`client/src/components/Chat/Landing.tsx`).
  - Each answer carries a still 28.8 px icon (`packages/chat/src/components/icons/MessageIcon.tsx`).
  - The header's left cluster holds the model selector, the agent's name in effect
    (`client/src/components/Chat/Header.tsx`). No avatar there moves with state.
- **Run state has one reader.**
  - The header's Session control derives the running, awaiting and failed counts once
    (`client/src/components/Chat/Session/Session.tsx`, `BackgroundTasks/useTasks.ts`): "the dot
    on the control and the rows in the rail cannot disagree".
  - The dot is warning-coloured on a failure and pulses only while something runs, with
    `motion-reduce:animate-none`.
  - The `aria-label` spells the counts out ("2 running; 1 pending").
- **The in-thread cue is short-lived.**
  - A 12 px dot breathes on opacity where the answer will appear, then goes at the first token
    (`packages/client/src/theme/parts.css`, `.result-thinking`; `packages/chat/src/components/EmptyText.tsx`).
  - It costs no React render per token: a CSS ancestor class drives it.
  - It stops under `prefers-reduced-motion`.

### Hermes Agent

- **A mascot with derived states, the closest precedent to Aura's.** Hermes has a "pet": a sprite
  in the TUI (`ui-tui/src/app/usePet.ts`) and a floating one in the desktop app
  (`apps/desktop/src/components/pet/`).
- **One rule maps activity to a pose** (`agent/pet/state.py`, `derive_pet_state`).
  - The TUI and the desktop mirror it "so all surfaces agree".
  - Priority, highest first: error, celebrate, just completed, awaiting input, tool running,
    reasoning, busy, idle.
  - Awaiting input outranks a tool in flight, "because the turn is paused on you".
- **Turn ends are beats, not states.**
  - `failed`, `wave` (a clean finish) and `jump` (every todo done) show for 1.6 s, then fall back
    to the derived state (`ui-tui/src/app/petFlashStore.ts`, `flashPet`).
- **Text and pose come from one source.** The desktop bubble's words are derived from the same
  state the sprite plays, "so it never drifts from the animation" (`pet-bubble.tsx`).
- **No double indicator.**
  - In the window, the bubble's status lines are off, because "the app itself is the surface".
  - In the TUI, the thinking face goes into the status widget instead of a second spinner
    (`agent/turn_iteration_prep.py`).
- **The pet never covers the transcript.** The TUI reserves a gutter for the floating pet, or
  bottom rows on a narrow terminal (`$petBox`).
- **The CLI spinner pairs a face with a verb and the elapsed seconds** (`agent/display.py`,
  `KawaiiSpinner`).
  - Faces come from two sets: thinking (a model call) and waiting (a tool).
  - Off a TTY it logs one line instead of animating.

### What Aura takes

- **One pure derive function, with Hermes's order.**
  - Error, then awaiting approval and needs input, above working, then idle.
  - It is fed from the state the cockpit already holds.
  - The pose and the state line both read it, so they cannot drift.
- **Success and error as beats.**
  - At the end of a run, success (and error, when the run itself failed) shows for a moment, then
    falls back.
  - This replaces holding a "success" pose until the next message.
- **One persistent working indicator per surface** (LibreChat's single reader, Hermes's in-window
  rule). This answers Open 3 for removing `WorkingLine` as a second indicator.
  - Its elapsed seconds move to the presence's state line, as Hermes's spinner carries them.
  - Otherwise they are lost.
- **Counts in the accessible name, motion off under reduced motion, pulse only while working.**
  These are LibreChat's rules, and they already match Task 1's.

### What Aura leaves

- **Random faces and verbs.** Hermes picks them for "a bit of life". Aura's state line names the
  state, so it stays testable and translatable (en, it).
- **A roaming or floating pet.** It would cover the thread. The toolbar slot adds no height.
- **LibreChat's still identity icon on every answer.** The one presence already says who is
  answering.
- **LibreChat's agent avatar only on the empty chat.** It is the Muse-centred option of Open 1, but
  a presence that vanishes once the chat starts cannot show the state, which is Task 2's point.

## Threat before defence

Nothing is gated, stored or sent. The avatar reads state the cockpit already has and draws local
images. There is no harm to contain, so no check is designed.

## Shape

### Assets

**Source.** The source lives in `public/brand/src/avatar/`, next to the VectorCraft brand sources:
- `sheet.webp`: the operator's magenta sheet;
- `poses.json`: the frame, and a crop and cell per pose;
- `build.py`: keys out the magenta and crops each pose with headless PhotoCraft (0.24.6), then
  encodes with Pillow and libwebp.

**Why Pillow encodes.** PhotoCraft writes the alpha chunk uncompressed: 202 KB of a 217 KB pose.

**Every pose:**
- 440×460 px, with transparent pixels around it;
- feet on baseline y = 448, so switching pose never makes the figure jump;
- WebP at quality 82 with alpha quality 90, 10–14 KB each.

**Where they ship.** The poses are ES-module imports from `web/src/chat/avatar/poses/`, not files in
`web/public/`:
- Vite gives them hashed names, so a changed pose is never served stale;
- the PWA plugin precaches them with the bundle (`web/vite.config.ts`, `generateBundle`), whereas
  `publicAssetEntries` reads only the top level of `public/`;
- a missing pose fails the build instead of a request.

**What ships when.** A task ships only the poses it renders:
- Task 1 ships idle, listening, transcribing, thinking, speaking and error;
- Task 2 ships working, awaiting-approval, needs-input, queued and success.

**Task 2 ships five poses, not six (2026-12-18).** The cockpit holds no chat signal for paused: a
grep of `web/src` finds `paused` only in the scheduler board. `queued` is a swarm worker's status
(`web/src/chat/displays/swarmRow.ts`), so the presence shows it for a queued worker when nothing
else is under way. The paused pose stays in the sheet until a surface has a state to show with it.
This does not prove that the backend has no paused state, only that the cockpit does not hold one.

### Component

`web/src/chat/avatar/AuraAvatar.tsx` takes `pose` (a union of the poses shipped so far).

**Rendering.** It renders every shipped pose as a stacked `<img alt="">`, and only the current
one is visible. Changing pose is then a CSS opacity crossfade with no network fetch, because the
images were decoded when the component mounted.

**Motion.** It lives in `web/src/styles/avatar.css`, keyed on `data-pose`. Transform origin is the
feet, at 50% and 448/460.

| Pose | Motion |
|---|---|
| idle | Breathing: scale 1 → 1.012 on y, 3.6 s |
| listening | Slow sway of ±1.2°, 3 s |
| transcribing, thinking | Float: translateY 0 → −2.5%, 2.4 s |
| speaking | Bob: translateY 0 → −1.5% with a slight squash, 0.9 s |
| error | Still. Stopping is the signal |

On a pose change, the new pose settles in from scale 0.97 over 220 ms.

### Voice overlay (Task 1)

`VoiceOverlay` renders a stage, `.voice-stage`, that carries `--voice-level`:
- the level is clamped to 0..1, and a non-finite sample counts as 0, as the orb did;
- `AuraAvatar` goes inside the stage, with pose = the voice phase;
- the halo is the stage's `::before`, a radial in `--color-ring` (`--color-danger` on error);
- the halo scales with the level, so the halo swells, never the figure.

`VoiceOrb`, its test and its CSS are deleted: no dead code.

### Chat presence (Task 2; open decisions below)

The presence is a disc, the name in `font-display`, and the state line with a status dot.

- **Placement.** It sits at the left of the chat toolbar row, which is empty today on desktop and
  mobile. The FigCraft board measured that it adds no height.
- **The disc.**
  - It has a face-centred crop per pose, found from the eyes. The fixed crop cut 5 of 12 poses
    badly.
  - It is drawn on the `--color-accent` plate. On `--surface-3` the figure lost its contrast in
    the light theme.
- **The state.** It is derived from what the cockpit already holds:
  - run status;
  - pending approvals (`internal/toolapprovals/store.go` statuses);
  - pending input requests;
  - swarm worker status (`internal/swarm/report.go`).

## Plans

Plan 1 (`docs/superpowers/plans/2026-12-17-aura-avatar.md`) has 2 tasks. Each task ends in an E2E
on the lab VM through Claude in Chrome, and a stop with the operator.

## Open (for Task 2, the operator decides at Task 1's stop)

1. **Placement.** At the left of the toolbar row (recommended), or centred as in Muse.
   - LibreChat keeps the agent's identity at the left of its header and centres the avatar only on
     an empty chat, where no state is shown.
   - Hermes keeps its pet off the transcript.
   - Both point to the toolbar's left.
2. **Plate.** `--color-accent` (recommended), or a neutral one.
   - Neither reference decides it. LibreChat rings its avatars on a neutral surface, and Hermes
     draws on none.
   - The FigCraft contrast measurement stays the reason for the accent.
3. **`WorkingLine`.** It goes when the presence shows "working" (recommended: one indicator, not
   two), or both stay.
   - Both references keep one persistent working indicator per surface.
   - LibreChat adds only a dot that leaves at the first token.
   - If `WorkingLine` goes, its elapsed seconds move to the presence's state line.

## What Task 1's measurement will not prove

- **Real phases.** Only the mocked e2e session and one live session on the lab VM drive the
  phases. A real microphone on a phone, Safari's handling of stacked WebP crossfades, and older
  GPUs are not covered.
- **Reduced motion.** It is checked by CSS review and one emulated run, not on a device with the
  setting on.
