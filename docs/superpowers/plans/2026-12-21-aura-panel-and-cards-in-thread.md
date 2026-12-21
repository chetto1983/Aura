# The Aura panel and the cards in the thread — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On a desktop, the right slot always shows the Aura panel:
- its head shows Aura's presence and "N decisioni ti aspettano";
- its Approvazioni tab opens with **Da decidere**: every pending approval, question and mail draft across conversations.

The header's bell is gone. Approval, draft and form cards are read inside the conversation's scroll, at full height.

**Architecture:**
- **Backend.** One new read, `GET /api/message-drafts/pending`, returns the caller's pending drafts across conversations. It joins drafts to their durable pauses, as the per-conversation read does, and the join is shared between the two.
- **Panel content.** The cockpit merges that read with `GET /api/approvals` into Da decidere, inside the existing `ActivityPanel`.
- **Panel head.** It hosts `AgentPresence`; `ChatActivityProvider` moves up so the panel can read it.
- **Base tenant.** `useSidePanel` gains a base tenant (the panel) and a stored `collapsed` flag.
- **Cards.** `ThreadApprovalCards` moves inside `ThreadViewport`.

**Tech Stack:** Go 1.27, sqlc, pgx, Postgres RLS; React 19, TanStack Query, react-i18next, assistant-ui, react-resizable-panels, vitest.

**Spec:** `docs/superpowers/specs/2026-12-21-cockpit-shell-muse-layout-design.md` (Plan 1 of its outline).

## Global Constraints

- **Whose data.** Always the caller's own: `scopedIdentityID(r.Context())` in the handler and `identityctx.IdentityID(ctx)` in the runner. No query parameter selects an identity.
- **Drafts shown.** Only `status = 'pending' AND expires_at > now()` drafts whose durable pause is pending and matches the draft's `conversation_id` and `tool_call_id`. An orphan draft (no pause) or a terminal one is never listed.
- **Cap.** At most 50 pauses read, through `parseApprovalsLimit` (reuse it, do not copy it).
- **Wire.** `GET /api/message-drafts/pending` returns `[]messageDraftItem`, the existing projection (`id`, `conversation_id`, `status`, `arguments`, `effective_arguments`, `expires_at`, `send_at`). The cockpit's type is the existing `MessageDraft`.
- **Copy.** In `web/src/i18n/resources.activity.ts`, EN and IT:

  | Key | Italian | English |
  |---|---|---|
  | `activity.pending` | `Da decidere` | `To decide` |
  | `activity.pendingError` | `Impossibile caricare le decisioni in attesa.` | `Could not load what is waiting for you.` |
  | `activity.pendingDraft` | `Messaggio a {{recipient}}` | `Message to {{recipient}}` |
  | `activity.pendingDraftNoRecipient` | `Messaggio da inviare` | `Message to send` |
  | `activity.pendingCount_one` | `1 decisione ti aspetta` | `1 decision is waiting for you` |
  | `activity.pendingCount_other` | `{{count}} decisioni ti aspettano` | `{{count}} decisions are waiting for you` |
  | `activity.pendingDot` | `{{count}} da decidere` | `{{count}} to decide` |

  When the conversation title of a row is unknown, the row shows `activity.untitled`, a new key that takes over `approval.list.untitled`'s text (`Senza titolo` / `Untitled`, copied from `resources.approval.ts`). Task 1 deletes the `approval.list` keys.
- **Sizes.** rem only, no new px: `readabilityTokens.test.ts` forbids px font sizes. Every touched file stays ≤600 LOC. `web/src/AppShell.tsx` is at 593 and must shrink, never grow.
- **Comments.** None unless the why is non-obvious.
- **Tests.**
  - **Go:** only the task's own, from WSL: `time go test -race -count=1 -run '<names>' ./<pkg>/`. Integration tests take `-tags db_integration` and the composed `AURA_DB_URL`.
  - **Web:** vitest on the touched spec files only, on the Windows host from `D:\Aura\web`: `npx vitest run <files>`. Then `npm run typecheck` and `npm run lint`.
