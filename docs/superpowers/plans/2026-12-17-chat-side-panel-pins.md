# Chat side panel, plan 3: pins on the artifact — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The operator clicks precise points of an artifact in the side panel, writes a note on each, and sends them to the agent as one composer message. The agent fixes the source and delivers a new version.

**Architecture:**
- **The picker.** A vanilla-JS picker, ported from Hermes, is injected server-side into the sealed render document when the URL asks for it (`?annotate=1`). It talks to the cockpit only by `postMessage`.
- **The pins.** The panel keeps the pins (number, target, note) in React state. It draws them back into the frame by message, packs them into the composer, and holds a close or a step while pins are unsent.
- **The sweep.** The minors left open by plans 1 and 2 are fixed in a final task.

**Tech Stack:** Go (`internal/agui`, `//go:embed`), vanilla JS (ES2019, no modules), React 19, TypeScript, react-i18next, vitest with jsdom.

**Spec:** `docs/superpowers/specs/2026-12-16-chat-side-panel-design.md`, sections "Pins", "Threat before defence" (Pins, postMessage channel), "Plans" item 3 and "What the plan-3 measurement will not prove". Plans 1 and 2 are done and live (verification files `2026-12-16-chat-side-panel-browser.md`, `2026-12-16-chat-side-panel-artifacts.md`).

## Global Constraints

- **Injection only on request.** The picker is injected only when the render URL carries `annotate=1`. Without it the document is byte-identical to today's (spec, Pins → Injection).
- **Same seal.** The picker runs under the same sealed CSP as the runtime shim. The frame keeps `sandbox="allow-scripts"` with no `allow-same-origin`, and the route keeps its headers.
- **The channel** (spec, Threat).
  - The cockpit accepts a message only when `event.source` is the panel frame's `contentWindow`, and only in the pick shape.
  - Every other message is dropped.
  - There is no origin check, because the origin is `"null"`.
  - There is no content filter, only a length cap per field.
- **Caps.**

  | Field | Cap |
  |---|---|
  | `selector` | 180 chars |
  | `text` | 80 chars |
  | `tag` | 32 chars |
  | note | 2000 chars |
  | pins per artifact | 20 |

  `rect` holds four finite numbers.
- **The note.** It is typed in the cockpit's pin list, never inside the frame (spec anti-goal).
- **The picker's licence.** The ported file keeps Hermes's MIT notice (Copyright (c) 2025 Nous Research) and names the source: `NousResearch/hermes-agent` `apps/desktop/src/lib/preview-annotate/in-page.ts` at `fe8f6d84f0`.
- **Only the newest version takes pins.** "Commenta" is offered on the newest version only. Older versions are for looking.
- **The packed text.** Its labels are in English, like every prompt Aura gives a model. The operator's note goes in verbatim.
- **No new endpoint.** Pins are never stored. Once packed they are composer text, and once sent they are a chat message.
- **Copy.** Every new string goes in both English and Italian. Italian uses "tu".
- **File size and dead code.** Every file is ≤ 600 LOC. No dead code. Refactor what you touch.
- **Where tests run.**
  - Go runs in WSL, touched tests only: `go test -race -count=1 -run '<names>' ./internal/agui/`.
  - Web runs on the Windows host from `D:\Aura\web`: `npx vitest run <files>`, then `npm run typecheck` once per task.
  - `npm run build` writes `internal/webui/dist`, which is committed with the task.
- **Live checks.**
  - Each task goes on the lab VM with `scripts/lab_vm_deploy.sh aura` (or `all` when Go changed), with no push. The push happens once, at plan end.
  - The check drives the operator's Chrome with Claude in Chrome.
  - The run's file is `docs/superpowers/verification/2026-12-17-chat-side-panel-pins.md`.
  - After each task's E2E, stop for the operator.
- **Models.** Task 1 is security-shaped (injection into the sealed document, the postMessage channel): its implementer and review run on `opus`. Tasks 2-4 run on `sonnet`.

## Review Focus

