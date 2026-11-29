# Message drafts after the unified approval Phase 1 (2026-11-29)

Phase 1 of the unified tool approval plan rewrote the pause and park machinery that message drafts share. A
draft park round now commits its assistant turn, its pause rows and its records in one transaction before any
sibling runs (ruling T3-I2). A call held behind a parked one carries `held` (migration 0163). The cockpit
proof of 2026-11-27 (`2026-11-27-message-drafts-cockpit.md`) therefore no longer covered the code. This run
repeats every check it made, on the Phase 1 tree, and adds the checks Phase 1 calls for. Every check the
11-27 run made held. The new checks found one defect in the cockpit bundle and one in the runner, the
second with two visible effects.

## Tree and stack

| | |
|---|---|
| Tree | `55da63e84` (all of Phase 1 and its fixes), from a clean `git archive` export, never the working tree. `aura serve` reports `build_commit` `55da63e84` |
| Cockpit | **Not the tracked `internal/webui/dist`**: that bundle cannot render (defect 1). Every cockpit check below ran on a bundle built on Linux (WSL) from the same tree's `web/src` with `npm run build`, using the repo's installed `node_modules` rather than `npm ci`, and embedded in a binary built from the export |
| Clock | every time below is UTC |
| Stack | throwaway containers on non-default ports: Postgres 18.6 (`aura_e2e`, 138 migrations, head 0163), ArcadeDB 26.11.1, llama.cpp `server-b11960` CPU with EmbeddingGemma (fingerprint checked at boot); profile `single_user_hardened`; no memory sidecar |
| PIM | the skill's `pim_up.sh`: GreenMail (`operator@aura.test`, `colleague@aura.test`) and `aura-pim-mcp:68f8935…`, the tree's compose pin, on the host network. Installed with `aura mcp install calendar` and mounted with 29 tools, as on 11-27 |
| Model | the hand endpoint of `aura-model-in-the-loop`: every model answer was written by hand |
| Operator | headless Chromium through Playwright on the cockpit, `it-IT`, signed in as the bootstrapped operator. The skill's `cockpit.py` was used for the API-only checks |
| Standing grant | an `aura.gateway_approval_grants` row (`calendar__send_email`, action `''`) inserted before the first turn: an "always" approval for the tool, as on 11-27 |
| Docker | Docker Desktop, where 11-27 had dockerd inside a container. That needed one bind change; see "Bring-up" |

## The 2026-11-27 checks, repeated

Conversation A. The model called `calendar__send_email` twice in one message: `e1` to the mistyped
`colleage@aura.test`, and `e2` to `colleague@aura.test` with subject "Bozza B da non inviare".

| Step | Result | Verdict |
|---|---|---|
| Two messages under an "always" grant | 2 drafts, 2 pause rows, 2 cards ([screenshot](2026-11-29-message-drafts-after-unified-approval/two-cards.png)). The assistant turn and both pause rows share one commit timestamp (10:06:30.682). The grant bypassed nothing, and no `aura.tool_approvals` row was written | PASS |
| Edit both fields and send one | `e1`: To changed to `colleague@aura.test`, subject and body changed. The draft row's `effective_args` hold the edited values, and the message that arrived carries them | PASS |
| Double click on Send | 2 POSTs: the second was answered `409` 6 ms after the dispatch began, the first `200`. In `aura.tool_invocations`: one `start` and one `end ok` for `e1` | PASS |
| Decline the other | `e2` `declined`, no tool invocation | PASS |
| The run resumes only when both are answered | no `/agent/run` after the send; one after the decline, and the model's request held both results | PASS |
| What the model read for the edited send | `The operator edited your message before approving it. These fields differ from your call: to = ["colleague@aura.test"]; subject = …; body = ….`, then the send result | PASS |
| An unedited send | the model read the send's result alone (`s2`, conversation C below) | PASS |
| Stale tab | `POST /api/message-drafts/{e1}/resolve {"action":"send"}` after the send: `404 message review not found or already resolved`; still one `start` | PASS |
| Expiry | `e3` aged past `expires_at`: the card read "Questa revisione è scaduta. Chiedi ad Aura di preparare un nuovo messaggio." and offered no Send. A direct send got `404`; `e3` is `expired`, with no tool invocation. After "Continua la conversazione" the model read "message review expired without sending" | PASS |
| No session | `GET /api/message-drafts` and `POST …/resolve` without a session: `401` and `401` | PASS |
| Reload | no card left. The three send rows read "Completato", with the edit line and send result, "user declined to send the message", and "message review expired without sending" ([screenshot](2026-11-29-message-drafts-after-unified-approval/receipts-after-reload.png)) | PASS |
| The edited row after a reload | REQUEST shows the model's own call (`colleage@`, "alle 10"); RESULT opens with the edit line | PASS |