- **Rebaselined tests.** A test changes only because the markup or contract it pins changed. The commit body names each one and why.
- **Commits.** One per task, from WSL, by pathspec, with the message in a file:
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit --only -F <msgfile> -- <paths>`.
  Never `git commit -a`: the shared index can hold a peer's staged files. No AI attribution.
- **Built web bundle.** `internal/webui/dist` is rebuilt (`npm run build` from `D:\Aura\web`) and committed in the task whose VM check needs it.
- **VM E2E.**
  - Deploy: `bash scripts/lab_vm_deploy.sh aura` (check peers with ListAgents first).
  - Driving: through the real agent, with Claude in Chrome on the operator's signed-in cockpit.
  - Test writes carry `[aura-misura]`, go only to the operator's own addresses, and are declined or deleted afterwards. The verification file names every card the agent approved or declined.
  - Then stop and evaluate with the operator before the next task.
- **Push.** Once, after Task 4 and the final whole-branch review.
- **Models.** Task 1 touches the approval read path: `opus` for its implementer and review. Tasks 2–4: `sonnet`. Final review: `opus`.

## Review Focus

1. **An orphan or terminal draft in Da decidere.** A draft whose pause is gone, already answered, or whose draft row is terminal must not be listed. A person clicking it would find no card. Runner unit test in Task 1.
2. **Another identity's drafts.** The new store read relies on RLS plus `identity_id = $1`. An integration test seeds two identities and asserts each sees only its own pending drafts (Task 1).
3. **The route through the real daemon.** A route present only on `Server.Mux` answers 404 live (`cmd/aura/serve_webui_routes.go`, `dataProxyRoute` comment). Task 1 registers it in `cmd/aura/serve_webui.go`, and the VM check reads it through the daemon.
4. **Stored panel state from before this plan.** `{"kind":"activity"}`, `{"kind":"list"}`, a worker, garbage, or nothing: each must load without throwing. An old `activity` means the base panel, shown. `useSidePanel` tests in Task 3.
5. **A phone or a narrow window.** Below 64rem the base panel must not open a drawer over the chat by itself. The slot stays empty until the person opens it. `useSidePanel` test in Task 3.

## Decisions taken while writing this plan

- **A separate route, not an optional `conversation_id`.** `GET /api/message-drafts` keeps answering 404 without a conversation id: the spec allows no change to existing endpoints.
- **A narrow interface for the pause read.** The runner reads the cross-conversation pauses through a narrow interface asserted on its `PauseStore`, `ListPendingAllForIdentity(ctx, identityID, limit)`, which `*askuser.Store` already has. This mirrors `ApprovalExpiryStore` and keeps every fake of `PauseStore` unchanged.
- **One join.** The draft-to-pause join of `ListMessageDrafts` is extracted and reused, so the two reads cannot drift.
- **Da decidere order.** Approvals in server order, then drafts in server order. Neither wire carries a common timestamp, and inventing one is out of scope.
- **No new poll.** The drafts query polls on `APPROVALS_REFETCH_INTERVAL_MS`, the approvals' own cadence. Its key is `[MESSAGE_DRAFTS_KEY, 'pending']`, so every existing invalidation of `[MESSAGE_DRAFTS_KEY]` refreshes it.
- **The cards need no new prop.** `ThreadViewport` already renders its `children` inside `ThreadPrimitive.Viewport`, so the cards become its last child.
- **The panel head reuses `AgentPresence`,** with a `variant` prop for the larger disc. There is no second presence component.

## File structure

| File | Responsibility |
|---|---|
| `internal/db/queries/message_drafts.sql`, `internal/db/sqlc/` | `ListPendingMessageDraftsForIdentity` |
| `internal/messagedrafts/store.go` | `ListPendingForIdentity` |
| `internal/runner/message_draft_resume.go` | shared join; `ListPendingMessageDraftsForIdentity` |
| `internal/agui/message_drafts_api.go` | `GET /api/message-drafts/pending` |
| `cmd/aura/serve_webui.go`, `serve_webui_routes.go` | daemon route |
| `web/src/approvals/usePendingMessageDrafts.ts` | the drafts query |
| `web/src/activity/usePendingDecisions.ts` | merge of approvals and drafts, plus the count |
| `web/src/activity/PendingSection.tsx` | Da decidere |
| `web/src/activity/PanelHead.tsx` | presence, count line, close |
| `web/src/shell/useSidePanel.ts` | base tenant and `collapsed` |
| `web/src/shell/DesktopChatLayout.tsx` | the desktop `ResizablePanelGroup`, out of `AppShell.tsx` |
| `web/src/chat/ExternalStoreChat.tsx`, `approvals/ThreadApprovalCards.tsx` | cards inside the thread |

---

### Task 1: Da decidere, and no bell

**Files:**
- Modify: `internal/db/queries/message_drafts.sql`; regenerate `internal/db/sqlc/` with `make sqlc`.
- Modify: `internal/messagedrafts/store.go`.
- Test: `internal/messagedrafts/store_integration_test.go`.
- Modify: `internal/runner/message_draft_resume.go`.
- Test: `internal/runner/message_draft_resume_test.go`.
- Modify: `internal/agui/message_drafts_api.go`.
- Test: `internal/agui/message_drafts_api_test.go`.
- Modify: `cmd/aura/serve_webui_routes.go`, `cmd/aura/serve_webui.go`.
- Create: `web/src/approvals/usePendingMessageDrafts.ts`, `web/src/activity/usePendingDecisions.ts`, `web/src/activity/PendingSection.tsx`.
- Test: `web/src/activity/PendingSection.test.tsx`.
- Modify: `web/src/activity/ApprovalsTab.tsx` (Da decidere first), `web/src/activity/ActivityPanel.tsx` (the tab's dot), `web/src/i18n/resources.activity.ts`.
- Delete: `web/src/approvals/ApprovalBadge.tsx`, `web/src/approvals/ApprovalList.tsx`, `web/src/approvals/__tests__/ApprovalList.test.tsx`.
- Modify: `web/src/shell/ShellHeader.tsx`, `web/src/AppShell.tsx`, `web/src/__tests__/AppShell.promptDrafts.test.tsx`, `web/src/__tests__/AppShell.conversation.test.tsx` (drop the bell wiring and its assertions).
- Modify: `web/src/i18n/resources.approval.ts`: delete the `badge` and `list` keys nothing reads any more. Check `ThreadApprovalCards.test.tsx`, which mentions them.
- Create: `docs/superpowers/verification/2026-12-21-aura-panel.md`.

**Interfaces:**
- Produces (Go):
  - **sqlc** `ListPendingMessageDraftsForIdentity :many`: `WHERE identity_id = $1 AND status = 'pending' AND expires_at > now() ORDER BY created_at, id`.
  - **Store:** `func (s *Store) ListPendingForIdentity(ctx context.Context, ownerID string) ([]Draft, error)`, inside `db.WithIdentityTx`. It returns `ErrUnavailable` on an unparseable owner, as `ListPending` does.
  - **Runner:** `func (r *Runner) ListPendingMessageDraftsForIdentity(ctx context.Context, limit int) ([]messagedrafts.Draft, error)`. It returns `messagedrafts.ErrUnavailable` when the owner is empty, the stores are nil, or `r.pause` does not implement `identityPauseLister`.
  - **Pause read:** `type identityPauseLister interface { ListPendingAllForIdentity(ctx context.Context, identityID string, limit int) ([]askuser.Pending, error) }`.
  - **Handler:** `func (s *Server) handleListPendingMessageDrafts(w http.ResponseWriter, r *http.Request)` on `GET /api/message-drafts/pending`. `messageDraftRunner` gains `ListPendingMessageDraftsForIdentity`.
- Produces (web):
  - `export const PENDING_DRAFTS_KEY = [MESSAGE_DRAFTS_KEY, 'pending'] as const`.
  - `export function usePendingMessageDrafts(): UseQueryResult<readonly MessageDraft[]>`.
  - `export type PendingDecision = { readonly kind: 'approval'; readonly approval: Approval } | { readonly kind: 'draft'; readonly draft: MessageDraft }`.
  - `export function usePendingDecisions(): { readonly items: readonly PendingDecision[]; readonly count: number; readonly isError: boolean }`.
  - `export function PendingSection(): JSX.Element | null`. It returns null when `items` is empty and nothing failed.

- [ ] **Step 1: Write the failing Go tests.**
  - `TestListPendingForIdentity_OwnDraftsAcrossConversations` (integration):
    - two identities; drafts in two conversations each, plus one expired and one declined draft;
    - each identity gets exactly its two pending drafts, ordered by `created_at`.
  - `TestListPendingMessageDraftsForIdentity_JoinsPauses` (runner unit, with fakes):
    - lists a draft whose review pause is pending;
    - drops a draft with no pause;
    - drops a pause whose draft is terminal after `Reconcile`;
    - drops a pause whose `ToolCallID` or `ConversationID` does not match its draft;
    - skips non-review pauses.
  - `TestListPendingMessageDraftsForIdentity_UnavailableWithoutLister`: a `PauseStore` fake without `ListPendingAllForIdentity` gives `messagedrafts.ErrUnavailable`.
  - `TestListMessageDrafts_*`: the existing per-conversation tests stay green after the join is extracted. They are not changed.
  - `TestHandleListPendingMessageDrafts`:
    - 200 with the projected items for the scoped identity;
    - an expired item projects as `expired`, as `projectMessageDraft` already does;
    - 503 when the runner lacks the method.

- [ ] **Step 2: Run them and watch them fail.**
  From WSL: `time go test -race -count=1 -run 'TestListPendingMessageDraftsForIdentity|TestHandleListPendingMessageDrafts' ./internal/runner/ ./internal/agui/`, and `time go test -race -count=1 -tags db_integration -run 'TestListPendingForIdentity' ./internal/messagedrafts/` with `AURA_DB_URL` set. Expected: FAIL, undefined names.

- [ ] **Step 3: Implement the Go side.**
  - Extract the draft-to-pause join of `ListMessageDrafts` into one helper. Both runner methods use it. Only `status == pending` drafts pass in the cross-conversation read.
  - Register `GET /api/message-drafts/pending` in `registerMessageDraftRoutes`. In `cmd/aura/serve_webui_routes.go`, add the const `messageDraftsPendingRoute = "GET /api/message-drafts/pending"`, and register it in `serve_webui.go` beside the existing drafts line with the same posture: read, no capability gate.

- [ ] **Step 4: Run the Go tests and watch them pass.** The same commands, plus `-run 'TestListMessageDrafts'`. Expected: ok.

- [ ] **Step 5: Write the failing web test,** `web/src/activity/PendingSection.test.tsx`, mocking `/api/approvals` and `/api/message-drafts/pending`:
  - one approval in conversation A, one draft with `arguments.recipient = "marco@rossi.example"` in B: two rows, in that order, under the heading `Da decidere`;
  - the draft row reads `Messaggio a marco@rossi.example`;
  - each row links to `/c/<its conversation id>`;
  - a draft without a recipient reads `Messaggio da inviare`;
  - both reads empty: the section is not rendered;
  - one read failing: `Impossibile caricare le decisioni in attesa.` is shown, and the other read's rows still show;
  - `ActivityPanel`: the Approvazioni trigger carries a dot with the accessible name `2 da decidere`, and has no dot at zero.

- [ ] **Step 6: Run it and watch it fail.** From `D:\Aura\web`: `npx vitest run src/activity/PendingSection.test.tsx src/activity/ActivityPanel.test.tsx`. Expected: FAIL.

- [ ] **Step 7: Implement the web side.**
  - Approval rows title with `approvalQuestion(approval, t)`.
  - Rows reuse `Entry` from `ActivityParts`, with the conversation title from the conversations query cache as `meta`.
  - Delete the bell and its popover, and their wiring in `ShellHeader.tsx` and `AppShell.tsx` (`approvalsOpen`, `onApprovalsToggle`, `onApprovalOpen`).

- [ ] **Step 8: Run the web tests, typecheck and lint.** `npx vitest run src/activity src/__tests__/AppShell.promptDrafts.test.tsx src/__tests__/AppShell.shell.test.tsx`, `npm run typecheck`, `npm run lint`. Expected: green. `knip` must not report the deleted modules' leftovers.

- [ ] **Step 9: Build the bundle and commit:** `Gather what waits for the person in the Aura panel and retire the bell`. The body says why: the bell never showed mail drafts, and the operator chose one place for every pending decision (2026-12-21).

- [ ] **Step 10: VM E2E.**
  1. Deploy and confirm `aura:lab-<sha>` is healthy.
  2. `curl` the new route through the daemon with the operator's session: 200.
  3. In conversation A, ask Aura for a mail to the operator's own address, subject `[aura-misura] pannello`: a draft card appears.
  4. In conversation B, raise a gated tool approval (an event inviting the operator's own address).
  5. Open conversation C. The panel's Approvazioni tab shows both rows under Da decidere, and its trigger shows the dot.
  6. Click A's row: conversation A opens with its card.
  7. Decline both cards. Da decidere empties within one poll.
  8. The header has no bell.

- [ ] **Step 11: Verification file and stop.** Write `docs/superpowers/verification/2026-12-21-aura-panel.md`: the build, what was seen, the cards declined, and what it does not prove (spec, "What the E2E will not prove"). Commit it, then stop and evaluate with the operator.

### Task 1b: A pending row in the tool's own words (after the Task 1 VM check, operator: "vai avanti")

The VM check showed a mail approval in Da decidere titled by the whole gateway question: a dozen lines in a narrow column. The history row for the same card read "Send a message · a dvdmarchetto@gmail.com".

**Files:**
- Modify: `internal/db/queries/tool_approvals.sql`; regenerate `internal/db/sqlc/`.
- Modify: the store that owns `aura.tool_approvals` reads (where `ListDecidedToolApprovals` is wrapped).
- Modify: `internal/agui/approvals_api.go` and its test.
- Modify: `web/src/approvals/useApprovals.ts` (type), `web/src/activity/PendingSection.tsx`, `web/src/activity/activityWords.ts` (the shared title formatter), `web/src/approvals/useThreadMessageDrafts.ts` (M2).
- Modify: `web/vitest.stryker.config.ts` (M1).
- Test: `web/src/activity/PendingSection.test.tsx`, and the Go tests named below.

**Interfaces:**
- **sqlc.** `ListToolApprovalTitles :many`. It selects `pause_token, title, recipients` from `aura.tool_approvals` where `identity_id = $1 AND pause_token = ANY($2::uuid[])`.
- **Wire.** `approvalItem` gains `Title string \`json:"title,omitempty"\`` and `Recipients string \`json:"recipients,omitempty"\``, filled for tool-approval pauses from that read. `Approval` (web) gains `readonly title?: string; readonly recipients?: string`.
- **Errors.** A failure of the titles read fails the whole response with a 500, as the pending read does. It never returns a partial list presented as complete.