- **A message from another window.** For example, the chat card's inline frame of the same asset, or the artifact list's preview. It must be dropped, even in the pick shape. *Test in Task 1:* `drops a pick whose source is not the panel frame`.
- **An oversized or malformed pick.** For example, a 10 000-char selector, a `NaN` rect, an unknown `kind`, or a missing `type`. Fields are clipped and a bad rect is dropped, and nothing throws. *Test in Task 1:* `parsePick clips every field to its cap and rejects a non-finite rect`.
- **A pinned password field.** Its value never leaves the frame: `text` uses its label or placeholder, never `value`. *Test in Task 1:* the jsdom picker test `never sends the value of a form control`.
- **The operator had typed something before "Invia all'agente".** What they typed stays, after the packed pins. *Test in Task 2:* `keeps what the operator typed after the packed pins`.
- **A close by any route while pins are unsent.** The ✕, desktop Escape and the drawer's Escape or backdrop are each held once, and the second one closes. *Test in Task 3:* `holds the first close from every route while pins are unsent`.

## Decisions taken while writing this plan

- **Picking by the event target, not by Hermes's overlay.** Hermes puts a host element over the page and hit-tests with `elementFromPoint`, because Electron drives it from outside. Aura's picker listens in the capture phase on `document` while comment mode is on: `click` picks `event.target` and `mousedown`/`mousemove`/`mouseup` past 8 px of drag picks an area. Both call `preventDefault` and `stopPropagation`, so the artifact's own handlers do not fire. What is ported is Hermes's selector builder, its text rules (form controls give their label or placeholder, never `value`; whitespace collapsed) and its marker look (blue `#2F80ED`, 22 px numbered markers). This keeps the port small and testable in jsdom.
- **The panel numbers the pins, not the frame.** The frame sends a pick with no number. The panel assigns `n` (1, 2, … in order, never reused while the list lives) and sends back the full list for the frame to draw. The spec's pick shape `{n, selector, tag, text, rect}` therefore becomes `{kind, selector?, tag?, text?, rect}` from the frame and gains `n` in the panel. Removing a pin keeps the other numbers.
- **The newest version always renders with `?annotate=1` in the panel.** The picker stays inert until the panel sends `mode: on`, so pressing "Commenta" does not reload the frame. Older versions, the chat card's inline frame and the list's previews never ask for it.
- **The protocol.** Every message carries `source: 'aura-annotate'`.

  | Direction | Message |
  |---|---|
  | panel → frame | `{type:'mode', on:boolean}` |
  | panel → frame | `{type:'pins', pins:[{n, selector?, rect}]}` |
  | frame → panel | `{type:'pick', kind:'element'\|'area', selector?, tag?, text?, rect}` |
  | frame → panel | `{type:'end'}`, sent on Escape inside the frame |

  `rect` is in page coordinates (scroll included). The frame accepts a message only from `window.parent`. It draws an element pin at its selector's current box, and an area pin at its rect, on scroll and on resize.
- **Packing clears the pins and ends comment mode.** The text now belongs to the operator in the composer. With no unsent pins left, the panel follows the agent's next version as plan 2 does.
- **The composer.** `ComposerDraftPrompt` gains `keepTyped?: boolean`. When it is set and the composer is not empty, the result is `${text}\n\n${typed}`. `requestComposerDraft(text, keepTyped = false)`. `SidePanelSlot` gains `draftToComposer(text: string): void`. AppShell adds it to the provider value after `requestComposerDraft` is defined, with `keepTyped: true`.
- **The close guard.** `PreviewModal`'s hold-the-first-close state moves into one hook, `useHeldClose(onClose: () => void): { guard: PreviewCloseGuard; requestClose: () => void }`, used by `PreviewModal` and by the artifact tenant in `ChatSidePanel`. `ChatSidePanel` routes every artifact close through `requestClose` (✕, desktop Escape, drawer Escape, backdrop and ✕) and provides `PreviewCloseGuardContext` to `ArtifactPanelView`. The view reports `setUnsaved(pins.length > 0)` and, when `held`, shows the held line. A step with unsent pins is held the same way inside the view.
- **What discards pins without asking.** The operator opening another tenant (the list toggle, a worker, a browser card) and a conversation change discard them, as they discard the artifact tenant today. *(Cost if wrong: an operator who toggles the list mid-review loses pins. The fix is to guard `open`, a later change.)*
- **No pin on the share pages.** `SrcdocFrame` (no render route) never annotates.

