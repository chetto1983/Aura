# Browser view — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person on a phone can read, scroll, tap, type and sign in on the page Aura has open, and the chat shows what the browser is on.

**Architecture:** the view stays what it is: agent-browser's stream in the box, a relay over `docker exec`, SSE out and POST in. The page itself takes the size of the screen it is watched on, and a finger's events go to it as touch events. Control becomes a press instead of a side effect of input. The relay gains four messages that only Aura's server sends. The server keeps a dropped viewer's control for two minutes. The chat's card shows a picture taken without claiming the view.

**Tech Stack:** agent-browser 0.45.1 (pinned), Node 24 relay in `docker/aura-sandbox`, Go (`internal/agui`, `internal/browsercontrol`, `internal/sandbox/usersandbox`, `cmd/aura`), React 19, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-31-browser-view-design.md`

## Global Constraints

- **What a person reads:** the spec's Italian copy, exactly. No tool name, no session name, no id, no coordinates, no English step.
- **Typed text and page content** never reach the model, a log or an error message. The `fields` message carries boxes and kinds, never a value, a label or a placeholder.
- **Sizes:** `view` accepts width 320-1280 and height 240-1280. Outside control, and after it, the page is 1280 × 577.
- **Times:** two minutes of grace for a dropped stream; ten minutes of control without input; 150 ms before a new size is sent; fields every 500 ms.
- **Rates:** `maxFps` 15 for a touch viewer, 30 otherwise; `AGENT_BROWSER_STREAM_QUALITY=60`, `AGENT_BROWSER_STREAM_MAX_WIDTH=1600`, `AGENT_BROWSER_STREAM_MAX_HEIGHT=3200`, and `--force-device-scale-factor=2` added to today's `AGENT_BROWSER_ARGS`.
- **One viewer at a time**, keyed on identity and session. An identity reaches only its own box.
- **Nothing here starts a browser box** except what already does: a browser tool call, and opening the view.
- **The private ChatGPT sign-in** (`chatgpt-…` sessions) keeps working, opens already in control, and never gives a picture.
- **Sizes on the page:** targets at least 44 px, text in `rem` classes that pass `readabilityTokens`, nothing cut at 320 px, light and dark.
- **No new dependency, no new migration, no new operator env var.** Files under 600 lines.
- **OpenBot's code is read, not copied.** Behaviour only (`D:/tmp/OpenBot`, `7fce7ae17`).
- **Tests:** Go in WSL, `go test -race -count=1 -run '<names>' ./<touched package>/`; web on Windows, vitest on the touched files, then `npm run typecheck`, `npm run lint`, `npm run deadcode`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, hooks on, no AI attribution. `internal/webui/dist` is rebuilt when the plan lands. Push once, at the end.
- **Models:** `opus` for Tasks 1, 2 and 3, their reviews and the final review; `sonnet` for Task 4 and its review.
- **After each task:** its commit on the lab VM with `scripts/lab_vm_deploy.sh aura` (Task 1 also needs the sandbox image, see its step), the check driven by the real agent on the operator's phone and Chrome, then stop and look at it with the operator.

## Review Focus

1. **The phone is put down or the app is switched in the middle of a sign-in:** the page is as it was, still in the person's hands, and Aura has written nothing in it. Task 3.
2. **The view closes while Aura works, or two windows fight for it:** the page never stays at phone size with nobody watching. Tasks 1 and 3.
3. **The phone's keyboard corrects a word, takes a suggestion, or fills a password in:** the page receives exactly the final text. Task 2.
4. **A page with a captcha or a card form in another site's frame:** a tap reaches it, the keyboard does not jump up over it, and it can still be typed in. Task 2.
5. **An old conversation is opened, or the browser closed long ago:** no box starts, the card says "Chiuso". Task 4.

## Decisions taken while writing this plan

- **D1. Screenshots need no work.** A browser screenshot becomes a file, and `read_file` already shrinks every picture to 1024 px before the model sees it. The step the spec first asked for, a viewport set before the first screenshot, is dropped (operator, 2026-12-31).
- **D2. Input without control is refused, not ignored,** with 409 `not_in_control`. The two tests that pin "input takes the hold" change, and `prd.md` §12 (2026-10-09) is amended.
- **D3. Control belongs to the person, not to the stream.** A new viewer of the same identity and session inherits it, whether the old one dropped or was replaced by a second window. The registry's holder token is moved, never held twice.
- **D4. A dropped viewer keeps its relay** for the two minutes, so the reset at the end has something to go through.
- **D5. The view tells the server why it goes.** X, a change of page and an unmount send an explicit leave. Only a stream that ends without one gets the two minutes.
- **D6. "Continue" is sent by the chat's card,** which knows whether the turn runs and whether its last browser step was refused. Sent when no turn runs at the hand-back, or when the running turn ends with its last browser step failed. Otherwise Aura went on by herself.
- **D7. The page's size on a desktop follows the panel only in control;** below the `lg` breakpoint (`DESKTOP_QUERY`) it follows the screen from the moment the view opens.

## File structure

| File | Task | What it does |
|---|---|---|
| `docker/aura-sandbox/agent-browser.sh` | 1 | the flag, the frame limits, the quality |
| `docker/aura-sandbox/browser-relay.mjs` | 1, 2, 3, 4 | `view`, `view_reset`; `hold` and `fields`; `back`; `--once` |
| `internal/agui/browser_live.go` | 1, 3 | stream and input; split so it stays under 600 lines |
| `internal/agui/browser_live_sink.go` (new) | 1 | the relay's lines: newest frame wins, the rest in order |
| `internal/agui/browser_view.go` (new) | 1, 3 | the size, the back and the leave routes |
| `internal/agui/browser_control.go` | 1, 3 | control as a press; grace and the ten minutes |
| `internal/agui/browser_picture.go` (new) | 4 | the card's picture |
| `internal/browsercontrol/registry.go` | 3 | `Transfer` |
| `internal/sandbox/usersandbox/browser_admission.go` | 1, 4 | the measured memory; `RunningBrowser` |
| `cmd/aura/serve_browser_live.go` | 1, 3, 4 | the new routes, the picture's exec |
| `web/src/browserLive/BrowserLiveView.tsx` | 1, 3 | bar, strip, states |
| `web/src/browserLive/BrowserStage.tsx` (new) | 1, 2 | the page's picture, finger, mouse, keys |
| `web/src/browserLive/useBrowserLive.ts` | 1, 3 | stream and posts |
| `web/src/browserLive/useViewSize.ts` (new) | 1 | what size to ask for, and when |
| `web/src/browserLive/FirstControlNotice.tsx` (new) | 1 | the notice, once per device |
| `web/src/browserLive/softKeyboard.ts` (new) | 2 | pure rules: field under a tap, text typed, keyboard kind |
| `web/src/chat/browser/BrowserTurnCard.tsx`, `liveBrowserSession.ts` | 4 | the card and its words |
| `web/src/chat/browser/useHandBack.ts` (new) | 3 | "Ho finito nel navigatore, continua." |
| `web/src/components/computer-use.tsx` | 1 | deleted: its only user was the view |
| `web/src/i18n/resources.browserLive.ts` | 1-4 | the copy |

---

### Task 1: The page fits the screen, a finger scrolls it, and control is a press

**Files:** the Task 1 rows above. Tests: `internal/agui/browser_live_test.go`, `internal/agui/browser_view_test.go` (new), `cmd/aura/serve_browser_live_integration_test.go`, `web/src/browserLive/liveInput.test.ts`, `web/src/browserLive/BrowserLiveView.test.tsx` (new), `web/src/shell/ChatSidePanel.test.tsx`, `web/src/shell/useSidePanel` tests, `web/e2e/browser-sidecar-live.spec.ts`.

**Interfaces — produces:**
- Relay stdin, server only: `{"type":"view","width":n,"height":n}`, `{"type":"view_reset"}`. The relay turns them into `POST http://127.0.0.1:<port>/api/command` with `Origin: http://127.0.0.1:<port>` and `{"action":"viewport","width","height","deviceScaleFactor":1}`. A failure is dropped: the page keeps its size.
- `POST /api/browser/sessions/{session}/view` body `{"width":n,"height":n,"touch":bool}` → 204; 400 `invalid_size`; 409 `no_live_view`. Takes no control. Also sends `{"type":"config","maxFps":15|30}` to the relay.
- `POST /api/browser/sessions/{session}/view` body `{"reset":true}` → 204: 1280 × 577.
- `POST …/input` → 409 `not_in_control` when the caller's viewer does not hold the session. `browserInputTypes` loses `config`.
- `useBrowserLive(session): { state, send, take, release, resize }`, `take(): Promise<boolean>`, `resize(size: {width:number;height:number;touch:boolean} | null)`; `null` resets.
- `liveInput.ts`: `touchEvent(eventType: 'touchStart'|'touchMove'|'touchEnd'|'touchCancel', points: {x:number;y:number;id:number}[])` → `input_touch`. At most two points, so a pinch goes through.