- [ ] **Step 1: Write the failing tests.**
  - **Handler.** A pending tool approval whose record has title `Send a message` and recipients `dvdmarchetto@gmail.com` is listed with both fields. An ask_user question has neither. A titles-read error gives 500.
  - **Integration.** Two identities: the titles read returns only the caller's tokens.
  - **`PendingSection`.**
    - An approval with a title reads `Send a message · a dvdmarchetto@gmail.com`, the history's own formatter.
    - An approval without a title keeps `approvalQuestion`, clamped to two lines with CSS.
    - The conversation title is the row's second line, not a side column.
    - Resolving a draft invalidates `PENDING_DRAFTS_KEY` (M2).
    - The conversation titles re-render when the conversations query fills after the first render (M3).

- [ ] **Step 2: Run them and watch them fail.**

- [ ] **Step 3: Implement.**
  - The history's title formatter (`activityWords.ts`, the `title`/`recipients` join) becomes one exported helper, used by both the history and Da decidere.
  - Delete the stale `ApprovalList.test.tsx` include from `vitest.stryker.config.ts` (M1).

- [ ] **Step 4: Run them and watch them pass;** then typecheck and lint.

- [ ] **Step 5: Build the bundle and commit:** `Title a pending approval in its tool's own words`.

- [ ] **Step 6: VM E2E.**
  - A mail to the operator's own address: its Da decidere row reads "Send a message · a <address>" on one or two lines, with the conversation title below.
  - Decline it.