## File structure

- `internal/agui/artifact_picker.js` (new): the picker, embedded with `//go:embed`.
- `internal/agui/artifact_render_html.go`: `prepareArtifactHTML(raw string, annotate bool)`, which inserts the picker right after the shim.
- `internal/agui/assets_render_api.go`: reads `annotate=1`.
- `web/src/chat/artifacts/pins/pinProtocol.ts` (new): the message types, `PIN_CAPS` and `parsePick`.
- `web/src/chat/artifacts/pins/usePins.ts` (new): the pin list state and its sync with the frame.
- `web/src/chat/artifacts/pins/PinList.tsx` (new): the numbered list, notes, remove, and "Invia all'agente (n)".
- `web/src/chat/artifacts/pins/packPins.ts` (new, Task 2): `packPins`.
- `web/src/chat/artifacts/renderers/HtmlPreview.tsx`: `ArtifactFrame` gains `annotate` and `frameRef`.
- `web/src/chat/artifacts/HtmlArtifactViewer.tsx`: passes them through and gains a `footer` slot.
- `web/src/chat/artifacts/ArtifactPanelView.tsx`: "Commenta", the pins, the follow rule and the held step.
- `web/src/chat/artifacts/renderers/useHeldClose.ts` (new, Task 3), `PreviewModal.tsx`, `web/src/shell/ChatSidePanel.tsx`: the guard.
- `web/src/chat/Composer.tsx`, `web/src/AppShell.tsx`, `web/src/shell/sidePanelContext.ts`: `draftToComposer`.
- `web/src/i18n/resources.display_artifacts.ts`: the strings.

---

### Task 1: Pins in the panel

**Files:**
- Create: `internal/agui/artifact_picker.js`, `web/src/chat/artifacts/pins/pinProtocol.ts`, `web/src/chat/artifacts/pins/usePins.ts`, `web/src/chat/artifacts/pins/PinList.tsx`
- Modify: `internal/agui/artifact_render_html.go`, `internal/agui/assets_render_api.go`, `web/src/chat/artifacts/renderers/HtmlPreview.tsx`, `web/src/chat/artifacts/HtmlArtifactViewer.tsx`, `web/src/chat/artifacts/ArtifactPanelView.tsx`, `web/src/i18n/resources.display_artifacts.ts`
- Test: `internal/agui/asset_render_test.go`, new `web/src/chat/artifacts/pins/pinProtocol.test.ts`, new `web/src/chat/artifacts/pins/picker.test.ts`, new `web/src/chat/artifacts/pins/PinList.test.tsx`, `web/src/chat/artifacts/ArtifactPanelView.test.tsx`

**Interfaces:**
- Consumes: plan 2's `ArtifactPanelView`, `versionOf`, `useSidePanelSlot`.
- Produces:
  - `type PinPick = { kind: 'element' | 'area'; selector?: string; tag?: string; text?: string; rect: PinRect }`, `type PinRect = { x: number; y: number; width: number; height: number }`;
  - `type Pin = PinPick & { n: number; note: string }`;
  - `parsePick(data: unknown): PinPick | null`;
  - `PIN_CAPS = { selector: 180, text: 80, tag: 32, note: 2000, pins: 20 }`;
  - `usePins(frame: RefObject<HTMLIFrameElement | null>): { pins: readonly Pin[]; commenting: boolean; setCommenting(on: boolean): void; setNote(n: number, note: string): void; remove(n: number): void; clear(): void }`;
  - `ArtifactFrame({ assetId, fileName, annotate?, frameRef? })`.

