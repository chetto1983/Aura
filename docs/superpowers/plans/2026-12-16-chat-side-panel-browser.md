# Chat side panel, plan 1: the browser beside the chat — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The agent's live browser opens in the right-hand panel beside the chat. Its turn keeps a compact card instead of the 70dvh view.

**Architecture:** The right-hand slot `AppShell.tsx` already mounts after the chat holds one tenant, kept in one hook, `useSidePanel`, which replaces `useArtifactsPanel` and `useWorkerPane`. The tenants are the artifact list, the worker and the browser. Desktop and mobile rendering move out of AppShell into `ChatSidePanel.tsx`. The turn's card reaches the slot through a React context. Frontend only.

**Tech Stack:** React 19, TypeScript, react-resizable-panels v4, assistant-ui, react-i18next, vitest.

**Spec:** `docs/superpowers/specs/2026-12-16-chat-side-panel-design.md` (sections "The panel" and "The browser tenant"; plans 2 and 3 of the spec come later).

## Global Constraints

- **One tenant at a time.** The slot holds one of `list`, `worker` or `browser` (`artifact` arrives in plan 2). Opening a tenant replaces the one before.
- **Auto-opens.** An auto-open (the artifact signal from `useRunSignals`, a browser session starting) takes the slot only when it is empty or holds the list. It never replaces a worker or a browser.
- **Browser auto-open.** It happens once per turn and session. After the operator closes the panel it does not come back in that turn.
- **Sizes.**
  - List: `19rem`, min `16rem`, max `32rem`, `preserve-pixel-size`.
  - Worker: `24rem`, min `18rem`, max `40rem`, `preserve-pixel-size`.
  - Browser: `defaultSize="50%"`, `minSize="24rem"`.
  - The chat keeps `CHAT_WORKSPACE_MIN_WIDTH` (380px).
- **Mobile.** Below `lg` (64rem) the slot is the right `Drawer`, and the browser tenant shows it at full width.
- **One live view.** Only the panel, never the turn's card, mounts `BrowserLiveView`. It mounts only while the browser tenant is shown, so replacing or closing the tenant unmounts it. `/browser/:session` is unchanged.
- **Conversations.** The browser tenant is never persisted. It closes when the active conversation changes.
- **Copy.** Every new string goes in both `browserLiveEn` and `browserLiveIt` (`web/src/i18n/resources.browserLive.ts`). Italian uses "tu".
- **No dead code.** `useArtifactsPanel.ts`, `useWorkerPane.ts`, `turnBrowserSession`, the `ArtifactsResizablePanel`/`ArtifactsDrawer`/`WorkerResizablePanel`/`WorkerDrawer` exports that `ChatSidePanel` absorbs, and the retired localStorage keys are deleted, not left beside the new code.
- **File size.** Every file is ≤ 600 LOC, and `AppShell.tsx` (595 today) must shrink.
- **Where tests run.**
  - Web tests run on the Windows host from `D:\Aura\web` (capital D), touched spec files only: `npx vitest run <files>`.
  - Web commits go from Git Bash, so the web pre-commit gates run.
  - Push from WSL with the recipe in CLAUDE.md, after checking that no peer push is running.
- **Live checks.** The live check drives the operator's Chrome on the lab VM with Claude in Chrome. The run's file goes in `docs/superpowers/verification/`.

## Review Focus

- **A second viewer.** With the panel showing the browser, opening `/browser/<session>` in another tab ends the panel's view with the existing `taken_over` message. The panel does not reconnect in a loop. *Test in Task 1:* unmounting the browser tenant closes its EventSource, and a new tenant opens exactly one.
- **Switching conversations with the browser shown.** The panel closes and shows no session of the old thread. *Test in Task 1:* `closes the browser tenant when the conversation changes`.
- **Desktop just above `lg` with the nav rail open** (1024px). Chat 380px, panel 24rem and nav 15rem must fit without the chat collapsing under its floor. *Checked live in Task 1* at a 1024px window.
- **A new turn that reuses the session name `default`.** It auto-opens again because the turn is new. A close in the same turn holds. *Test in Task 1:* `auto-opens once per turn key`.
- **The agent closing its browser while the panel shows it.** The panel shows `stream_closed` and the card loses its open button. *Test in Task 2:* `turnBrowser` returns `session: null` after a settled close call, and the card renders without the button.

