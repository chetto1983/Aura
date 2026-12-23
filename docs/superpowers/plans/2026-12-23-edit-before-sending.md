# Edit a message before it goes out — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every message that leaves Aura can be corrected in its approval card and sent with "Invia", in the thread or in the panel, through one path.

**Architecture:**
- **Declaration.** The MCP server names a message's text in `_meta.message_fields`. The bridge keeps it on the tool's spec beside `recipient_fields`. The gateway narrows it, at park time, to the fields this call lets the person change, and the record keeps that list.
- **Edit.** The accept may carry `edits`. `DecideTx` applies them to the stored arguments, the fingerprint, the card and the brief in the transaction that takes the decision. The continuation runs the record, as today.
- **WhatsApp.** Its immediate send stops being a draft and becomes an approval. The draft store keeps scheduled messages only.
- **Panel.** A row of "Da decidere" opens on the same card. Deciding there makes the server continue that conversation, as a decision on Telegram does.

**Tech Stack:** Go 1.27, Postgres (RLS), sqlc; React 19 with the React Compiler, TanStack Query, react-i18next, vitest, Playwright; the Gofer fork (Go); the WhatsApp fork (Python, FastMCP).

**Spec:** `docs/superpowers/specs/2026-12-22-edit-before-sending-design.md`.

## Global Constraints

- **Starts after** `2026-12-22-compact-cards.md` is closed and pushed. Task 4 also starts from the follow-ups session's panel commits.
- **No per-server code in Aura.** No tool or server name in the new code. What a tool is comes from what its server declares.
- **Recipients are never editable.** Not in the card, not in the request.
- **What runs is what the card showed.** An edit is applied whole or the decision is not taken.
- **Copy** (EN and IT, both, or the parity gate fails):

  | Key | Italian | English |
  |---|---|---|
  | `approval.message.send` | `Invia` | `Send` |
  | `approval.message.decline` | `Non inviare` | `Don't send` |
  | `approval.message.sent` / `.notSent` | `Inviata` / `Non inviata` | `Sent` / `Not sent` |
  | `approval.edit.open` | `Modifica` | `Edit` |
  | `approval.edit.save` / `.cancel` | `Salva` / `Annulla` | `Save` / `Cancel` |
  | `approval.edit.edited` | `Modificato` | `Edited` |
  | `approval.edit.empty` | `Questo campo non può restare vuoto.` | `This field cannot be empty.` |
  | `approval.edit.loadError` | `Non riesco a leggere il testo intero. Riprova.` | `The full text could not be read. Try again.` |

  "Inviata" is the outcome of the decision on a shared card's line, not proof of delivery: the tool's row says how the send ended.
- **Buttons** 44 px, sizes in rem, `components/ui/*` only. Files ≤600 LOC.
- **Migration number:** `ls internal/db/migrations | tail -1` at landing, never from this file.
- **Tests:** Go from WSL, `time go test -race -count=1 -run '<names>' ./<package>/`; web from `D:\Aura\web`, touched files only. Integration tests against a disposable database only.
- **Commits:** one per task, by pathspec from WSL, no AI attribution. `internal/webui/dist` rebuilt with the task, after asking the other sessions.
- **Forks:** aligned with upstream first. Gofer's image is built by its own CI; its pin moves in `compose.yaml` with the payload manifest regenerated.
- **VM:** test messages carry `[aura-misura]` and go only to the operator's own addresses. **Tasks 2 and 3 really send**: the operator says yes at that time. After each task: verification file.
- **Models:** `opus` for Tasks 1-3 and the final review, `sonnet` for Task 4 and re-reviews.

## Review Focus

1. **A decision with an edit that races a plain one** from Telegram. One wins whole; the loser changes nothing, not even the stored text. Task 2.
2. **A cut value.** A 20 KB body shows 16 KB on the card. Editing the subject must send the whole body, and editing the body must start from the whole text. Task 2.
3. **Characters the card does not show** (a zero-width space, a trailing line). An untouched field runs byte for byte as the model wrote it. Task 2.
4. **A WhatsApp send whose result never came back.** It is recorded as unknown, the model is told not to retry, and a longer permission does not send it again. Task 3.
5. **A decision from the panel, then the page is closed.** The accepted call still runs, once. Task 4.