- [ ] **Step 1: Write the failing tests**
  - Go, `asset_render_test.go`:
    - `TestPrepareArtifactHTML_AnnotateInjectsPicker`: with `annotate=true` the head holds the shim first and the picker second, and the output contains `Nous Research` and `aura-annotate`;
    - `TestPrepareArtifactHTML_WithoutAnnotateIsUnchanged`: with `annotate=false` the output equals today's output for the existing fixtures and contains no `aura-annotate`;
    - `TestAssetRender_AnnotateQueryInjectsPicker`: `?annotate=1` returns the picker. `?annotate=true` and no query do not.
  - `pinProtocol.test.ts`:
    - `parsePick clips every field to its cap and rejects a non-finite rect`: a 10 000-char selector comes back at 180, `NaN` in rect gives `null`, an unknown kind gives `null`, and a non-object gives `null`;
    - `parsePick ignores a message without source aura-annotate or type pick`.
  - `picker.test.ts`:
    - It reads `internal/agui/artifact_picker.js` with `fs` and evaluates it in jsdom, with a spy on `window.parent.postMessage`.
    - `does nothing until mode on`: a click reaches the page's own handler and nothing is posted.
    - `picks the clicked element`: with mode on, a click on `<h2 id="kpi">Ordini</h2>` posts `{source:'aura-annotate', type:'pick', kind:'element', selector:'#kpi', tag:'h2', text:'Ordini'}` and the page's own handler does not run.
    - `never sends the value of a form control`: a pick on `<input type="password" value="s3cret" placeholder="PIN">` posts no `s3cret`.
    - `a drag past 8px picks an area`.
    - `Escape ends comment mode and posts end`.
    - `ignores messages not from window.parent`.
    - `draws one numbered marker per pin it is sent`.
  - `PinList.test.tsx`: `shows each pin with its number and a note field`, `removing a pin keeps the other numbers`, `caps the note at 2000 chars`.
  - `ArtifactPanelView.test.tsx`:
    - `offers Commenta only on the newest version`;
    - `the newest version renders with annotate=1, an older one without`;
    - `drops a pick whose source is not the panel frame`;
    - `a pick from the panel frame adds pin 1`;
    - `stops at 20 pins`.

- [ ] **Step 2: Run them to verify they fail**

Run, in WSL: `go test -race -count=1 -run 'TestPrepareArtifactHTML|TestAssetRender' ./internal/agui/`.
Run, on Windows: `npx vitest run src/chat/artifacts/pins src/chat/artifacts/ArtifactPanelView.test.tsx`.
Expected: FAIL. `prepareArtifactHTML` takes one argument, and the pins files do not exist.

- [ ] **Step 3: Implement**
  - **The Go side.** Embed `artifact_picker.js`. `prepareArtifactHTML(raw string, annotate bool) (string, error)` inserts it as `newInlineScript` right after the shim. `handleAssetRender` passes `r.URL.Query().Get("annotate") == "1"`.
  - **The picker.** It follows the protocol and the "picking by the event target" decision above, as one IIFE that leaks no global. Its header carries the MIT notice and the source line from Global Constraints.
  - **The web side.**
    - `ArtifactFrame` appends `?annotate=1` to `renderUrl(assetId)` when `annotate` is set, and forwards `frameRef` to the iframe. `SrcdocFrame` ignores both.
    - `HtmlArtifactViewer` forwards `annotate` and `frameRef` in its expanded rendering, and renders `footer` below the frame.
    - `usePins` listens to `message` on `window`, accepts only `event.source === frame.current?.contentWindow`, and runs `parsePick`. It assigns `n`, posts `pins` after every change, and posts `mode` on toggle and when the frame reloads (`load`). `end` turns commenting off.
    - `ArtifactPanelView` renders a "Commenta" toggle (`aria-pressed`) next to the stepper on the newest version only, and passes `footer={<PinList …/>}` when at least one pin exists.
    - The "Invia all'agente (n)" button is present but disabled until Task 2.
  - **The strings.**

    | Key | Italian | English |
    |---|---|---|
    | `artifacts.pins.comment` | "Commenta" | "Comment" |
    | `artifacts.pins.note` | "Nota per il pin {{n}}" | "Note for pin {{n}}" |
    | `artifacts.pins.remove` | "Rimuovi pin {{n}}" | "Remove pin {{n}}" |
    | `artifacts.pins.area` | "Area {{w}}×{{h}}" | "Area {{w}}×{{h}}" |
    | `artifacts.pins.send` | "Invia all'agente ({{count}})" | "Send to the agent ({{count}})" |
    | `artifacts.pins.full` | "Hai raggiunto 20 pin" | "20 pins reached" |