- [ ] **Step 7: Update the verification file and stop.**

### Task 2: The panel's head

**Files:**
- Create: `web/src/activity/PanelHead.tsx`.
- Test: `web/src/activity/PanelHead.test.tsx`.
- Modify: `web/src/activity/ActivityPanel.tsx`: the head replaces the title row and keeps its close button.
- Modify: `web/src/chat/presence/AgentPresence.tsx` (`variant`) and its stylesheet (the `.aura-presence` rules), `web/src/shell/ChatWorkspaceControls.tsx`, `web/src/AppShell.tsx` (`ChatActivityProvider` moves up).
- Test: `web/src/chat/presence/AgentPresence.test.tsx`, `web/src/shell/ChatWorkspaceControls.test.tsx`.

**Interfaces:**
- Consumes: `usePendingDecisions()` from Task 1.
- Produces:
  - `AgentPresenceProps` gains `readonly variant?: 'controls' | 'panel'`, default `'controls'`, rendered as `data-variant`.
  - `export function PanelHead({ onClose }: { readonly onClose: () => void }): JSX.Element`.

- [ ] **Step 1: Write the failing tests.**
  - `PanelHead`:
    - it renders `agent-presence` with `data-variant="panel"`;
    - with a pending count of 3, it reads `3 decisioni ti aspettano`;
    - with 1, `1 decisione ti aspetta`;
    - with 0, no count line;
    - the close button calls `onClose`.
  - `ChatWorkspaceControls`:
    - with `activityActive` true, `agent-presence` is absent;
    - with false, it is present, and its button toggles the panel, as today.
  - A shell test: `ChatActivityProvider` wraps the side panel, so with an approval pending in the open thread the panel head's presence shows `data-state="awaiting-approval"`.

