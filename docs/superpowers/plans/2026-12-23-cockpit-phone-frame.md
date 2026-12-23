# The cockpit's frame on a phone — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On a phone Aura has one thin bar on top, five named places at the bottom, a page for what waits for the person, and at least 520 px for the chat.

**Architecture:** One breakpoint decides, in one file: below 48rem the shell renders its phone parts, above it nothing changes. The phone parts are new small components that `AppShell` mounts in place of the header, the tab bar and the drawer's page grid, which go. Every overlay is Aura's own `Drawer`, which gains a bottom side. Lists, approvals and presence are the components the desktop uses.

**Tech Stack:** React 19 with the React Compiler, React Router 8, assistant-ui 0.15, Tailwind 4, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-cockpit-phone-frame-design.md`. Read it with this plan.

## Global Constraints

- **Starts after** `2026-12-23-phone-fixes.md` is closed. It uses `useCloseRequest`, the drawer's swipe, `setSurface(next, path?)`, the history state, `LogoutButton`, `ThreadScrollToEnd`.
- **From 48rem up nothing changes:** no pixel, no DOM, no order of focus. The calm-prism desktop pictures stay as they are.
- **What the phone stops using is deleted,** with its tests and its strings: `ModeTabBar`, `MobileAppSidebar`, `shell.modesCompact`. No flag and no second shell.
- **No new dependency.** No new endpoint, no change to what an endpoint returns.
- **`AppShell.tsx` ends no longer than it starts** (549 lines). `i18n/resources.ts` is at 597: new strings go in `web/src/i18n/resources.phone.ts`, EN and IT.
- **Copy:**

  | Key | Italian | English |
  |---|---|---|
  | `phone.dock.decide` | `Decidere` | `Decide` |
  | `phone.dock.more` | `Altro` | `More` |
  | `phone.dock.waiting` | `{{count}} da decidere` | `{{count}} to decide` |
  | `phone.decide.title` | `Da decidere` | `To decide` |
  | `phone.decide.empty` | `Niente ti aspetta.` | `Nothing is waiting for you.` |
  | `phone.panel.waiting_one` / `_other` | `{{count}} decisione ti aspetta` / `{{count}} decisioni ti aspettano` | `{{count}} decision is waiting` / `{{count}} decisions are waiting` |
  | `phone.conversation.actions` | `Azioni della conversazione` | `Conversation actions` |
  | `phone.conversations.options` | `Opzioni dell'elenco` | `List options` |
  | `phone.composer.more` | `Aggiungi o regola` | `Add or adjust` |

- **Sizes:** rem in classes; every target at least 44 px; dock labels at least 11 px; fields 16 px.
- **Tests:** vitest on the touched files only, from `web/` on Windows, then `npm run typecheck`, `npm run lint`, `npx knip`. Playwright on `mobile-chrome` and `chrome`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, from WSL, by pathspec. `internal/webui/dist` is rebuilt and committed when the task lands.
- **E2E of each task:** lab VM, then the operator's Android phone over ADB, only while Aura is the page in front. Results in `docs/superpowers/verification/2026-12-23-cockpit-phone-frame.md`. The operator allowed going from one task to the next without a stop (2026-12-23).
- **Push:** once, after the last task and the final review.
- **Models:** `sonnet` for implementers and task reviews; `opus` for the final review.

## Review Focus

1. **A long title** ("Offerta per la sostituzione dei quadri…") must not push the avatar off a 320 px screen. Task 2.
2. **A member** sees no Governance in Altro and no board link in the panel. Tasks 1 and 2.
3. **Turning the phone, or a window crossing 48rem, with text in the composer:** the text stays. Task 4.
4. **A decision answered while Decidere is open** leaves the list and the count at the next poll, and the page does not jump. Task 1.
5. **Stop is always reachable while Aura works,** also with text in the field and with a card waiting. Task 4.

## Decisions taken while writing this plan