- [ ] **Step 4: Run the tests, typecheck and lint**

Run: the commands of Step 2, then `npm run typecheck` and `npx oxlint --type-aware --max-warnings=0` on the touched web files.
Expected: PASS, and no output from oxlint.

- [ ] **Step 5: Adversarial self-test, then build and commit**
  - Before committing, try to break the channel:
    - a pick from `window` itself;
    - a pick from a second iframe of the same asset;
    - a pick with `rect: {x: Infinity}`;
    - a 1 MB `text`;
    - the picker loaded twice in one document;
    - the frame reloading while comment mode is on.
  - Each must be dropped or handled, never thrown.
  - Run `npm run build`, then commit the touched files and `internal/webui/dist`: "Pin points of an artifact in the side panel".

- [ ] **Step 6: VM E2E and stop**
  - Deploy with `scripts/lab_vm_deploy.sh all`.
  - In a conversation with a multi-version dashboard, open the newest version and press "Commenta".
  - Pick:
    - a KPI title;
    - a chart, after scrolling;
    - an area.
  - Expected:
    - markers ①②③ sit on the picked elements and follow scrolling;
    - the list shows three pins with their targets;
    - typed notes stay put;
    - removing ② keeps ① and ③;
    - Escape inside the frame ends comment mode;
    - an older version shows no "Commenta";
    - the chat card's inline frame loads without `annotate=1`, as seen in the Network panel;
    - the console shows no CSP error;
    - the artifact's own interactions work once comment mode is off.
  - Write Task 1 in the verification file, then stop for the operator.

### Task 2: "Invia all'agente" and the agent fixes what was pinned

**Files:**
- Create: `web/src/chat/artifacts/pins/packPins.ts`
- Modify: `web/src/chat/artifacts/pins/PinList.tsx`, `web/src/chat/artifacts/ArtifactPanelView.tsx`, `web/src/chat/Composer.tsx`, `web/src/AppShell.tsx`, `web/src/shell/sidePanelContext.ts`, `prd.md` (§12, after the measurement)
- Test: new `web/src/chat/artifacts/pins/packPins.test.ts`, `web/src/chat/__tests__/Composer.draftPrompt.test.tsx`, `web/src/chat/artifacts/ArtifactPanelView.test.tsx`

**Interfaces:**
- Consumes: Task 1's `Pin` and `usePins`, and plan 2's `versionOf` and `Asset.metadata`.
- Produces:
  - `packPins(input: { fileName: string; version: { index: number; count: number } | null; boxPath: string | null; pins: readonly Pin[] }): string`;
  - `SidePanelSlot.draftToComposer(text: string): void`;
  - `ComposerDraftPrompt.keepTyped?: boolean`.

- [ ] **Step 1: Write the failing tests**
  - `packPins.test.ts`, `packs a file, its version, its delivered path and each pin`. The input is `dashboard-magazzino.html`, version 2 of 3, box path `/workspace/artifacts/dashboard-magazzino.html`, and pins 1 (element `h2`, text "Ordini in uscita", selector `main > section:nth-of-type(2) > h2`, note "più piccolo") and 3 (area 320×140, note "manca la legenda"). The result equals:

    ```
    Pinned comments on dashboard-magazzino.html, version 2 of 3.
    Delivered file: /workspace/artifacts/dashboard-magazzino.html. Change its source, rebuild, and send_file the same path.

    Comment 1
    Target: <h2> "Ordini in uscita"
    Selector: main > section:nth-of-type(2) > h2
    Note: più piccolo

    Comment 3
    Target: area on the page (320×140px)
    Note: manca la legenda
    ```

  - Further `packPins` cases:
    - `omits the version for a single version and the path when there is none`;
    - `omits the Note line for an empty note`.
  - Composer: `keeps what the operator typed after the packed pins`. With "ciao" typed, a draft `{text:'X', keepTyped:true}` gives `X\n\nciao`. Without `keepTyped` the old replace still holds.
  - `ArtifactPanelView.test.tsx`: `Invia all'agente puts the packed pins in the composer and clears them`. `slot.draftToComposer` is called once with the packed text, the pin list is gone and "Commenta" is not pressed.