- [ ] **Step 2: Run them and watch them fail.** `npx vitest run src/activity/PanelHead.test.tsx src/shell/ChatWorkspaceControls.test.tsx src/chat/presence/AgentPresence.test.tsx`.

- [ ] **Step 3: Implement.**
  - The panel-variant disc is larger, with its size in rem.
  - The controls' grid keeps its middle column when the disc is absent, so the voice, share and artifacts buttons do not move.
  - `ChatActivityProvider` wraps both the chat workspace and the side panel, the drawer included.

- [ ] **Step 4: Run the tests, typecheck and lint.** Expected: green.

- [ ] **Step 5: Build the bundle and commit:** `Put Aura's presence and the pending count at the head of the panel`.

- [ ] **Step 6: VM E2E.**
  - Open the panel. Its head shows the disc idle.
  - Send a turn: the disc reads working.
  - Raise a mail draft: the count line reads `1 decisione ti aspetta`.
  - Close the panel: the disc is back in the chat's controls, and its click reopens the panel.
  - Decline the card.

- [ ] **Step 7: Update the verification file and stop.**

### Task 3: The panel as the base tenant

**Files:**
- Modify: `web/src/shell/useSidePanel.ts`.
- Test: `web/src/shell/useSidePanel.test.ts`.
- Create: `web/src/shell/DesktopChatLayout.tsx`: the `ResizablePanelGroup` block of `AppShell.tsx` (navigation panel, chat workspace, side panel), with the props it reads today.
- Modify: `web/src/AppShell.tsx`, `web/src/shell/ChatSidePanel.tsx` (the close of `activity` collapses).
- Test: `web/src/shell/ChatSidePanel.test.tsx`, `web/src/__tests__/AppShell.shell.test.tsx`.