## Decisions taken while writing this plan

- **Names.** The hook is `useSidePanel` (`web/src/shell/useSidePanel.ts`). The rendering is `web/src/shell/ChatSidePanel.tsx`. The context is `web/src/shell/sidePanelContext.ts`. The turn's card is `web/src/chat/browser/BrowserTurnCard.tsx`.
- **Persistence.** One localStorage key, `aura.shell.side-panel`, holds `{"kind":"list"}` or `{"kind":"worker","conversationId":…,"childId":…}`. The retired keys `aura.shell.artifacts-open` and `aura.shell.worker-pane` are removed on first read. A user who had the list open sees it closed once.
- **The step on the card.** No per-tool table. The card shows the verb after `browser__agent_browser_` and `summarizeArgs(toolName, argsText)` (`web/src/chat/toolSummary.ts`), the same summary the chat's tool row shows for that call.
- **The site on the card.** It is the hostname of the `url` argument of the turn's last `…_open` call. If there is none, the card shows the session name.
- **Without the context.** If `SidePanelContext` is absent, the card's open control is a link to `/browser/<session>` in a new tab, so `ExternalStoreChat` still works outside the shell.
- **The once-key.** It is `${conversationId}:${turnStart}:${session}`, where `turnStart` is the index of the turn's first message (the boundary `turnBrowserSession` already computes).
- **Two tasks.** The slot refactor has no live behaviour of its own, so it travels with the browser tenant, which shows it (CLAUDE.md: a task that cannot be checked live alone is merged into the one that shows it).

## File structure

| File | Responsibility |
|---|---|
| `web/src/shell/useSidePanel.ts` (new) | Slot state: tenant, desktop/mobile, persistence, panel ids, auto-open rule, once-keys |
| `web/src/shell/useSidePanel.test.ts` (new) | Replaces `useWorkerPane.test.ts`, keeping its cases |
| `web/src/shell/sidePanelContext.ts` (new) | `SidePanelContext` and `useSidePanelBrowser()` for the chat |
| `web/src/shell/ChatSidePanel.tsx` (new) | Desktop `ResizablePanel` and mobile `Drawer` for each tenant |
| `web/src/shell/ArtifactsShell.tsx` | Keeps `ArtifactsToggle` only |
| `web/src/shell/WorkerPaneShell.tsx` | Deleted (absorbed) |
| `web/src/shell/useArtifactsPanel.ts`, `useWorkerPane.ts`, `useWorkerPane.test.ts` | Deleted |
| `web/src/shell/Drawer.tsx` | `wide?: boolean`, full width when set |
| `web/src/AppShell.tsx` | Uses `useSidePanel`, mounts `ChatSidePanel`, provides the context |
| `web/src/AppShell.artifacts.test.tsx` | Same assertions, through the new hook |
| `web/src/chat/browser/liveBrowserSession.ts` | `turnBrowser` replaces `turnBrowserSession` |
| `web/src/chat/browser/BrowserTurnCard.tsx` (new) | The compact card |
| `web/src/chat/ExternalStoreChat_messages.tsx` | Card in place of the inline view, plus the auto-open effect |
| `web/src/chat/browser/browserLiveThread.test.tsx` | Asserts the card and the auto-open, no inline EventSource |
| `web/src/i18n/resources.browserLive.ts` | `browserLive.card.*`, `browserLive.panel.close` |

---

### Task 1: One slot, and the browser opens in it

**Files:**
- Create: `web/src/shell/useSidePanel.ts`, `web/src/shell/useSidePanel.test.ts`, `web/src/shell/sidePanelContext.ts`, `web/src/shell/ChatSidePanel.tsx`, `web/src/chat/browser/BrowserTurnCard.tsx`
- Modify: `web/src/AppShell.tsx`, `web/src/shell/ArtifactsShell.tsx`, `web/src/shell/Drawer.tsx`, `web/src/chat/ExternalStoreChat_messages.tsx:160-200`, `web/src/chat/browser/liveBrowserSession.ts`, `web/src/i18n/resources.browserLive.ts`
- Delete: `web/src/shell/useArtifactsPanel.ts`, `web/src/shell/useWorkerPane.ts`, `web/src/shell/useWorkerPane.test.ts`, `web/src/shell/WorkerPaneShell.tsx`
- Test: `web/src/shell/useSidePanel.test.ts`, `web/src/AppShell.artifacts.test.tsx`, `web/src/chat/browser/browserLiveThread.test.tsx`, `web/src/chat/browser/liveBrowserSession.test.ts`