## Decisions taken while writing this plan

- **The record keeps `message_fields text[]`:** NULL for a call that is not a message, empty for a message with nothing to edit, else the editable names in order. The gateway computes it once, at park: declared, carried by the call as a non-empty string, not a recipient field, not `writeOnly`. The accept checks against the record alone, so a changed declaration cannot widen a waiting card.
- **A call that reaches nobody is not a message:** NULL only when its recipients were read without error and there are none, hidden ones included, such as an event with no guests. Recipients Aura cannot read mean a message (Task 1 review, 2026-12-23): Go's `net/mail` refuses `info@acme.it <info@acme.it>`, `Banco: Avisos <a@example.com>` and `b@x.it; c@x.it`, and Gofer sends the first two. Recipient and `message_unless` arguments are matched in any letter case, and a disagreement counts as a message. The closed line of such a card names nobody; the open card shows the value as it is.
- **A message is reviewed on every profile.** `Gateway.Review` asks nothing on a non-strict profile, while today's WhatsApp review runs on all of them. The rule becomes one for all: a call that is a message parks on every profile. Mail gains a card on the non-strict ones.
- **A boolean can make a call not a message.** `reply_to_message` and `forward_message` take `draft_only`, which saves and sends nothing, and "Invia" would be false there. The server names it in `_meta.message_unless`; with that argument true the call keeps today's words.
- **The card is rewritten from its own text.** `approvaltext` gains the inverse of what it prints: it reads the card's pairs, replaces the edited ones, and fits them again. No tool schema is needed at accept, and a masked value stays masked. A new value drops invisible characters as the gateway's do. The counts of what was cut are carried over for every value that was not edited: a body cut at 16 KB still says so after its subject changed.
- **Size:** the arguments after an edit are at most 256 KB, as a WhatsApp draft's are today.
- **The note to the model** is not `ran_note`: its bound is 4096 and it rides inside the untrusted frame. A new `operator_edits jsonb` on the record holds the changed fields with the values sent. The continuation builds the note from it, outside the frame. `internal/agent/trust.go` learns to read a result that starts with it: its frame pattern is anchored at both ends, so without that the tool row would show the raw envelope after a reload. A look-alike note inside a tool's own text is defused, as the other host notes are.
- **What people see comes from the record,** never from the model's note: the history, the live frame and the Activity row get the edited values as a field.
- **Whole values** come from `GET /api/approvals/{token}/message`, owner-scoped, pending only, editable fields only. The list, polled every 5 s, does not grow.
- **The edited text lives in a small store above the cards**, keyed by token, so the thread and the panel show the same edit. It is dropped when the token leaves the list.
- **The server continues after a panel decision.** The resolve takes `"continue": true`. When the decision closed the conversation's last pause, the server starts the detached run itself. A run started by the page would be lost with the page, and a late retry with nothing accepted would make Aura answer twice. The open thread keeps starting its own run and does not send the flag.
- **The recipe's identity stays when its table goes.** `Spec.TrustedRecipeSource` is set today only for recipes with a risk table. Scheduled WhatsApp messages and stored consents are found by it, so it is set from the mount's own recipe instead.

## Carried over from the compact cards plan

Found by its last reviews, in files these tasks touch. Each goes in the task that opens its file.