- **The breakpoint is a media query, not a container query.** `rem` in a container query is the page's own font size (15.5 px here), in a media query it is always 16. The same "48rem" would be 744 and 768 px. So the shell's phone rules leave `@container aura-shell` for `@media`, and one test compares the CSS with `breakpoints.ts`.
- **The sheet is Aura's `Drawer` with `side="bottom"`.** Inventory, 2026-12-23:
  - shadcn's `drawer` is `vaul` 1.1.2: MIT, last npm release two years old, 164 open issues, a finger-following drag. It would be a second overlay system next to `Drawer`, without its focus return, held close (unsent pins) and Back.
  - shadcn's `sheet` is Radix Dialog: no drag at all.
  - `react-modal-sheet` 5.7.1 and Base UI are alive, but bring another dialog layer too.
  - `Drawer` already has the focus trap, the scroll lock, Escape, and after the fixes plan Back and swipe. What is missing is one side and one direction.
- **Decidere is a surface that exists only on a phone.** Its content is `ApprovalsTab`, unchanged. On a wider window the stored page falls back to the chat, whose panel has the same tab.
- **Four tasks, not the spec's five steps:** Decidere ships with the dock that leads to it.
- **Bacheca, CRM and Documenti keep their own header row,** which becomes the bar: Aura's header goes, and the avatar joins their row. The other pages get the shared bar.
- **"Working" outside the chat** comes from the open conversation's `live_run_id`, which its query already polls while a run is live.

## File structure

| File | Responsibility |
|---|---|
| `web/src/shell/breakpoints.ts` (new) | The two queries and `usePhoneShell()` |
| `web/src/shell/modeIcons.ts` (new) | One icon per page, today copied in two files |
| `web/src/shell/PhoneDock.tsx` (new) | The five places |
| `web/src/shell/MoreSheet.tsx` (new) | Altro |
| `web/src/activity/DecideWorkspace.tsx` (new) | The Decidere page |
| `web/src/shell/PhoneBar.tsx` (new) | The bar |
| `web/src/shell/ConversationSheet.tsx` (new) | Voice, share, artifacts, workers |
| `web/src/conversations/PhoneConversations.tsx` (new) | The conversations drawer |
| `web/src/chat/composer/PhoneToolbar.tsx` (new) | The one-row composer's controls |
| `web/src/shell/Drawer.tsx` | A bottom side with a handle |
| `web/src/activity/ActivityPanel.tsx` | Its phone form |

---

### Task 1: Five places, Altro and Decidere

**Files:** Create `breakpoints.ts`, `modeIcons.ts`, `PhoneDock.tsx`, `MoreSheet.tsx` in `web/src/shell/`, `web/src/activity/DecideWorkspace.tsx`, `web/src/i18n/resources.phone.ts`. Modify `Drawer.tsx`, `BottomDock.tsx`, `modes.ts`, `useSidePanel.ts`, `useRoutedSurface.ts`, `AppShell.tsx`, `components/skeleton/AppSkeletons.tsx` (its phone dock has three places), `styles/responsive-containers.css`. Delete `ModeTabBar.tsx`, `MobileAppSidebar.tsx`. Tests next to them, and `web/e2e/phone-frame.spec.ts`.

**Interfaces — Produces:**
- `PHONE_QUERY = '(max-width: 47.999rem)'`, `DESKTOP_QUERY = '(min-width: 64rem)'`, `usePhoneShell(): boolean`
- `DrawerProps.side: 'left' | 'right' | 'bottom'`; a bottom drawer is as high as its content up to 85% of the page, and has a handle
- `SurfaceIntent` gains `'decide'`; `MODES` does not
- `PhoneDock({ active, onSelect, onMore, pendingCount, updateWaiting })`
- `MoreSheet({ open, onClose, active, modes, onSelect, logoutPending, onLogout })`