- [ ] **Step 2: Run them to verify they fail**

Run: `npx vitest run src/chat/artifacts/pins/packPins.test.ts src/chat/artifacts/ArtifactPanelView.test.tsx src/chat/__tests__/Composer.draftPrompt.test.tsx`.
Expected: FAIL.

- [ ] **Step 3: Implement** `packPins`, `keepTyped` in the composer's draft effect, `requestComposerDraft(text, keepTyped = false)`, `draftToComposer` in AppShell's provider value, and the enabled send button (pack, `draftToComposer`, `clear`, comment mode off). At 390 px the composer must be visible with the text after sending. If the drawer covers it, close the slot after packing on mobile.

- [ ] **Step 4: Run the tests, typecheck and lint** as in Task 1. Expected: PASS.

- [ ] **Step 5: Build and commit** — "Send an artifact's pins to the agent through the composer".

- [ ] **Step 6: VM E2E, the spec's measurement, and stop**
  - Deploy with `scripts/lab_vm_deploy.sh aura`.
  - On a real dashboard the agent built, run three rounds. Each round:
    1. Pin one element and write a request, for example "più piccolo", "cambia colore in verde" or "aggiungi la legenda".
    2. Press "Invia all'agente", read the composer text, and send it.
  - Score each round:
    - a new version appears;
    - the pinned element, found by its selector in the new version's render document opened in its own tab, shows the change asked;
    - elements not pinned are unchanged.
  - Target: 3/3.
  - Record:
    - the packed text of round 1;
    - each round's versions;
    - the score;
    - "What the measurement does not prove", from the spec.
  - Add a dated paragraph to `prd.md` §12 with the measured result and its perimeter. Commit it with the verification file, then stop for the operator.

### Task 3: Pins and versions, and the held close

**Files:**
- Create: `web/src/chat/artifacts/renderers/useHeldClose.ts`
- Modify: `web/src/chat/artifacts/PreviewModal.tsx`, `web/src/shell/ChatSidePanel.tsx`, `web/src/chat/artifacts/ArtifactPanelView.tsx`, `web/src/i18n/resources.display_artifacts.ts`
- Test: `web/src/chat/artifacts/PreviewModal.test.tsx` (unchanged, it must stay green), `web/src/shell/ChatSidePanel.test.tsx`, `web/src/chat/artifacts/ArtifactPanelView.test.tsx`

**Interfaces:**
- Consumes: Task 1's `usePins`, plan 2's follow effect and stepper.
- Produces: `useHeldClose(onClose: () => void): { guard: PreviewCloseGuard; requestClose: () => void }`.

- [ ] **Step 1: Write the failing tests**
  - `ChatSidePanel.test.tsx`, `holds the first close from every route while pins are unsent`. With one pin:
    - ✕, desktop Escape, drawer Escape and the drawer backdrop each leave the tenant open the first time, with the held line shown;
    - the second one closes.
    - With no pins the first one closes.
  - `ArtifactPanelView.test.tsx`:
    - `does not follow a new version while pins are unsent and offers it`: the panel stays on v2 and shows "v3 disponibile". Pressing it is held once, then moves to v3 and clears the pins.
    - `follows a new version when no pin is unsent`, which is plan 2's behaviour and must still pass.
    - `a step with unsent pins is held once`.

- [ ] **Step 2: Run them to verify they fail**

Run: `npx vitest run src/shell/ChatSidePanel.test.tsx src/chat/artifacts/ArtifactPanelView.test.tsx src/chat/artifacts/PreviewModal.test.tsx`.
Expected: the new tests FAIL, and `PreviewModal.test.tsx` passes.

- [ ] **Step 3: Implement** the decisions "The close guard" and "Only the newest version takes pins". The strings:

  | Key | Italian | English |
  |---|---|---|
  | `artifacts.pins.held` | "Hai {{count}} pin non inviati: ripeti per scartarli." | "You have {{count}} unsent pins: repeat to discard them." |
  | `artifacts.pins.newer` | "v{{n}} disponibile" | "v{{n}} available" |

