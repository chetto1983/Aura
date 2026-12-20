# Aura in 3D at the top of the chat — design

Date: 2026-12-20. Status: draft, builder check done (5 questions and 4 code contradictions, all settled below as my calls), awaiting the operator's approval.

## Why

The operator (2026-12-20) asked for the site, the README and the cockpit to be redone around the 3D Aura, in that order. The site and the README are done (`2026-12-20-site-redesign-3d-character-design.md`). This spec covers the cockpit.

Two decisions were taken in chat the same day, after a look at Muse and OpenBot:

- **Place.** Aura moves to the **centre of the chat header**, as Muse does.
- **Click.** Pressing Aura's face **opens the Activity panel**, as pressing Muse's avatar opens its panel. The panel is the parallel session's spec, `2026-12-20-activity-panel-design.md`.

Today the presence is a 2D disc of 44 px at the left of the toolbar row (`web/src/chat/presence/AgentPresence.tsx`). It shows one still WebP pose per state, with the name and a state line beside it.

## What exists and stays

- **The state.**
  - `derivePresenceState` (`web/src/chat/presence/presenceState.ts`) ranks the signals into the seven states: idle, working, awaiting-approval, needs-input, queued, success and error.
  - `useThreadRun` times the end-of-run beat (`BEAT_MS` = 1600).
  - Both stay as they are, with their tests.
- **The words.** The line keys `chat.presence.*` (`web/src/i18n/resources.presence.ts`) and the elapsed counter stay.
- **The loops.** The seven loops are in `D:\tmp\aura3d\renders\square_v2_mp4\<state>.crema.mp4`, from the spike (memory `project_avatar_3d_blender_spike`).
  - Format: opaque H.264 at 480×480, 4 s, 96 frames, 134–171 KB each.
  - The same files run live on the site since 2026-12-20.

## Goals

1. **Aura at the centre of the chat header.**
   - A 56 px disc plays the loop of the current state.
   - Under it, one line:
     - in idle, the name "Aura";
     - in any other state, the state's words (the existing keys), with the elapsed time while working.
   - Workers keep the left side of the row and the row's own controls keep the right.
2. **The disc is a button that toggles the Activity panel.**
   - The contract is agreed with the panel's session on 2026-12-20:
     - ChatWorkspaceControls receives `activityActive: boolean` and `onActivityToggle: () => void`, passed by AppShell from `useSidePanel().toggleActivity`;
     - the button's `aria-label` is i18n key `activity.toggleAria` ("Attività" / "Activity");
     - its `aria-pressed` is `activityActive`.
   - Whichever plan lands first adds the two props. If the panel lands first with its own icon button, this plan removes that button.
   - Until the panel exists, the disc is presence only, not a button.