- [ ] **Step 1: Failing tests.**
  - `breakpoints.test.ts`: the phone media query in `responsive-containers.css` is `PHONE_QUERY`, no `44rem` is left there for the shell, and no other file in `src/shell` holds a media query as a string.
  - `Drawer`: `side="bottom"` closes on a downward drag of its handle past 35% of its height or faster than 0.3 px/ms, and not on a short one; a drag inside its scrolling content does not close it unless that content is at its top; Back, Escape, backdrop and focus return as for the other sides.
  - `PhoneDock`: Chat, Posta, Decidere, Documenti, Altro, in this order, with visible labels; `aria-current="page"` on the active one, on Altro for a page that lives there; the count is in Decidere's accessible name and absent at 0; Altro carries a dot when an update waits.
  - `MoreSheet`: Bacheca, CRM, Studio, Grafo, Governance, Impostazioni for an admin, no Governance for a member; then theme, language, status, update, community link, sign-out with its question. Choosing a page closes the sheet and goes there in one history entry.
  - `DecideWorkspace`: title, pending items, active grants, decided ones; `phone.decide.empty` with nothing pending; a row links to its conversation and has no "Invia"; a mail follow-up keeps its three buttons.
  - `useRoutedSurface`: `decide` stored on a window wider than a phone opens the chat.
- [ ] **Step 2: Run** the touched vitest files. Expected: FAIL.
- [ ] **Step 3: Implement.** `BottomDock` keeps the safe-area padding and renders `PhoneDock` below the breakpoint, nothing above it. The drawer's page grid goes; its conversations stay as they are until Task 3.
- [ ] **Step 4: Run** the same files. Expected: PASS.
- [ ] **Step 5: E2E spec** on `mobile-chrome`: at 360 and at 320 px wide no dock item is cut and no label overlaps; Altro opens, goes to CRM, Back returns; a pending approval shows its count on the chat, on Posta and on CRM; its row in Decidere opens the card. At 754×312 (the phone turned) the dock is there. On `chrome` at 1280 px nothing of this exists.
- [ ] **Step 6: Commit** "Give the phone five places and a page for decisions".
- [ ] **Step 7: Phone.** Every page reached from the dock and from Altro. A test question left waiting: count, Decidere, card, answer, count gone.

### Task 2: One thin bar

**Files:** Create `web/src/shell/PhoneBar.tsx`, `web/src/shell/ConversationSheet.tsx`. Modify `ShellHeader.tsx`, `AppShell.tsx`, `DesktopChatLayout.tsx`, `ChatWorkspaceControls.tsx`, `ChatSidePanel.tsx`, `activity/ActivityPanel.tsx`, `chat/RuntimeFooter.tsx`, `chat/presence/AgentPresence.tsx`, `board/BoardWorkspace.tsx`, `crm/CRMWorkspace.tsx`, `documents/DocumentsSurface.tsx`, `styles/responsive-containers.css`. Tests next to them, and `web/e2e/phone-frame.spec.ts`.

**Interfaces — Produces:**
- `PhoneBar({ title, onOpenList?, onTitle?, titleBusy?, children? })` — 52 px plus the top safe area; `children` are the page's actions; the avatar is always last and opens the panel
- `ConversationSheet({ open, onClose, onShareOpen, onShowList })`
- `ActivityPanel` gains `phone?: { readonly onDecide: () => void; readonly footer: ReactNode }`

- [ ] **Step 1: Failing tests.**
  - `PhoneBar`: no list button without `onOpenList`; the title is a button with a small arrow only with `onTitle`; `titleBusy` puts a dot on the arrow, with words for a screen reader; a 90-character title is cut with an ellipsis and the avatar keeps its 44 px at 320 px.
  - `ConversationSheet`: voice, share, artifacts and, when any works, the agents. Each does what its button does today and closes the sheet; share and artifacts open after it has closed, never over it.
  - `ActivityPanel` with `phone`: no tabs; the waiting line, with its plural, goes to Decidere and is absent at 0; the activity; then cost and context. A member has no board link.
  - Presence: with the chat not mounted, a conversation whose `live_run_id` is set shows "working"; when it empties, idle.
  - Bacheca, CRM, Documenti: one header row on a phone, with the avatar; no "≡" that opens the conversations.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** Below the breakpoint `ShellHeader`, `ChatWorkspaceControls` and the footer under the chat are not rendered. Posta gets no bar: Gofer's own is the only one. The panel's drawer uses the bottom side for the activity and the list; browser, artifact and worker stay full width from the right.