**Interfaces:**
- Produces:
  - `SidePanelState` keeps its fields. `tenant` on a desktop is `{ kind: 'activity' }` whenever nothing else is held and the panel is not collapsed.
  - `close()` of a non-base tenant returns to the base.
  - `close()` while the base is shown sets `collapsed`.
  - `toggleActivity()` / `open({ kind: 'activity' })` clears `collapsed`.
  - **Stored shape** (`aura.shell.side-panel`):
    - a held tenant as today, plus `"collapsed": true` when the person collapsed the panel;
    - a missing key means the base panel, shown;
    - `{"kind":"activity"}` from before this plan reads as the base, shown.

- [ ] **Step 1: Write the failing tests** in `useSidePanel.test.ts` (desktop unless named):
  - `base panel with nothing stored`: `tenant` is `activity`, `panelMounted` is true.
  - `an artifact opened from the chat closes back to the base`.
  - `list → artifact (from: 'list') → close` shows the list; closing the list shows the base.
  - `collapsing is remembered`: close the base, and storage holds `collapsed: true`. A fresh hook has `tenant === null`. `toggleActivity()` shows it again and clears the flag.
  - `an artifact over a collapsed panel closes back to collapsed`.
  - `a conversation switch that drops an artifact falls back to the base`.
  - `autoOpen of a browser replaces the base`.
  - `legacy and garbage storage`: `{"kind":"activity"}`, `{"kind":"list"}`, `"x"` and `{}` each load without throwing. Activity, garbage and `{}` give the base.
  - `phone: no base`: below 64rem with nothing stored, `tenant` is `null` and the overlay is not opened.