## The checks Phase 1 calls for

**A draft park round with a sibling.** Conversation B. The model wrote `[g1 calendar__get_emails, s1
calendar__send_email]` in one message. MCP calls never form an independent batch, so the read placed before
the parked call runs after the commit. GreenMail was paused (`docker pause`) beforehand, so the read hung
in mid-flight.

| Check | Result | Verdict |
|---|---|---|
| The draft's pause row exists before the sibling runs | draft row 10:13:28.111. The pause row and the assistant turn (both calls) carry `created_at` 10:13:28.126: one transaction, whose start that is, not its commit. The sibling's ledger `start` is 10:13:28.137. The ordering is the code's: the runner commits the park round in `persistEvent` (`runner_persist.go:141-144`) inside the loop body over the agent's events (`runner.go:376-386`), so the agent's `yield` of the `ParkedTurn` returns, and the siblings dispatch, only after the commit. Measured: the pause row was visible from another connection throughout the 60 s the sibling hung. The 0.5 s probe saw both appear in one step, so it does not order them | PASS |
| The card exists before the sibling ends | the card was on screen at 10:13:31.5 while `calendar__get_emails` still read "In corso" ([screenshot](2026-11-29-message-drafts-after-unified-approval/card-during-sibling.png)) | PASS |
| A stop mid-sibling still leaves the card: measured as a **run cancel**, not a consumer that stops reading | conversation C, same batch (`g2`, `s2`). The run was cancelled 3 s into the hung read, through `POST /agent/runs/{run}/cancel`, the request the cockpit's Stop button makes. The consumer kept reading: `g2`'s tool turn was written, `error: context canceled`, and the turn ended `ask_user_pause`. `s2` stayed `pending`, its pause row open, and no interrupted turn was written. The card was there live and after a reload ([screenshot](2026-11-29-message-drafts-after-unified-approval/card-after-stop-reload.png)) | PASS (run cancel) |
| After a send, exactly one message lands | `s2` sent from the card: one `start`, one `end ok`, and `colleague@` went from 1 to 2 messages ("Bozza E"). `s1` sent later: one `start`, one `end ok`, 2 to 3 ("Bozza D"). A second resolve of `s2` got `409 conversation busy` while the resumed run was live, then `404` once it ended | PASS |
| The model's view after the stop | `g2` "error: context canceled", then the send result for `s2` | PASS |

**Two drafts in one round, one sent and one declined.** Conversation A sent the edited `e1` and declined
`e2`. Both drafts were addressed to a GreenMail user, so a send of the declined one would have arrived.
`colleague@` received `e1` only, and "Bozza B" never arrived. **PASS.**

**A reload while the draft card is open.** Conversation D: `[s3 send_email, g3 get_emails]`, the read placed
after the parked call. The card was still there after a reload. It was declined once from the card
(`200`), and a second decline and a send after it both got `404`. Nothing reached the mailbox. **PASS.**

**The held call (migration 0163).** Same conversation D. `g3` was answered "Not run: this call comes after
calendar__send_email in a batch that runs in order…". Its tool turn has `held = t` and no ledger row. The
cockpit showed "Non eseguita" live and after a reload
([screenshot](2026-11-29-message-drafts-after-unified-approval/held-not-run-after-reload.png)). **PASS.**

## The controlled inbox

Read over IMAP, read-only, at the end:

| Mailbox | Messages |
|---|---|
| `colleague@aura.test` | 3: `e1` with the operator's edited subject and body, then "Bozza E" (`s2`), then "Bozza D" (`s1`) |
| `operator@aura.test` | the 3 seeded messages, unchanged |
| Never delivered | "Bozza B" (`e2`, declined), "Bozza C" (`e3`, expired), "Bozza F" (`s3`, declined) |

Across the run: 3 drafts approved, 3 dispatches, 3 deliveries; no pause row left open.

## Defects

**1. The tracked cockpit bundle cannot render.** At `24602e376`, the tip of `internal/webui/dist` on master
through `55da63e84`, every route crashes with `TypeError: Cannot read properties of null (reading
'useMemoCache')`, from `jsx-runtime-DOFwrRoW.js` ([screenshot](2026-11-29-message-drafts-after-unified-approval/tracked-bundle-crash.png)).
Signing in works (`200`), so the API is not involved. The bundle holds two copies of React 19.3.1. One is
inlined in `assistant-rendering-BJmuEUVE.js`, which renders the app; the other is in `react-B1h3hF6W.js`,
which the React Compiler runtime reads. Of the twelve `dist` rebuilds back to `cd8cfa02e`, only `24602e376`
has the second copy. Its commit message says it was "Built from Windows". A Linux build of the same
`web/src` has one copy and renders. The appliance image and CI's `web-e2e` build their own bundle, so a
binary built straight from the tree is what serves this one: `go build ./cmd/aura`, and this skill's
procedure. Suspected: the Windows build resolved `react` twice. That is not proven.