- [ ] **Step 4: Run** the same files and those of the pages touched. Expected: PASS.
- [ ] **Step 5: E2E spec:** every page at 360×726 has exactly one header row, at most 56 px high plus the safe area; the thread is at least 480 px with today's composer; with the keyboard's 471 px and the composer focused, the bar stays and the dock goes.
- [ ] **Step 6: Commit** "Fold the phone's two headers into one thin bar".
- [ ] **Step 7: Phone.** Every page looked at. The panel from the avatar, the sheet from the title, share, artifacts, voice on and off. A run left going while on CRM: the avatar says so.

### Task 3: The conversations get the whole drawer

**Files:** Create `web/src/conversations/PhoneConversations.tsx`. Modify `conversations/ConversationSidebar.tsx`, `AppShell.tsx`. Tests next to them, and `web/e2e/phone-frame.spec.ts`.

**Interfaces — Produces:** `PhoneConversations({ activeId, onSelect, onOpenHit, onDeleted, onNew, creating })`. It shares the list, the search and the selection with `ConversationSidebar`: what both need is extracted, not copied.

- [ ] **Step 1: Failing tests.** The list is the only thing that scrolls; search and "Nuova chat" are in a row below it, in this DOM order; one options button holds "Mostra archiviate" and "Seleziona conversazioni"; during a selection the bottom row holds its actions; a search shows its hits in the list's place and clearing it brings the list back; deleting the open conversation behaves as today.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** The drawer hides its own header and keeps its accessible name.
- [ ] **Step 4: Run** the new and the existing conversation tests. Expected: PASS.
- [ ] **Step 5: E2E spec:** at 360×726 the list has at least 560 px; with the keyboard open the search field is above it and the hits can be read.
- [ ] **Step 6: Commit** "Give the conversations the whole drawer".
- [ ] **Step 7: Phone.** Open, search, a hit opened at its message, archive shown and hidden, a selection started and left. Only a conversation made for the test is deleted.

### Task 4: One row to write in

**Files:** Create `web/src/chat/composer/PhoneToolbar.tsx`. Modify `web/src/chat/Composer.tsx` (492 lines: shared buttons move out), `styles/responsive-containers.css`. Tests `web/src/chat/__tests__/Composer*.test.tsx`, `web/e2e/phone-frame.spec.ts`.

**Interfaces — Produces:** `PhoneToolbar`, two groups placed before and after the one `ComposerPrimitive.Input`. The input is the same element on both sides of the breakpoint.

- [ ] **Step 1: Failing tests.**
  - Idle, empty: "+", field, microphone. Idle with text or an attachment: microphone and Send. Working: Stop; with text, the steer button and Stop. A waiting card locks everything as today, and Stop's behaviour is today's.
  - "+" opens a sheet with attachments, skills and effort; the effort's current level is written there; choosing a skill returns to the field with it inserted, as `/` does.
  - No dictation on this device: no microphone, and Send shows from the first letter.
  - Crossing 48rem with a draft and an attachment keeps both and the focus.
  - Above 48rem the DOM is today's, checked with the existing tests unchanged.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** One row of 48 px that grows with the text up to 40% of the page, then scrolls. DOM order is reading order.
- [ ] **Step 4: Run** all the composer tests. Expected: PASS.
- [ ] **Step 5: E2E spec, the spec's acceptance:** at 360×726 the thread is at least 520 px; at 360×471 with the composer focused at least 300; with a three-line draft the last answer's end is still visible.
- [ ] **Step 6: Commit** "Write in one row on a phone".
- [ ] **Step 7: Phone, the acceptance run.** The two heights measured. A real conversation: write, attach a photo, pick a skill, change the effort, dictate, send, steer, stop. One day's round through every page. The phone turned with a draft in the field.

## Closing

- [ ] Final whole-branch review (`opus`), one fix wave.
- [ ] The calm-prism phone pictures redone; the older spec's Goal 7 marked as replaced; a dated paragraph in `prd.md` §12 with the heights before and after, and what they do not prove.
- [ ] The roadmap row goes, this file is deleted, what is owed moves to "Owed by closed plans".

## What this plan does not do

- The desktop's rail and list, tablets, the pages' own content.
- iPhone: `mobile-safari` runs the spec in CI, but no iPhone is looked at.
- A drag that follows the finger. The sheet closes on release, as the drawer does.