- [ ] **Step 1: Failing Go tests.** `TestBrowserInputNeedsControl` (input before control: 409, body `not_in_control`, nothing written to the relay, `registry.Held` false; after `{"held":true}`: 204); `TestBrowserViewSetsTheSizeWithoutTakingControl` (the relay receives `view` 360×676 and `config` 15, `Held` false); `TestBrowserViewRefusesASizeOutsideTheBounds` (table: 319, 1281, 0, -1, a string, a fraction, missing height → 400, nothing written); `TestBrowserViewIsTheCallersOwn` (mallory → 409); `TestBrowserConfigIsNotTakenFromThePage` (400 `input_type_not_allowed`); `TestBrowserStreamEndResetsTheSize` (last viewer leaves → `view_reset` before the pipe closes; a replaced viewer → none).
- [ ] **Step 2: Failing sink tests.** `TestSinkKeepsOnlyTheNewestFrame` (100 frames with nobody reading, then one read: the 100th) and `TestSinkNeverDropsWhatIsNotAFrame` (a `url`, a `tabs` and a `relay_error` between frames all arrive, in order). The private sign-in's cleaning of addresses still applies to both.
- [ ] **Step 3: Implement in Go,** splitting the sink out of `browser_live.go`. `registerBrowserLiveRoutes` in `cmd/aura` gains the new route behind the same `RequireCapability`; grep for any test or contract that lists the routes and update it.
- [ ] **Step 4: Relay and entry script.** In `browser-relay.mjs` the page-side types stay `input_mouse`, `input_keyboard`, `input_touch`; `view`, `view_reset` and `config` are the server's. Extend the live integration test (`docker_integration`, real box): resize to 360 × 676, the next frame says `deviceWidth` 360 and its JPEG is at least 700 wide; after the stream ends, `innerWidth` is 1280.
- [ ] **Step 5: Failing web tests.** Before control: a tap and a drag send nothing, the strip shows "Lavora Aura" and "Prendi il controllo". First time: the notice, and "Ho capito" takes control; second time on the same device: control at once. In control: a drag sends `touchStart`, merged `touchMove`, `touchEnd` in order, and a `touchMove` still waiting is replaced, not queued. The bar has the back arrow's place, the site without `www.`, and "Riconsegna". On a desktop width no size is asked for before control; on a phone one is asked for on mount; the keyboard opening (`innerHeight` shrinks, width same, a field focused) asks for none. `chatgpt-…` sessions take control on their own once live. `autoOpen` of a browser below `lg` does nothing.
- [ ] **Step 6: Implement the web side.** The stage fills the space (the frame is as wide as it, top-aligned), `touch-action: none` in control. Coordinates still scale from `deviceWidth`. On the phone the view is the drawer's full screen with safe-area padding. Delete `computer-use.tsx` and its strings. The keyboard button stays for this task only.
- [ ] **Step 7: Run the touched tests, then the type, lint and dead-code checks.** Expected: green.
- [ ] **Step 8: Commit** `feat(browser): fit the page to the screen and make control a press`.
- [ ] **Step 9: Live.** The sandbox image is not part of `lab_vm_deploy.sh`: build it on the VM from the commit as `aura-sandbox:lab-<sha>` and point the lab's sandbox image at it, after reading `scripts/lab_vm_deploy.sh` for how `aura` is done; write the way back in the ledger before starting. Then spec acceptance 2, 3, 5 and 6, and:
  - `browserPeakMemory`: repeat `verification/2026-12-26-host-sized-limits.md`'s five sites with the flag. Raise the constant, with its comment and test, if the peak passes 600 MiB.
  - a full-page screenshot of a page about 5,000 px high, in a session nobody opened: write down what Aura does with the refusal.