**Interfaces:**
- Produces, in `useSidePanel.ts`:
  ```ts
  export type SidePanelTenant =
    | { readonly kind: 'list' }
    | { readonly kind: 'worker'; readonly childId: string }
    | { readonly kind: 'browser'; readonly session: string };
  export const SIDE_PANEL_IDS = { list: 'chat-artifacts', worker: 'chat-worker', browser: 'chat-browser' } as const;
  export interface SidePanelState {
    readonly isDesktop: boolean;
    readonly tenant: SidePanelTenant | null;
    readonly active: boolean;        // visible: desktop panel, or mobile drawer open
    readonly panelMounted: boolean;  // desktop ResizablePanel mounted
    readonly panelIds: readonly string[];
    readonly open: (tenant: SidePanelTenant) => void;
    readonly autoOpen: (tenant: SidePanelTenant, onceKey?: string) => void;
    readonly toggleList: () => void;
    readonly close: (intent?: CloseIntent) => void;
  }
  export function useSidePanel(surfaces: SurfaceRestore, basePanelIds: readonly string[], conversationId: string): SidePanelState;
  ```
- Produces, in `sidePanelContext.ts`:
  ```ts
  export interface SidePanelBrowser {
    readonly shownSession: string | null;
    readonly openBrowser: (session: string) => void;
    readonly autoOpenBrowser: (session: string, onceKey: string) => void;
  }
  export const SidePanelContext: React.Context<SidePanelBrowser | null>;
  export function useSidePanelBrowser(): SidePanelBrowser | null;
  ```
- Produces, in `liveBrowserSession.ts`:
  ```ts
  export interface TurnBrowser {
    readonly session: string | null;  // what turnBrowserSession returned: null once closed
    readonly turnStart: number;       // index of the turn's first message
    readonly site: string;            // hostname of the last _open url, else ''
  }
  export function turnBrowser(messages: readonly TurnMessage[]): TurnBrowser | null; // Task 1: null when session would be null
  ```
- Produces: `BrowserTurnCard({ browser, conversationId }: { readonly browser: TurnBrowser; readonly conversationId: string })`.
- Consumes: `SurfaceRestore` and `CloseIntent` (`web/src/shell/useSurfaceRestore.ts`), `BrowserLiveView` as it is, and `summarizeArgs`.

- [ ] **Step 1: Write the failing tests.**
  - **`useSidePanel.test.ts`.** Carry over the five cases of `useWorkerPane.test.ts`, with the worker opened through `open({ kind: 'worker', childId })`. Add:
    - `holds one tenant: opening the worker replaces the list, opening the browser replaces the worker`. After each `open`, `tenant.kind` is the new kind and `panelIds` ends with exactly one of `SIDE_PANEL_IDS`.
    - `autoOpen takes an empty slot or the list, never a worker or a browser`: `autoOpen({kind:'browser',session:'s'})` on a worker tenant leaves the worker in place; on `null` or the list, the tenant becomes the browser.
    - `auto-opens once per once-key`:
      1. `autoOpen(b, 'c1:4:default')`, then `close()`, then `autoOpen(b, 'c1:4:default')`: the tenant stays `null`.
      2. `autoOpen(b, 'c1:9:default')`: the tenant becomes the browser.
    - `never persists the browser tenant`: after `open(browser)`, `localStorage.getItem('aura.shell.side-panel')` is not a browser value.
    - `closes the browser tenant when the conversation changes`: rerender with another `conversationId`, and the tenant is `null`.
    - `removes the retired keys`: seed `aura.shell.artifacts-open=1` and `aura.shell.worker-pane`. After mount both are `null` in localStorage.
    - `persists the list across remount`: `toggleList()`, unmount, mount, and the tenant is `{kind:'list'}`.
  - **`liveBrowserSession.test.ts`.** Rename the existing `turnBrowserSession` cases to `turnBrowser(...)?.session` with the same expectations. Add:
    - `turnBrowser reports the site of the last open`: a settled `…_open` with `{"url":"https://www.example.it/x"}`. The result has `site === 'www.example.it'` and `session === 'default'`.
    - `turnBrowser is null for a turn without browser calls`.
  - **`browserLiveThread.test.tsx`.** The cases that asserted an inline `EventSource` under the turn are rewritten. The reason goes in the commit body: the spec moves the view into the panel. They now assert:
    - `the turn shows the card, not the live view`: no `FakeEventSource.opened` from the message tree, and a `region` named by `browserLive.card.label` holding the site.
    - `the card opens the panel`: render inside a `SidePanelContext.Provider` with spies. Clicking `browserLive.card.open` calls `openBrowser('default')`.
    - `the latest turn auto-opens once`: on mount `autoOpenBrowser` is called once with `('default', '<thread>:<turnStart>:default')`.
  - **`AppShell.artifacts.test.tsx`.** Keep every assertion. Only the wiring under test changes.