- [ ] **Step 4: Run the tests, typecheck and lint.** Expected: PASS.

- [ ] **Step 5: Build and commit** — "Hold the panel on its version while pins are unsent".

- [ ] **Step 6: VM E2E and stop**
  - Deploy with `scripts/lab_vm_deploy.sh aura`.
  - Open the newest version and pin one element without sending it.
  - In the chat, ask the agent for an unrelated change to the same dashboard.
  - Expected:
    - the panel stays and shows "v{n} disponibile";
    - ✕ shows the held line once, then closes;
    - reopened with a pin, a step back is held once;
    - "v{n} disponibile" moves to the new version after the hold.
  - Write Task 3 in the verification file, then stop for the operator.

### Task 4: Sweep of the minors left by plans 1 and 2

Every minor below was ledgered by a review and deferred to this plan. Fix each one in the file it names, with a test where the behaviour is testable.

**Files:**
- Modify: `web/src/shell/ChatSidePanel.tsx`, `web/src/chat/artifacts/ArtifactPanelView.tsx`, `web/src/a11y/focusTrap.ts`, `web/src/shell/Drawer.tsx`, `web/src/shell/useSidePanel.ts`, the browser-tenant files the plan-1 minors name, and `internal/agui/browser_live.go` for the takeover minors
- Test: the matching `*.test.ts(x)` files and the Go tests of `internal/agui/browser_live.go`

- [ ] **Step 1: Write the failing tests and fix each minor.**
  - **From plan 2's reviews:**
    1. `useArtifactFocus` restores the opener in an effect that depends on effect order. Remove the dependency, or pin it with a test and a comment.
    2. `useStepFocus`'s `lastStep` stays stale after focus enters the iframe. Test: after focus moves from the stepper into the frame, a follow focuses the view root, not the stepper.
    3. `ArtifactPanelView`'s follow effect depends on `slot`. Read it through a ref, so a new slot object does not re-run the follow.
    4. A test wraps `setTimeout` in `act`. Use fake timers or `waitFor`.
    5. `trapTabKey` wraps only from the first or last focusable element, so Shift+Tab from a `tabIndex=-1` root leaves the drawer. Test: from the view root, Shift+Tab lands on the drawer's last focusable element and Tab on its first.
    6. `ChatSidePanel.test.tsx` around lines 287 and 342 asserts focus "inside the panel". Assert the exact fallback element, the view root.
    7. Swapping the list and an artifact inside an open drawer drops focus to `<body>`. When the tenant changes in an open drawer, focus the new content's first focusable element. Test it.
  - **From plan 1's reviews** (ledger `.superpowers/sdd/2026-12-16-chat-side-panel-browser/progress.md`, lines 40-50, and its `taken-over-review.md`):
    8. After the agent closes its browser, the panel shows `stream_unreachable` instead of `stream_closed`. Show `stream_closed`.
    9. On mobile, a list auto-open is blocked by a browser that is held but not visible. Let it open.
    10. Auto-open fires for a session that has only `tools_profiles` calls. It must not.
    11. The four takeover minors in `browser_live.go`, as that review file lists them.
  - **Not changed:** the old `$HOME/profiles/*` on the browser volumes, already recorded in prd.md §12 as "Left behind".

- [ ] **Step 2: Run the touched tests, typecheck and lint.**
  - Web: `npx vitest run` on each touched test file.
  - Go: `go test -race -count=1 -run '<names>' ./<pkg>/`.
  - Expected: PASS.

- [ ] **Step 3: Build and commit** — "Sweep the side panel's deferred minors".

- [ ] **Step 4: VM E2E and stop**
  - Deploy with `scripts/lab_vm_deploy.sh all`.
  - In the 804 px drawer:
    - Shift+Tab from the last version stays inside;
    - swapping between the list and an artifact keeps focus inside.
  - After the agent closes its browser, the panel reads as closed, not unreachable.
  - Write Task 4 in the verification file, stop for the operator, then do the plan-end final review and push.