- `web/src/approvals/useThreadMessageDrafts.ts`: a draft answered in chat A, with B opened and A opened again before the reply, resumes B's run. It must resume the answered thread's.
- `web/src/chat/ExternalStoreChat_history.ts`: the same steps leave A without its sibling branches until a reload. A language switch reads the history again, which unmounts the cards and loses the text typed in one.
- A history read that never ends leaves the composer locked with no card.
- A tool other than the shell, stopped half way, is recorded as `error` and reads "Non riuscito". A send may have left: it belongs with the *unknown* result of Task 3.
- Two identical sends approved together: the second is suppressed as a duplicate and reads "Fatto".
- A WhatsApp draft answered while the history still loads, then the chat left: the message goes, and Aura does not go on (Task 2 review, 2026-12-23). Task 4.
- The last approval's reply lost, or its chat left first: the approved call does not run and nothing says so.
- A card for `mail__delete_messages` shows message numbers only.

## File structure

| File | Responsibility |
|---|---|
| `internal/agent/mcptools/bridge.go`, `internal/agent/tools/spec.go` | `MessageFields` read from `_meta` |
| `internal/gateway/message_fields.go` (new) | the fields this call lets the person change |
| `internal/db/migrations/<next>_tool_approval_edits.{up,down}.sql` (new) | `message_fields`, `operator_edits` |
| `internal/approvaltext/presentation_edit.go` (new) | the card with edited values |
| `internal/toolapprovals/edits.go` (new) | validate and apply `edits` to a record |
| `internal/agui/approval_message_api.go` (new) | the whole values |
| `web/src/approvals/messageEdits.ts` (new) | the store of edits by token |
| `web/src/approvals/MessageFieldsEditor.tsx` (new) | the inputs, Salva, Annulla |
| `internal/agui/approval_continue.go` (new) | the server's own continuation after a panel decision |
| `web/src/activity/PendingRow.tsx` (new) | a row that opens on its card |

---

### Task 1: A message says "Invia", and shows its subject

**Files:**
- Gofer fork: `internal/handler/mcp_reply_recipients.go`, `mcp_tools_mail_write.go`, `mcp_tools_calendar.go`, `mcp_tools_calendar_update.go` and their tests
- Modify: `internal/agent/mcptools/bridge.go`, `internal/agent/tools/spec.go`, `internal/agent/event.go`, `internal/agent/llm_agent_approval.go`, `internal/runner/tool_approval_park.go`, `internal/toolapprovals/store.go`, `internal/db/queries/tool_approvals.sql`, `internal/agui/approvals_api.go`, `internal/channels/telegram/hitl.go`, `web/src/approvals/{useApprovals.ts,ApprovalAnswers.tsx,ApprovalGroupCard.tsx}`, `web/src/i18n/resources.approval.ts`, `compose.yaml`
- Create: `internal/gateway/message_fields.go`, the migration

**Interfaces:**
- Produces:
  - `tools.Spec.MessageFields []string` with `DeclaresMessage bool` (an empty list is a declaration) and `MessageUnless []string`
  - `func MessageFields(spec tools.Spec, raw json.RawMessage) []string` in `gateway`: nil = not a message, empty = nothing to edit
  - `toolapprovals.Input.MessageFields []string`; `Heading.MessageFields []string`, `Heading.Subject string`
  - `approvalItem.message` = `{"fields": ["subject","body"], "subject": "…"}`, absent when not a message. `subject` is the first editable field's value, one line, 120 characters at most.