- [ ] **Step 2: Run them and watch them fail.** `npx vitest run src/shell/useSidePanel.test.ts`.

- [ ] **Step 3: Implement.** Extract `DesktopChatLayout` in the same change. `AppShell.tsx` must end below 560 lines.

- [ ] **Step 4: Run the tests, typecheck and lint.** `npx vitest run src/shell src/__tests__/AppShell.shell.test.tsx src/__tests__/AppShell.conversation.test.tsx src/AppShell.artifacts.test.tsx`. Expected: green.

- [ ] **Step 5: Build the bundle and commit:** `Make the Aura panel the right slot's base on a desktop`.

- [ ] **Step 6: VM E2E.**
  - Load the cockpit with clean storage: the panel is open.
  - Ask for an HTML artifact: it takes the slot. Close it: the panel is back.
  - Collapse the panel and reload: it stays collapsed.
  - Reopen it from the disc.
  - At a window below 64rem, the chat is not covered.

- [ ] **Step 7: Update the verification file and stop.**

### Task 4: Cards inside the thread

**Files:**
- Modify: `web/src/chat/ExternalStoreChat.tsx`: `ThreadApprovalCards` becomes the last child of `ThreadViewport`.
- Modify: `web/src/approvals/ThreadApprovalCards.tsx`: no inner scroll; a newly mounted card calls `scrollIntoView({ block: 'nearest' })`. Update the 2026-10-28 comment, which no longer holds.
- Test: `web/src/approvals/__tests__/ThreadApprovalCards.test.tsx`, `web/src/chat/__tests__/ExternalStoreChat.approvals.test.tsx`, `web/src/chat/__tests__/ExternalStoreChat.geometry.test.tsx`.

**Interfaces:**
- Consumes: nothing new.
- Produces: `data-testid="thread-approvals"` stays, now inside the viewport's scroll element.

- [ ] **Step 1: Write the failing tests.**
  - `cards live inside the thread scroll`: the `thread-approvals` element is a descendant of the viewport element, and is not a sibling of the composer.
  - `no inner scroll`: the region's class has neither `overflow-y-auto` nor `overscroll-contain`.
  - `a new card scrolls into view`: with `Element.prototype.scrollIntoView` spied, adding a pending approval calls it once for that card, and a re-render does not call it again.
  - `the composer stays locked while a card is pending`: the existing assertion, kept green.

- [ ] **Step 2: Run them and watch them fail.** `npx vitest run src/approvals/__tests__/ThreadApprovalCards.test.tsx src/chat/__tests__/ExternalStoreChat.approvals.test.tsx src/chat/__tests__/ExternalStoreChat.geometry.test.tsx`.

- [ ] **Step 3: Implement.**

- [ ] **Step 4: Run the tests, typecheck and lint,** plus `src/chat/__tests__/ExternalStoreChat.approvalFocus.test.tsx`. Expected: green.

- [ ] **Step 5: Build the bundle and commit:** `Read approval cards inside the conversation, at full height`. The body cites "a card shows what it approves" (CLAUDE.md, 2026-12-16).

- [ ] **Step 6: VM E2E.**
  - Raise a long mail draft (a body of 20+ lines) on desktop: every argument is readable without an inner scrollbar, and the thread scrolled to it.
  - At 390px wide, the same card's buttons are reachable by scrolling the thread.
  - Decline it.

- [ ] **Step 7: Update the verification file, amend prd.md §12, and stop.**
  - In prd.md §12, add one dated bold paragraph:
    - what was measured: the base panel, the bell's retirement, Da decidere with drafts, and cards in the thread;
    - the verification file it cites;
    - what it does not prove.
  - Commit it, then stop for the operator.

## After Task 4

- Final whole-branch review on `opus`.
- One push with the WSL recipe; CI green on the pushed SHA.
- The spec's status line is updated to closed for Plan 1.