- [ ] **Step 2: Run them, watch them fail.**
  Run from `D:\Aura\web`: `npx vitest run src/shell/useSidePanel.test.ts src/chat/browser/liveBrowserSession.test.ts src/chat/browser/browserLiveThread.test.tsx src/AppShell.artifacts.test.tsx`
  Expected: FAIL (module `useSidePanel` not found, `turnBrowser` not exported, no card).

- [ ] **Step 3: Implement `useSidePanel`.**
  - Keep the media-query hook from `useArtifactsPanel` once, as `useIsSidePanelDesktop`.
  - Keep the worker's conversation-scoped restore and its route reset, now for the `worker` kind.
  - The mobile overlay calls go through `surfaces.openOverlay()` and `surfaces.closeOverlay(intent)` as today.
  - The once-keys live in a `useRef<Set<string>>`.

- [ ] **Step 4: Implement `ChatSidePanel.tsx`.**
  - `SidePanelResizable({ tenant, conversationId, onClose })` renders the `ResizableHandle` and `ResizablePanel` for the tenant, with the sizes in Global Constraints.
    - `list`: the lazy `ArtifactsPanel`.
    - `worker`: the lazy `WorkerPane`.
    - `browser`: `<BrowserLiveView key={session} session={session} className="h-full" actions={close button} />`.
  - `SidePanelDrawer({ open, tenant, conversationId, onClose })` renders one `Drawer` with the same content, and `wide` for the browser.
  - The title comes from `artifacts.title`, `swarm.pane.title` or `browserLive.title`.
  - The aria-labels of the old components are kept, so existing tests and e2e locators still match.

- [ ] **Step 5: Wire AppShell.**
  - `useSidePanel(surfaces, CHAT_SHELL_PANEL_IDS, activeThreadId)` replaces the two hooks, the ref dance between them and `closeWorkerBeforeArtifacts`.
  - `useRunSignals(activeThreadId, () => side.autoOpen({ kind: 'list' }))`.
  - `onWatchWorker={(id) => side.open({ kind: 'worker', childId: id })}`.
  - `onViewReport={() => side.open({ kind: 'list' })}`.
  - `ChatWorkspaceControls` gets `artifactsActive={side.active && side.tenant?.kind === 'list'}` and `onArtifactsToggle={side.toggleList}`.
  - `ArtifactWorkspace onExpand={() => side.close()}`.
  - Wrap the `workspace` in `SidePanelContext.Provider`:
    - `shownSession` is the browser tenant's session, else `null`;
    - `openBrowser(s)` is `side.open({kind:'browser',session:s})`;
    - `autoOpenBrowser(s, k)` is `side.autoOpen({kind:'browser',session:s}, k)`.
  - `useDefaultLayout` takes `side.panelIds`.

- [ ] **Step 6: Implement the card.**
  - **`turnBrowser`.** It replaces `turnBrowserSession`, keeping its session rule exactly.
  - **The message.** `AssistantMessage` computes `turnBrowser(s.thread.messages)` for the last message only and renders `BrowserTurnCard` where `BrowserLiveView` was.
  - **The auto-open.** A `useEffect` keyed on the once-key calls `autoOpenBrowser` when `session !== null`.
  - **The card.**
    - It is a `region` holding the site and one button: `browserLive.card.open` ("Apri" / "Open"), or `browserLive.card.shown` ("Aperto a destra" / "Open on the right") when `shownSession === session`.
    - Without the context, the button is an `<a href="/browser/<session>" target="_blank" rel="noopener">`.
  - **Strings.** Add `browserLive.card.{label,open,shown}` and `browserLive.panel.close` in both languages.