3. **A state change crossfades, never cuts.**
   - Two video layers, the next one fading in over 250 ms once it is playing.
   - This is the player of the comparison page `web/dev-avatar-compare/`, the site's hero and Muse's DOM (two `data-hatch-avatar-slot` layers, measured 2026-12-19).
   - Muse's own fade, measured on 2026-12-20, is about 500 ms. 250 ms suits the A's hard edges (Muse's own advice, 2026-12-19).
4. **Success and error are beats.**
   - They show for `BEAT_MS`, then the steady state returns. That is Muse's "breve animazione di celebrazione", and OpenBot's `done`, which "overshoots once" and settles back to idle.
   - Under 1.6 s of a 4 s loop is a beat by construction.
5. **Accessible motion.**
   - **Reduced motion.** Under `prefers-reduced-motion: reduce` no video plays: each state shows its still poster (frame 0, WebP).
   - **WCAG 2.2.2.** A loop running for more than 5 s beside other content needs a way to stop it, and the working loop can run for minutes.
     - **My call:** idle plays its loop once on arrival, then rests on its poster. The other states loop while they last.
     - **The stop:** a switch "Anima Aura" / "Animate Aura" in Impostazioni → Profilo, the personal group (`settings/settingsSections.ts`). The cockpit has no appearance section; the theme switch lives in the shell header. It defaults to on and is saved per browser, like the theme (`theme/applyTheme.ts`, `aura.theme`).
   - **Assistive tech.** The words stay the only thing it hears (`role="status"` on the line). The videos are `aria-hidden`.
6. **The page pays only for what it shows.**
   - The MP4s ship as Vite assets of the cockpit (about 1.1 MB for the seven).
   - Each is fetched the first time its state shows (`preload="none"`, `src` set on use). The posters (about 9 KB each) are bundled so that a first state change never flashes empty.

## Non-goals

- **The voice overlay.** `VoiceStage` keeps the 2D poses. Its four phases (listening, transcribing, thinking, speaking) have no 3D loop yet. Rendering them in Blender is the next plan, so for that period the voice overlay is 2D while the header is 3D.
- **The Activity panel.** Its contents, endpoint and tenant are the parallel session's.
- **New presence states or signals.**
- **Telegram.**
- **A dark backdrop.** The disc is the cream "porthole" in both themes, as on the site and in Muse (an opaque video in both schemes). The spike's `scuro` renders stay unused.

## Anti-goals

- **A header that steals the chat.**
  - The row grows from about 44 px to about 84 px, the height OpenBot's openduet header measures: a 62 px orb plus a 24 px pill.
  - It must not grow further, and the disc never overlaps the messages.
  - On phones (below `md`) the disc drops to 44 px.
- **A mascot that nags.** No bounce, no sound, no motion beyond the loop of the state that is true. Idle rests after one loop.
- **A second state machine.** The player takes `state` and nothing else.

## Approaches

| Approach | Trade-off |
|---|---|
| A. Centre of the header, the disc as the panel's button **(operator, 2026-12-20)** | As Muse and OpenBot do: one face, one place, and the click leads to what Aura did. The row gets taller. |
| B. Keep the left placement and swap the 2D pose for the loop | The smallest change. Muse's and OpenBot's layout is not followed, and the operator chose A. |
| C. Avatar only inside the side panel, as Muse with its panel open | The face disappears whenever the panel is closed. |

## Muse (2026-12-19 and 2026-12-20)

The operator's Chrome, the muse.ai chat, measured in its DOM.

- **The header avatar.**
  - A 56 px disc, top centre of the chat, with the name under it.
  - Its video loops. On 2026-12-20 Muse was asked a question, and every video swap was logged every 250 ms:
    - idle → working 2.8 s after sending, with a crossfade of about 0.5 s;
    - back to idle at 7.0 s, when the reply ended.
- **The panel avatar.** With the panel open, a 128 px copy of the same video sits at its top, with "Connessa" under it.
- **What Muse says about itself** (data, partly checked above):
  - There is no animation for a pending approval: "l'approvazione vive nella sua card".
  - A finished goal gets a short celebration.
  - Clicking the avatar opens its profile (identity, look, voice).
- **Aura takes:**
  - the place, the size and the click to a panel;
  - working as a loop;
  - success as a beat.
- **Aura keeps its own awaiting-approval and needs-input loops.** They tell the operator, from across the room, that Aura is waiting on them. The card still carries the decision.

## OpenBot

`CopilotKit/OpenBot` (MIT, 16.5k stars, pushed 2026-12-20), read at `7fce7ae`, shallow clone in `D:/tmp/OpenBot`.

- **`app/src/skins/openduet/header.tsx`.**
  - `AgentOrb` sits at the centre of the header (62 px), with a `DoingPill` under it.
  - The pill is `aria-live="polite"`, always mounted so the live region exists before the first words, and fades in and out.
  - `doingLine` says what the bot is doing in a few words.
  - State comes from: recording → listening; working → thinking; typing → listening; else idle.
- **`app/src/components/agents/orb/ai-core.tsx`.**
  - One `AIState` contract for every AI surface.
  - Each state has its own motif, "told apart by what moves, not by how fast it moves".
  - `done` overshoots once and settles to idle.
  - `thinking` keeps its scale so "layout stays calm while the model works".
- **Aura takes:**
  - the centred face with the line under it;
  - the line always mounted;
  - states told apart by gesture, which the seven loops already are;
  - the beat that settles.
- **Aura leaves:**
  - the procedural orb, because Aura's identity is the character;
  - press-to-talk, because the operator chose the panel. Voice keeps its own toggle.

## LibreChat / Hermes

The presence's rules were read for the 2D avatar (`2026-12-17-aura-avatar-design.md`, "LibreChat / Hermes"). `derivePresenceState` is Hermes's `derive_pet_state` with one change, and it does not change here. LibreChat has no agent avatar presence. Nothing new to take.

## Ecosystem search (2026-12-20)

The need, phrased as such: "animated agent avatar in a chat header that reflects the agent's state".

| Candidate | Licence | Verdict |
|---|---|---|
| OpenBot `AgentOrb` / `BotOrb` | MIT | Left: a procedural orb, not a character. Its state contract is taken as a reference (above). |
| Rive state machines | Rive runtime MIT, editor account | Left on 2026-12-18: the operator refused the Rive login. The MP4 loops already exist. |
| Muse's player | proprietary | The pattern only: two `<video>` layers and a crossfade. |

The player is about 60 lines of the cockpit's own code: the same two-layer logic as the site and the comparison page. No library covers "seven MP4 loops keyed by our state".

## Threat before defence

- **What it protects:** nothing sensitive. The disc shows Aura's state, which the line already says.
- **The only new surface** is a button that toggles a panel. It inherits the panel's own guards.
- **No check is built.**

## Shape

```
┌ chat header ─────────────────────────────────────────────────────┐
│ [workers]              ( Aura 3D 56px )          [voice][share][▦]│
│                     ● Sto lavorando… 12 s                        │
└──────────────────────────────────────────────────────────────────┘
```

- **`AuraLoop`** (new, `web/src/chat/avatar/AuraLoop.tsx`).
  - Props: `{ state: PresenceState; size: number }`.
  - It renders two `<video muted playsinline>` layers inside a round, overflow-hidden box.
  - On a new state:
    - it sets the back layer's poster and `src`;
    - once that layer is `playing`, it fades it in over 250 ms and swaps the roles.
  - It loops unless the state is idle. Idle plays once and holds its poster.
  - Under reduced motion, or with "Anima Aura" off, it shows only the poster.
- **The assets** live in `web/src/chat/avatar/loops/<state>.mp4` and `<state>.webp`: the posters are frame 0 at 480 px. They are imported as Vite URLs.
- **`AgentPresence`** changes from a row to a column:
  - the disc (as a button when the panel props are present);
  - then the line: the name in idle, the state's words otherwise.
  - It keeps `role="status"`.
- **`ChatWorkspaceControls`** becomes a three-zone row (left, centre, right) and receives the two activity props.
- **The 2D presence disc goes.**
  - `AuraAvatar` with `crop="head"` loses its only caller, so `crop`, `heads.json` and the head-square CSS are removed, as dead code.
  - `AuraAvatar` itself stays for `VoiceStage`.
- **The "Anima Aura" switch.**
  - It goes in Impostazioni → Profilo, stored in localStorage as `aura.animate`, following `theme/applyTheme.ts` (read with a try/catch fallback, default on).

## Plan outline

At most 3 tasks. Each ends in an E2E on the lab VM (`bash scripts/lab_vm_deploy.sh aura`), checked with Claude in Chrome, then a stop with the operator. The push happens once, at the end.

1. **The 3D disc at the centre of the header.** `AuraLoop`, the assets, the new layout, the line, reduced motion, and the removal of the 2D disc.
   - *E2E:* a chat turn on the VM shows idle → working → success → idle, with the loops swapping and no empty frame. An `[aura-misura]` card shows awaiting-approval. The phone layout is checked too.
2. **The switch, and the disc as the Activity button.**
   - "Anima Aura" stops every loop and is remembered across a reload.
   - The two activity props: the disc toggles the panel once the parallel plan's tenant exists. Until then the task closes with the switch alone, and the button lands in whichever plan comes second.
   - *E2E:* the switch off → posters only after a reload. The disc opens and closes the panel, if it exists.

## What the E2E will not prove

- **Slow networks.** A first state change waits for an MP4 of about 150 KB, and the poster covers the wait. Throttled links are not measured.
- **Safari and iOS** autoplay of muted inline video. Documented to work, not tried on a device.
- **CPU over a long session.** Two decoders at most, one of them paused. Not profiled over hours.

## Builder check (2026-12-20): answers, all my calls

1. **The posters and the zoom.**
   - The posters are cut from the spike's composited frames, `D:\tmp\aura3d\renders\square_v2_rgb\crema\<state>\f_0000.png`. They are 480 px WebP at quality 82, the same as the site's `_tools/site-media.py`. No ffmpeg is needed.
   - The disc scales the loop about the face, as the comparison page does: `--zoom: 1.5`, origin `50% 48%`, at both 56 px and 44 px (`web/dev-avatar-compare/main.tsx:111`).
2. **The binaries.**
   - The MP4s and posters are Vite assets with hashed names. They enter `internal/webui/dist` and the Go embed: about 1.2 MB more in the binary, which is accepted.
   - Range requests work, so Safari's video fetches are served. The server is `http.FileServerFS` over an `embed.FS` (`internal/webui/embed.go:45`), which goes through `serveContent`, and embedded files are seekable.
3. **Idle once means once per transition into idle.**
   - Each return to idle plays the idle loop once, then rests on its poster.
   - So a gentle settle follows every turn, and nothing moves while Aura has nothing to do.
4. **Before the panel exists.**
   - `activityActive` and `onActivityToggle` are optional props of ChatWorkspaceControls. The disc renders as a `<button>` only when both are present, and as a plain element otherwise.
   - If this plan lands first, it adds the `activity.toggleAria` key in both languages. Task 2 closes on the switch alone either way.
5. **The "Anima Aura" switch.**
   - `web/src/theme/animate.ts` holds the setting with the same read/write shape as `applyTheme.ts` (key `aura.animate`, try/catch, default on).
   - It exposes a `useAnimateAura()` hook over `useSyncExternalStore` with its own listener set, so the switch updates the mounted header in the same tab. The `storage` event alone would not, because it fires only in other tabs.
   - The player reads that hook together with `prefers-reduced-motion`. Either one off means posters only, with no motion at all, idle's single play included.
6. **Corrections against the code.**
   - **The row.** `ChatWorkspaceControls.tsx:21-26` is `flex justify-end` with an `mr-auto` group. The new row is a grid of `minmax(0,1fr) auto minmax(0,1fr)`, so the disc is truly centred whatever the two sides hold. On phones the right-hand controls keep their icons, and the disc is 44 px.
   - **The live region.**
     - `role="status"` always carries the state's words, idle included ("Disponibile" / "Available", `chat.presence.idle`, which stays in use).
     - In idle that text is visually hidden, and the visible line shows the name (`chat.presence.name`) with `aria-hidden`.
     - So a screen reader never hears "Aura" on each return to idle, and no i18n key is left dead.
   - **The tests.**
     - `AgentPresence.test.tsx` and `AuraAvatar.test.tsx` reference `crop`. Removing `crop` and `heads.json` rewrites those assertions, with the reason in the commit.
     - The `AppShell.promptDrafts.test.tsx:73` mock of AgentPresence stays valid.

## Left to the builder

- The exact breakpoints, and the line's typography (from the existing presence tokens).
- The test split: unit tests for the player's state → layer logic and for idle playing once; the E2E for the real swap.
- Whether the poster `<img>` and the two videos share one element tree or the poster is the video's own `poster` attribute.
- Each file stays under 600 lines.