**2. A background tool's completion wakes a conversation whose only open pause is a draft, and the model is
told the pending send's result is unknown after a crash.** Conversation B: `g1` hit Aura's 60 s tool
deadline and was moved to the background (`"status":"in_progress"`), and the round ended on `s1`'s card.
When GreenMail resumed, the background call finished, and at 10:17:13 the completion notice started a turn
in B while `s1` was still `pending` with its pause row open. In the history sent to the model, `s1`'s result
was `error: previous result unknown after crash recovery for tool "calendar__send_email"; verify before
re-running this tool call.`, with the completion notice appended inside that same tool message. Nothing had
crashed, and nothing had been sent. The wake is not held because `openParkedTurnOn` counts a turn as parked
only through `aura.tool_approvals` records. `commitParkedTurn` writes a record only for a pause with
`Approval != nil`, and a draft has none. Suspected:
- `internal/runner/tool_approval_open.go:82-84`, read by `holdBehindParkedTurn` from
  `internal/runner/runner_steer_wake.go:65`;
- `internal/runner/tool_approval_park.go:37-38`;
- the stand-in itself, in `internal/conversations/store_helpers.go:330-333`, whose open set
  (`parkedTurnPlan.openCalls`, `tool_approval_run.go:88-96`) comes from records only.

**3. Same cause: the send result of that draft never reaches the model.** The operator then sent `s1` from
the card, which was still open. The mail arrived once, with one `start` and one `end ok`. Its tool turn
(seq 9) was appended under parent 8, after the wake turn's reply. On the next load it is dropped as an
orphan: the model's following request still answers `s1` with the crash-recovery stand-in and has no send
result. After a reload, the cockpit row reads "Errore" with the same text
([screenshot](2026-11-29-message-drafts-after-unified-approval/sent-row-reads-crash-recovery.png)), for a
draft whose row is `sent` and whose mail was delivered. A model that follows "verify before re-running" may
send it again; here it was told by hand not to.

## Bring-up

- **On Docker Desktop, the PIM could not reach Aura until Aura's listener bound IPv6 too.** Over Docker
  Desktop's host networking, a .NET dual-mode connect to `::ffff:127.0.0.1` is forwarded over IPv6 and
  refused by a listener bound only to `127.0.0.1`. Measured with Python's sockets, and in the capture
  as RST from the forwarder. The PIM therefore never read Aura's JWKS (`IDX10500`), and `calendar` failed
  to mount ("this identity has not authorized this server"). With `AURA_AGUI_BIND='[::]:9080'` it mounted
  29 tools. The issuer stays `http://127.0.0.1:9080`.
- A first-party mount that fails this way is not retried: each attempt needed a daemon restart.

## Observations, not defects of this run

- **The cockpit's Stop button is disabled while a draft card is pending** (`approvalLocked`), while the banner
  above the card says "premi Ferma". The consumer stop above therefore went through the endpoint.
- **Text written beside a tool call is not stored with the turn**: the assistant turn's `content` is empty.
  This holds for a park round (A's `e3`, whose text was not on screen after the run) and for an ordinary
  tool round (B's `tool_search`, whose text did show live). The agent's history drops it in both cases,
  as it already did before Phase 1 (`llm_agent.go:510` at `08886a21f`).

## What this does not show

- **A real model.** Every answer was mine. A real model may re-send after the crash-recovery text of
  defects 2 and 3; whether it does was not measured.
- **The tracked bundle's behaviour apart from the crash**, and why the Windows build duplicated React. The
  cockpit checks ran on a Linux build of the same source.
- **A consumer that stops reading mid-sibling.** The stop above was a run cancel, and the consumer kept
  reading. A consumer that abandons the stream is covered only by
  `TestConsumerStopDuringASiblingAppendsNoInterruptedTurn`.
- **Whether defects 2 and 3 predate Phase 1.** The pre-Phase-1 tree was not run. By reading `08886a21f`:
  `WakeWithSteer` held for nothing, and the history repair stood in for every unanswered call, so the
  mechanism is older. Phase 1 added the hold (`holdBehindParkedTurn`, D4.5), which keys on records a draft
  never writes. It also made a draft round's sibling run, and so able to be backgrounded.
- **A sibling that fails on its own** (not a timeout or a cancel), **a crash between the park commit and the
  sibling's result**, and a stop while the read is in the background.
- **WhatsApp, a foreign identity, a public share, an ambiguous (`uncertain`) delivery, and the lab VM**, as
  on 11-27.
- **The operator's hands.** Playwright drove the cockpit; timing is a script's.