- [ ] **Step 7: Run the tests.**
  Same command as Step 2, plus `npx vitest run src/shell src/__tests__/AppShell.promptDrafts.test.tsx`.
  Expected: PASS. Then `npx tsc -b --noEmit` and `npx oxlint src/shell src/chat/browser src/AppShell.tsx` are clean, and `wc -l src/AppShell.tsx` is below 595.

- [ ] **Step 8: Commit** from Git Bash, by pathspec (the files above, deletions included).
  - Subject: "Open the agent's browser in the panel beside the chat".
  - The body names the rewritten `browserLiveThread` cases and why.

- [ ] **Step 9: E2E on the lab VM.** Push from WSL (no peer push running). CI goes green on the SHA, then the operator applies the update. In the operator's Chrome on the VM cockpit:
  1. Ask the agent to open `https://example.com` and read its title. The panel opens at about half width. The chat beside it stays readable and writable. The turn shows the card with `example.com`.
  2. Ask for a task with several browser steps and close the panel while the agent is still working. It does not reopen in that turn. The next turn that uses the browser opens it again.
  3. Click the page in the panel. Take-control works, and "Let Aura drive" releases it.
  4. Open `/browser/default` in a second tab. The panel shows the "open in another window" message and does not reconnect.
  5. At a 1024px window with the nav rail open, chat and panel both fit.
  6. At 390px, the card's "Apri" opens the full-width drawer.
  7. The artifact list and a worker still open in the slot, and each replaces the browser.

  Write `docs/superpowers/verification/<date>-chat-side-panel-browser.md`: what was measured, screenshots named, and what the run does not prove. Then stop and go over it with the operator.

### Task 2: The card follows the browser to the end

**Files:**
- Modify: `web/src/chat/browser/BrowserTurnCard.tsx`, `web/src/chat/browser/liveBrowserSession.ts`
- Test: `web/src/chat/browser/liveBrowserSession.test.ts`, `web/src/chat/browser/browserLiveThread.test.tsx`

**Interfaces:**
- Consumes: `TurnBrowser`, `BrowserTurnCard` and `SidePanelBrowser` from Task 1.
- Produces: `TurnBrowser` gains `readonly step: { readonly verb: string; readonly summary: string } | null` (the last browser call, running included; `verb` is the tool name after `browser__agent_browser_`). `turnBrowser` now returns non-null whenever the turn made a browser call, with `session: null` once it is closed or failed.

- [ ] **Step 1: Write the failing tests.**
  - `turnBrowser keeps the turn after the agent closes the browser`: a settled `…_open`, then a settled `…_close`. The result is non-null, with `session === null` and `step.verb === 'close'`.
  - `the card of a closed browser has no open button and says it ended`: the region shows `browserLive.card.ended` and there is no button.
  - `the card shows the running step while the call runs`: a running `…_fill` with `{"selector":"#q","text":"aura"}`. The card shows `fill` and the `summarizeArgs` text for it.
  - `an older turn shows no card`: two turns with browser calls, and only the last assistant message holds the region.

- [ ] **Step 2: Run them, watch them fail.**
  `npx vitest run src/chat/browser/liveBrowserSession.test.ts src/chat/browser/browserLiveThread.test.tsx`
  Expected: FAIL (`step` missing; `turnBrowser` is null after a close).

- [ ] **Step 3: Implement.**
  - `turnBrowser` returns the turn's activity whenever it made a browser call. Its session follows the old rule.
  - The card shows the step as `verb · summary` under the site.
  - It switches to its ended look (muted dot, `browserLive.card.ended`, no button) when `session === null`. Add `browserLive.card.ended` in both languages.
  - The auto-open effect still fires only when `session !== null`.

- [ ] **Step 4: Run the tests.** Same command. Expected: PASS. Then `npx tsc -b --noEmit` is clean.

- [ ] **Step 5: Commit** from Git Bash, by pathspec: "Keep the browser card through the end of the turn".

- [ ] **Step 6: E2E on the lab VM.**
  - Push and update as in Task 1.
  - Ask the agent to open a site, search something on it, and close the browser. While it works, the card's step changes with each call. After the close, the card says the browser ended and has no button, and the panel shows the existing `stream_closed` message.
  - Update the Task 1 verification file with this run. Then stop with the operator. Plan 2 (artifact in the panel, with versions) starts only after that review.