- [ ] **Step 1: Gofer, test first.** `message_fields` in `tools/list`: `subject, body, html_body` on `send_message`; `body, html_body` on `reply_to_message` and `forward_message`, plus `subject` where the tool has one; the title and description on `create_event` and `update_event`; an empty list on `respond_to_event`; nothing on `delete_event`; `message_unless: ["draft_only"]` on the two that take it. A call with both `body` and `html_body` is refused with a sentence that says to send one: checked on the tool's input, since a reply adds the quoted text to `body` by itself. Commit on `aura`, push the fork, let its CI build the image.
- [ ] **Step 2: Bridge, test first.** The cases of the `recipient_fields` test, plus: an empty list is kept as a declaration; a tool that is not Destructive declares nothing.
- [ ] **Step 3: `gateway.MessageFields`, test first.** Drops a recipient field, a `writeOnly` one, one the call omits, one that is empty or not a string; nil when the call names no recipient or a `message_unless` argument is true; keeps the declared order. `Review` parks a message on the strict and the other profiles.
- [ ] **Step 4: Migration and record.** `message_fields text[]`, `operator_edits jsonb NOT NULL DEFAULT '{}'`. Round trip nil / empty / two names. The down migration drops both.
- [ ] **Step 5: API and cockpit, test first.** For a message: "Invia" and "Non inviare" with the durations in the menu; a closed line shows recipient and subject; its outcome reads "Inviata" / "Non inviata". For a deletion, a shell command and a plugin: today's words.
- [ ] **Step 6: Telegram, test first.** The "once" button reads "Invia", the refusal "Non inviare"; the longer scopes keep their words.
- [ ] **Step 7: Pin the image,** regenerate the payload manifest, build the dist, run the touched tests, typecheck, lint, knip; Playwright on mocks for the shared card. Commit ("Name a message's answers Send and Don't send").
- [ ] **Step 8: VM.** Gofer's new image, then three parallel mails to the operator's own address with different subjects: told apart while closed; declined. An event with a guest (the operator's second address) and one without: the words differ; declined.

### Task 2: Correct a mail in its card and send it

**Files:**
- Create: `internal/approvaltext/presentation_edit.go`, `internal/toolapprovals/edits.go`, `internal/agui/approval_message_api.go`, `web/src/approvals/messageEdits.ts`, `web/src/approvals/MessageFieldsEditor.tsx`, `web/e2e/approval-edit.spec.ts`
- Modify: `internal/runner/{runner_resume.go,resume_committer.go,tool_approval_resume.go,tool_approval_run.go}`, `internal/askuser` (the card of a resumed pause), `internal/agent/{llm_agent_tool.go,trust.go,tools/approved_call.go}`, `internal/agui/approvals_api.go`, the snapshot, the live frame and the activity read in `internal/agui`, `web/src/approvals/{useApprovalAnswer.ts,ApprovalValues.tsx,ApprovalGroupCard.tsx,useThreadApprovals.ts}`, `web/src/activity/ApprovalsTab.tsx`, `web/src/chat/ToolActivityCard.tsx`

**Interfaces:**
- Consumes: Task 1's `message_fields` on the record and `message.fields` on the item.
- Produces:
  - `runner.ResponseInput.Edits map[string]string`
  - `toolapprovals.ApplyEdits(rec Record, edits map[string]string) (args json.RawMessage, changed map[string]string, err error)` with `ErrInvalidEdit`
  - `approvaltext.WithGatewayArgs(p Presentation, edits map[string]string) Presentation`
  - `tools.ApprovedCall.OperatorEdits map[string]string`
  - `GET /api/approvals/{token}/message` → `{"fields":[{"name":"subject","value":"…"}]}`
  - `useMessageEdit(token)` → `{ values, edited, save(values), clear() }`

- [ ] **Step 1: `ApplyEdits`, test first.** Applied: one field, two fields, an equal value (not a change). Refused with nothing applied: a name not in `message_fields`, a recipient, an empty or blank value, more than 256 KB in all, a NUL. `WithGatewayArgs`: the cut count of an unedited value survives; a masked value stays masked. Untouched values stay byte for byte, zero-width characters included. JSON → jsonb → JSON round trip.
- [ ] **Step 2: The decision, test first (integration).** In one transaction: arguments, fingerprint, `operator_edits`, brief and the pause's card change with the status. A plain accept that wins the race leaves the text as it was and the edited one gets `ErrPauseNotFound`. A failure after the decision rolls everything back. `edits` with decline or cancel is refused. Telegram's accept carries none. After a restart between the park and the accept, the edit applies and runs once.
- [ ] **Step 3: The route, test first.** 400 for each refusal, with no decision taken and the field named, never its value. The same idempotency key with another text is a conflict (the whole body is already part of it: a test, no code). A foreign token is 404. The values route: pending and owned only, editable fields only, whole beyond the card's 16 KB.
- [ ] **Step 4: The model's note, test first.** The tool result starts, outside the untrusted frame and inside Aura's own `<aura_note nonce>` tag (review, 2026-12-23), with "The operator edited your message before approving it. These fields differ from your call:" and each changed value, whole up to 16 KB each. None on a call that did not run. `PlainToolOutput` strips it, for a framed and an unframed result, and a forged one in a tool's text is defused. The dispatched arguments are the edited ones, and the gateway's reservation accepts them.
- [ ] **Step 5: The card, test first.** The pencil appears only with editable fields and an unanswered line. It loads the values; a failed read says so and changes nothing. Salva shows the new values and "Modificato"; Annulla restores; Invia is off while the fields are open; an empty field blocks Salva with its sentence. Only changed fields are sent. No other line opens by itself while the editor is open. A 409 keeps the edit. The pause of 600 ms still holds.
- [ ] **Step 6: The record in words, test first.** The history row says "Modificato" with the sent values; so does the tool's row in the thread, live and after a reload.
- [ ] **Step 7: Playwright on mocks,** desktop and 390 px: a 40-line mail edited and sent, one request, its body; Escape and the keyboard; the phone keyboard's viewport does not hide Salva.
- [ ] **Step 8: Build, commit** ("Edit a message in its approval card").
- [ ] **Step 9: VM, real sends to the operator's own address** after their yes: a mail edited in subject and body, sent, read in the mailbox; Aura asked what it sent; a reply edited and sent; a second page that sends without the edit while the first is editing.

### Task 3: WhatsApp on the same card

**Files:**
- WhatsApp fork: `whatsapp-mcp-server/main.py` and its tests
- Modify: `internal/agent/mcptools/bridge_risk.go`, `internal/consent/destinations.go`, `internal/gateway/{message_draft.go,review.go}`, `internal/agent/{llm_agent_approval.go,llm_agent_message_draft.go}`, `internal/runner/{runner_persist.go,tool_approval_run.go}`, `internal/messagedrafts/*`, `cmd/aura/*` wiring, `web/src/approvals/{MessageDraftCard.tsx,useThreadMessageDrafts.ts}`, `compose.yaml`

**Interfaces:**
- Consumes: Tasks 1 and 2.
- Produces:
  - `toolapprovals.CallResult` with a third value, *unknown*, for a message whose send may have happened.
  - a guard for the turn: after a message ended unknown, another call of the same tool to any of the same recipients is refused until the person writes again.

- [ ] **Step 1: The fork, test first** (built on 2026-12-23, commits `374af55`, `d3391be`, `1c2a8af` on the fork's main, review approved; image and pin still owed). Annotations on every tool (reads `readOnlyHint`, sends `destructiveHint: true`), `recipient_fields: ["recipient"]` on the four sends, `message_fields: ["message"]` on `send_message` and `[]` on the other three. **Errors:** today a timeout or a refusal comes back as a normal result with `success: false`, and the request to the bridge has no time limit. A send that failed raises a tool error in the shape Aura reads (`internal/mcp/tool_error.go`), with `effect: "none"` only when nothing can have gone out, and the request gets a limit. Image built and pinned.
- [ ] **Step 2: The tables go, test first.** `TrustedRecipeSource` is set for the WhatsApp mount with no table; scheduled messages still find their tool on a mounted spec. A declared call that names nobody is outside a run's consent, as a table row's is today. `requireBindings` exempts declared tools: a WhatsApp task that names no recipient is still refused when it is scheduled. `internal/agent/tools/testdata/deferred_manifest.json` is captured again from the new image. Consents already stored still match a phone and a JID (the declared parser reads both already: a test, no code). Then the WhatsApp rows leave `outboundFields` and `trustedRecipeActions`. The tiers of all its tools, before and after, are compared in a test over the deployed manifest.
- [ ] **Step 3: The gate, test first.** A WhatsApp send goes through with exactly one of: the approval of this call, a longer permission, the claim of a scheduled review, the task's consent. Anything else is refused with a reason, on the strict and the other profiles. A delegated worker cannot raise the card.
- [ ] **Step 4: An unknown result, test first.** A transport error after the send closes the record as `unknown`; the model reads that it may have gone out and must not be retried. The turn's guard refuses a second send to the same person, also when the first was edited, so that its text differs from the model's call, and when it went through on a longer permission and has no record. An error the server marks as without effect closes as failed, and may be retried. The rule is `ReviewedMessageOutcome`'s: failed only for `ErrToolNotExecuted` or `DeterministicNoEffect`; a cancelled context, a deadline and a lost transport are unknown. **A send that goes to the background after 60 s is not settled yet:** its record stays open until the call ends, and does not close as done on "in progress". The server's literal error JSON goes through `DecodeToolCallError` in a kept test.
- [ ] **Step 5: Remove the immediate draft path:** `withholdOutboundMessage`, the immediate branch of the claim, and whatever only it used. `ExecuteReviewedMessage`, `ReviewedMessageOutcome` and the scheduled store stay. An immediate draft left pending by the old version can only be declined, and expires by itself. `knip` and `deadcode` are clean.
- [ ] **Step 6: Run** the touched Go packages by name, the scheduled-message integration tests, the web tests, Playwright for the card. Build, commit ("Review a WhatsApp send on the approval card").
- [ ] **Step 7: VM, real sends to the operator's own number** after their yes: one edited and sent, one declined, one scheduled message through its old review, one mail and one WhatsApp message in the same card. Before the tables go, with the new image: a consent stored for a phone number matches a call with the JID, and the reverse. The container's network cut during a send: what the card and the history say. The bridge stores no message whose send ended unknown, so also: whether `list_messages` shows one that did leave, since Aura told to check the chat would read there that it never went. The container's log holds neither the number nor the text.

### Task 4: Decide from the panel

**Files:**
- Create: `internal/agui/approval_continue.go`, `web/src/activity/PendingRow.tsx`
- Modify: `internal/agui/{approvals_api.go,server_run_detach.go}`, `web/src/activity/{PendingSection.tsx,usePendingDecisions.ts}`, `web/src/approvals/{ApprovalGroupCard.tsx,useThreadApprovals.ts}`, `web/src/i18n/resources.activity.ts`
- Test: their tests, `web/e2e/activity-decide.spec.ts` (new)

**Interfaces:**
- Consumes: the card, the pause and `useMessageEdit`.
- Produces: `continue?: boolean` on `POST /api/approvals/{token}/resolve`; the answer's `outcome` says `continued` when the server started the run.

- [ ] **Step 1: The row, test first.** A tool approval opens in place on its card; one row open at a time, none by itself; 600 ms before it takes an answer; the conversation's title stays a link. Questions, forms and scheduled reviews keep their link.
- [ ] **Step 2: Continue, test first (Go, then web).** With `continue`, the last decision of a conversation starts one detached run; an earlier one starts none; without the flag none starts. The run survives the page. No free slot for a run, or a conversation taken by another run in between: the server tries again until the accepted call is started or its 30 minutes are over, and nothing runs twice. When another run already continued it, no extra answer appears. The panel sends the flag only for a conversation that is not open; for the open one the thread's own hook continues, once.
- [ ] **Step 3: The same edit in both places, test first.** Edited in the thread, seen in the panel, and the other way round; decided in one, closed in the other.
- [ ] **Step 4: Playwright on mocks,** desktop and phone: edit and send from the panel with another conversation open.
- [ ] **Step 5: Build, commit** ("Decide a pending approval from the panel").
- [ ] **Step 6: VM.** A mail raised in conversation A, decided from the panel with B open: A holds Aura's answer, B did not move. Then declined, edited and sent, each once.

---

## After Task 4

- [ ] Final whole-branch review (`opus`), one fix wave, scoped re-review.
- [ ] prd.md §12: a dated paragraph with what was measured and what it does not prove.
- [ ] Push once, CI green on the pushed SHA.
- [ ] Spec status updated, workspace deleted.