### Task 2: Typing from the phone's keyboard

**Files:** `browser-relay.mjs`, `softKeyboard.ts` (new) and its test, `BrowserStage.tsx`, `liveInput.ts`, `useBrowserLive.ts`, `internal/agui/browser_control.go`.

**Interfaces**
- Consumes: Task 1's `take`/`release`, `touchEvent`.
- Produces: relay stdin `{"type":"hold","on":bool,"touch":bool}`, sent by the server when control is taken or released (`touch` from the viewer's last `view`). Relay stdout, only while held by touch, and only when it changed: `{"type":"fields","focused":null|{x,y,width,height,kind},"editable":[{x,y,width,height}]}`, at most 100 boxes. `kind` is one of `text password email url tel search number multiline frame`. The server passes it on as it is.
- `softKeyboard.ts`, no DOM: `readFields(message: unknown): PageFields | null`; `fieldAt(fields: PageFields, point: {x:number;y:number}): PageBox | null` (6 px of slop, never a `frame`); `typedSince(before: string, after: string): {deleted: number; inserted: string}`; `keyboardFor(kind): {inputMode; enterKeyHint}`.

- [ ] **Step 1: Failing unit tests for `softKeyboard.ts`.** `typedSince`: a letter added; a deletion at the end; `perche` → `perché` (one deleted, `é`); a suggestion that replaces a word; an emoji counted as one; a password filled in over the filler (nothing deleted, the whole text). `fieldAt`: inside, 6 px outside, 7 px outside, a focused frame. `readFields`: refuses a missing box, a negative size, a value that is not a number, an unknown `kind` becomes `text`.
- [ ] **Step 2: Failing component tests.** A tap on a field focuses the hidden input **inside the same event**; a tap elsewhere does not and blurs it; with no `fields` message, or with the focus in a `frame`, the round keyboard button is shown and otherwise not; the stage does not change size when the keyboard opens and moves up only as far as the field needs; Enter sends Enter; Backspace on an empty field sends Backspace; a hardware keyboard on a desktop still works as before.
- [ ] **Step 3: Implement.** The page-side script reads `input` (all text-like types), `textarea`, `[contenteditable]` and, inside open shadow roots, the same; only boxes in sight and larger than 4 × 4. It is a constant in the relay, with no input from outside. A page that throws gives no `fields`, which shows the button.
- [ ] **Step 4: Integration test on a real box:** a page with a text field, a password, a hidden input and a cross-origin frame. The message has two boxes, the right kinds, and the password's value appears nowhere in the relay's output.
- [ ] **Step 5: Run the touched tests and checks; commit** `feat(browser): open the phone's keyboard on a tapped field`.
- [ ] **Step 6: Live, on the operator's phone:** spec acceptance 4 up to the keyboard, with a word taken from the suggestions, an accented word, a deletion, and a page with a captcha in a frame.

### Task 3: Handing back, leaving and coming back

**Files:** `internal/browsercontrol/registry.go`, `browser_control.go`, `browser_view.go`, `browser_live.go`, `browser-relay.mjs`, `cmd/aura/serve_browser_live.go`, `BrowserLiveView.tsx`, `useBrowserLive.ts`, `useHandBack.ts` (new), `web/src/shell/sidePanelContext.ts`, `useSidePanel.ts`, `BrowserTurnCard.tsx`. Tests beside each.

**Interfaces**
- `func (r *Registry) Transfer(identityID, session string, from, to Holder) bool`: moves the hold without marking the session stale; false when `from` does not hold it.
- The stream's first line for a viewer that inherits control, and at every later change the person did not press: `{"type":"control","held":bool}`.
- `POST …/view` gains `{"leave":true}`: release, reset, no grace. Sent by X, by unmount (`fetch` with `keepalive`), never on `pagehide`.
- `POST …/back` → 204; 409 `not_in_control`. Relay stdin `{"type":"back"}` → `{"action":"back"}`.
- `hold on` also makes the relay run an empty `evaluate` every 60 s, which keeps the browser alive.
- `SidePanelSlot.handedBack: { session: string; seq: number } | null`.

- [ ] **Step 1: Failing registry test:** `TestTransferMovesTheHoldAndLeavesNothingStale`, and a holder that is not one moves nothing.
- [ ] **Step 2: Failing server tests, with a clock the test drives:** a dropped stream keeps `Held` true and sends no reset for 1 min 59 s, then releases, resets and ends the relay; a new stream at 60 s starts with `control held:true`, the old relay ends, and no reset is sent; `leave` does it all at once; two streams racing for the same grace leave one holder and one relay; ten minutes with no input release and say so on the stream, and an input at 9:59 starts them again; a server shutdown leaves no goroutine (goleak) and no relay.
- [ ] **Step 3: Implement in Go.** The grace belongs to `browserViewers`: a lingering viewer keeps its pipe and handle, `claim` takes over a lingering one exactly like a live one, plus `Transfer`.
- [ ] **Step 4: Failing web tests.** `useHandBack`: no turn running → the text is sent once; a running turn that ends with its last browser step failed → sent once at its end; a running turn that ends well → never; a change of conversation in between → never; the chat refuses the text → tried again when it is free, once. X → never. On `/browser/{session}` "Torna alla chat e dille di continuare." shows instead. `disconnected` offers "Riprova", `taken_over` offers "Riportalo qui", and both reopen the stream.
- [ ] **Step 5: Implement the web side,** with the back arrow live. A page that comes back into view with its stream gone reopens it by itself once before showing "Collegamento interrotto."
- [ ] **Step 6: Run the touched tests and checks; commit** `feat(browser): keep the page through a break and let Aura go on when it is handed back`.
- [ ] **Step 7: Live:** spec acceptance 4 whole, 5, and 7. The sign-in is a test account on a site of the operator's choice, typed by the operator. In the middle of it, a minute in another app. Then a phone left in control for eleven minutes: Aura has the page again, and the browser closes three minutes later.

### Task 4: The card in the chat

**Files:** `browser-relay.mjs`, `internal/agui/browser_picture.go` (new), `browser_admission.go`, `cmd/aura/serve_browser_live.go`, `BrowserTurnCard.tsx`, `liveBrowserSession.ts`, `resources.browserLive.ts`. Tests beside each.

**Interfaces**
- `func (r *SandboxRouter) RunningBrowser(ctx context.Context) (BoxHandle, bool, error)`: the caller's running browser box; never starts, resumes or watches one.
- `type BrowserPicture interface { Picture(ctx context.Context, session string) ([]byte, error) }`, with `agui.ErrNoBrowser` when there is no box or no session. The relay's `--once` mode prints one frame and exits within 3 s.
- `GET /api/browser/sessions/{session}/picture` → `image/jpeg`, `Cache-Control: no-store`; 404 `no_browser`; 409 `in_control` while held; 404 for `chatgpt-…`.
- `stepWords(step: TurnBrowserStep, site: string): { key: string; site: string }`: `open`, `tab_new`, `back`, `forward`, `reload` → "Sta aprendo"; `read`, `snapshot`, `get_*`, `screenshot`, `scroll`, `wait_*` → "Sta leggendo"; `fill`, `type`, `select`, `check`, `uncheck`, `press` → "Sta compilando"; anything else → "Sta usando".

- [ ] **Step 1: Failing Go tests.** The picture is the caller's own; no running box → 404 and the router never resolved one; held → 409; a relay that hangs → 404 after 3 s, its exec killed; an open view is not replaced by a picture.
- [ ] **Step 2: Failing web tests.** Each row of the spec's card table, by its Italian text. No tool or session name in any state. A picture is asked for when the step changes, not on a timer, only by the latest turn's card and only when the tab is in sight; a 404 with the turn over reads "Chiuso"; a failed picture shows the card without one, with no empty box. No "Apri" while the panel shows this session.
- [ ] **Step 3: Implement; the picture has a fixed 16:9 frame, cut from the top.**
- [ ] **Step 4: Run the touched tests and checks; commit** `feat(browser): show the page Aura is on in the chat`.
- [ ] **Step 5: Live:** spec acceptance 1, then an old conversation opened with no browser box running: `docker ps` shows none started.

### Task 5: Closing

- [ ] **Step 1: The final whole-branch review** (`opus`), and its fixes.
- [ ] **Step 2: The rest of the acceptance on the VM,** 8 on the phone's mobile network: rate and weight written down.
- [ ] **Step 3: The records.** `prd.md` §12: a dated amendment with the measurements, what changed in the 2026-10-09 ruling (input no longer takes control; the hold outlives the stream), and what is not proven (Apple, webmail's memory). `docs/superpowers/verification/2026-12-31-browser-view.md`. The roadmap: this plan's row out, what it owes in; [browser-takeover](2026-10-09-browser-takeover.md)'s acceptance 1-5 read again against this view.
- [ ] **Step 4: Rebuild `internal/webui/dist`, land, push once,** all jobs green on that commit. The sandbox image is published by its own workflow: the VM goes back to published images, sandbox included, and the phone is checked once more on them.
