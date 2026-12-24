# The cockpit shell on Muse's layout — design

Date: 2026-12-21. Status: draft.
- **Builder check:** done (sonnet, 2026-12-21). It asked six questions:
  - one was the operator's: message drafts in Da decidere, answered "sì" (asked as "mail drafts": see the correction under What exists today);
  - four were settled as my calls, marked "builder check" in the text;
  - one was a correction: the cards move through a new slot in `ThreadViewport`.
- **Approved:** by the operator on 2026-12-21 ("va bene").
- **Plan 1:** `docs/superpowers/plans/2026-12-21-aura-panel-and-cards-in-thread.md`. Its tasks are built and checked on the VM (2026-12-22); the final review and the push follow.
- **Next, before Plan 2:** the compact cards (operator, 2026-12-22), see the plan outline.
  Their spec: `2026-12-22-compact-cards-design.md`.

## Why

On 2026-12-20 the operator asked to go back over every idea of the day (OpenBot, Muse's UX, the
Feed, proactivity), "per rendere Aura più bella e semplice".

On 2026-12-21 a throwaway spike rebuilt the cockpit's shell twice:
- first on Muse's prototype of Aura;
- then on Muse's own app, after the operator said "io prenderei Muse come riferimento, non il
  prototipo".

The spike lived in `D:\tmp\aura-spike-shell` and never touched the repo. The operator compared it
with Muse's app side by side (`D:\tmp\aura-spike-shell\confronto.html`) and said "scrivi pure la
specs".

What the operator should get:
- **Fewer places to look.** Today a pending decision can be on its card, behind the header's bell,
  or in the Activity panel, and the Activity panel is closed until opened.
- **Aura's state always in view.** On a desktop the right column always shows what Aura is doing,
  what it waits for, and what it did. This is Muse's right panel, which the operator liked on
  2026-12-19 and 2026-12-20.
- **A quieter frame.** The header row of nine mode tabs, status chips, bell, theme, language and
  logout becomes:
  - an icon rail on the left;
  - a quiet conversation list;
  - the chat;
  - the panel.

The spike output is not requirements. Its demo copy is not adopted here, because each piece needs
data Aura does not have yet:
- "Perché te lo chiedo", "Ho controllato" and "Non ho potuto controllare";
- "Lo faccio io";
- "Che cosa ricordo";
- the green "unread" dot.

These belong to later specs (see Plan outline).

## What exists today (read 2026-12-21, master `c7349d8e3`)

- **The shell.** `web/src/AppShell.tsx` is 593 lines, against the 600 cap. It composes:
  - `ShellHeader`: nav toggle, brand, `ModeSwitcher`, `UpdateIndicator`, `RuntimeStatusChip`, the
    `ApprovalBadge` bell with its `ApprovalList` popover, theme, language, a members' chat link,
    and logout;
  - the `ConversationSidebar`;
  - a `ResizablePanelGroup` holding the chat and the side-panel slot;
  - a left `Drawer` and the `MobileAppSidebar` below `lg`.
- **The modes.** `web/src/shell/modes.ts` defines nine: chat, posta, board, crm, studio, graph,
  governance (admin only), documents, settings.
- **The side-panel slot** (`web/src/shell/useSidePanel.ts`, `ChatSidePanel.tsx`) holds one tenant
  at a time: `list`, `activity`, `worker`, `browser` or `artifact`.
  - It is a `ResizablePanel` from 64rem up, and a right `Drawer` below.
  - The 64rem JS query mirrors the container queries in `web/src/styles/responsive-containers.css`
    (44rem and 64rem on `.aura-shell`).
  - The artifact tenant is recorded as measured in prd.md §12 (2026-12-16/17).
- **The Activity panel** (`web/src/activity/ActivityPanel.tsx`, `ApprovalsTab.tsx`, spec
  `2026-12-20-activity-panel-design.md`) has two tabs:
  - **Attività**: Prossime, Oggi and Ieri, read from `GET /api/activity`;
  - **Approvazioni**: active grants with Revoca, then the decided approvals.

  It opens from the presence disc (`AgentPresence`, in `ChatWorkspaceControls`). That spec's
  non-goal kept pending approvals out of the panel, "on their cards and behind the bell".
- **Pending approvals** come from `GET /api/approvals`, polled by `useApprovals`. Each carries its
  `conversation_id`. That route returns tool approvals and ask_user questions, not message drafts. A mail send is a gateway tool approval, so it is already there.
- **Pending message drafts** are read one conversation at a time. *Corrected 2026-12-21 (Task 1):* drafts exist only for WhatsApp (`messagedrafts.TrustedOutboundTarget`); the question to the operator called them mail drafts, but mail already reached the bell as approvals.
  - `GET /api/message-drafts` requires a `conversation_id` and answers 404 without one
    (`internal/agui/message_drafts_api.go`).
  - Its store query is `messagedrafts.Store.ListPending(ownerID, conversationID)`.
  - The bell does not show drafts today.
- **MCP elicitation forms** are not persisted. They live only in the stream
  (`questions/useThreadElicitations.ts`).
- **The conversation list does not poll.** `useConversations` has no `refetchInterval`. Only the
  open conversation's query polls, every 2 s, while a run is live.
- **Live runs.** A conversation row from `GET /api/conversations` carries `live_run_id` while a
  detached run is live.

  Together, these two fields give "waits for you" and "working" per conversation without a
  backend change. That still has to be confirmed on the VM: the list's refresh cadence decides how
  fresh the dot is.
- **The approval cards sit outside the thread's scroll.**
  - In `web/src/chat/ExternalStoreChat.tsx`, `ThreadApprovalCards` is rendered after
    `ThreadViewport` and before `Composer`.
  - Its region scrolls on its own: that was the fix for a phone card losing its buttons,
    2026-10-28.
  - So a tall card squeezes the thread and shows itself through an inner scroll. In the spike's
    screenshots that clipped half of the card. This conflicts with "a card shows what it
    approves" (CLAUDE.md, 2026-12-16).
- **No shadcn `sidebar` is installed.** `web/src/components/ui` holds `resizable`, `dialog`,
  `tabs`, `tooltip`, `dropdown-menu` and others; `Drawer` is Aura's own.

## Goals

1. **Desktop layout, left to right:** an icon rail, the conversation column, the chat, and the
   right slot.
2. **The right slot's base tenant is the Aura panel** (operator, 2026-12-21: "Prende il posto").
   - The panel is the Activity panel, with:
     - a head showing Aura's presence (the existing `AgentPresence` / `AuraAvatar`, not a logo);
     - one status line: "N decisioni ti aspettano", working, or idle.
   - An artifact, the browser or a worker **replaces** it while open, wide and resizable as
     today.
   - Closing that tenant brings the Aura panel back.
   - The person can collapse the panel. The choice is remembered.
3. **Pending decisions move into the panel, and the bell goes.**
   - The Approvazioni tab opens with **Da decidere**: what waits for the person, across
     conversations. Each row opens its conversation. It merges:
     - the pending approvals and questions of `GET /api/approvals`;
     - the pending message drafts (WhatsApp), through one new read of the caller's own pending drafts in every
       conversation (operator, 2026-12-21: "Sì, aggiungi le mail"). It is the existing
       `ListPending` without the conversation filter, and RLS-scoped like the per-conversation
       read.
   - MCP elicitation forms stay in their own thread: they are not stored, so no list can hold
     them. The list's amber dot (Plan 2) points to that thread.
   - The tab's icon carries a dot while any is pending.
   - This supersedes the Activity spec's non-goal "no pending approvals in the panel".
   - The header's `ApprovalBadge` and `ApprovalList` popover are removed. They are not hidden.
4. **A card is read inside the conversation.**
   - Approval, draft and elicitation cards render inside the thread's scroll, after the last
     message, at full height.
   - The thread scrolls to a new card.
   - The composer stays locked while one is pending, as today.
5. **The rail replaces the header row.**
   - **Top:** the Aura mark.
   - **Middle:** one icon per mode the identity can open, with a tooltip.
   - **Bottom:** a **≡** menu holding:
     - settings;
     - governance (admins);
     - theme and language;
     - system status (today's `RuntimeStatusChip`) and the update indicator;
     - logout.
   - The header row is removed. The chat keeps a slim title line with the panel toggle.
6. **A quiet conversation list.**
   - Each row shows a title and at most one state dot:
     - amber: waits for you, from a pending approval with its `conversation_id`;
     - pulsing: working, from `live_run_id`.
   - Search and "new" sit at the top of the column.
7. **Mobile, below 44rem.** Replaced on 2026-12-23 by `2026-12-23-cockpit-phone-frame-design.md`, built on
   2026-12-24: no dock. What follows is the earlier idea.
   - **Top:** Aura's presence, centred, with its status pill.
   - **Bottom:** a dock with Chat, Posta, Bacheca, the Aura panel, and **≡**.
   - **≡ "Altro"** is a bottom sheet with the other destinations, theme, language and logout.
   - **The Aura panel** opens as a bottom sheet.
   - **The conversation list** opens as a left drawer.
8. **One breakpoint table.** The shell's JS queries and its container queries read the same
   values. Today 44rem and 64rem live in CSS and are repeated by hand in `useSidePanel.ts`.

## Non-goals

- **No new card content.** These need structured fields on the approval payload that do not exist
  today, so they are a later spec:
  - a header line, recipient chips, "checked / not checked", expiry;
  - the four-answer layout ("solo questa volta", "non chiedere più qui", "lo faccio io", "non
    inviare").

  This spec moves the existing cards; it does not redesign them.
- **No Memoria tab.** No read exists for "what Aura remembers about this person"; `/api/profile`
  is the profile form, not memory. A readable memory with provenance is its own spec. The panel
  keeps its two tabs.
- **No unread state.** The green "finished, not read" dot needs a per-person read marker the server
  does not keep.
- **No Feed, Idee or Obiettivi surfaces** (see Open questions).
- **No change to Telegram,** to the approval rules, or to what any existing endpoint returns.
  Plan 1 adds one read: the caller's pending message drafts across conversations.
- **No violet.** Aura keeps its blue palette (memory: cockpit palette deviation).

## Anti-goals

- **Two shells in the tree.** The new layout replaces the old one, slice by slice. A flag that
  keeps both is dark code.
- **A panel that hides the chat on a laptop.** At 1280px the chat column must stay readable with
  the panel open. If it does not, the panel collapses first.
- **A decision reachable only from one place.** Retiring the bell must not leave a pending card
  findable only by scrolling a conversation: Da decidere lists them all.
- **A card that clips what it asks to approve.** That is worse than today's inner scroll, not a
  style issue.

## Approaches

**Building it.**
- **A. In place, slice by slice (chosen, my call).**
  - Each plan replaces one piece of the live shell and ends in a VM check.
  - `AppShell.tsx` is split into slot components (rail, conversation column, chat, right slot) in
    the first task that touches it, because it sits at 593/600 lines.
- **B. A new shell built beside the old one, switched at the end.** This is how the spike was
  built.
  - It shows the whole picture early.
  - But it keeps two shells, defers every VM check to the switch, and repeats the 2026-11-26/30
    loop that "live before polish" exists to stop.
- **C. Keep the header, only open the panel by default.** This is the cheapest. But it keeps the
  nine-tab row and the bell, which are what the operator called heavy.

**The right slot** (operator, 2026-12-21, from three options):
- **Takes its place (chosen).** One column on the right. The Aura panel is the base tenant, and
  an artifact, the browser or a worker replaces it.
- A third column (chat, artifact, panel) was rejected: it squeezes the chat on a laptop.
- Panel closed by default, as today, was rejected: it loses the "N decisioni ti aspettano" that is
  always in view.

**Rail and list: shadcn `sidebar` or hand-built.**
- The shadcn registry has `sidebar-09` ("Collapsible nested sidebars": an icon rail plus a second
  column). It is the rail-and-list shape exactly.
- Its `sidebar` primitive brings `sheet`, `separator`, `tooltip`, `input`, `skeleton` and
  `use-mobile`, and supports `side="right"`.
- Plan 2's first task measures it in the cockpit before adopting it.
- One known misfit: `useIsMobile` is a 768px viewport query. Aura's shell uses 44rem/64rem
  container queries, so adopting the primitive means pointing it at the shell's one breakpoint
  table (Goal 8), not adding a third system.
- If it does not fit, the rail is hand-built on Aura's `Drawer` and `tooltip`.
- The right slot is not a shadcn sidebar: it must stay resizable for artifacts, and it stays on
  `react-resizable-panels`.

## Ecosystem search (2026-12-21)

| Query / source | Candidate | Licence, activity | Taken? |
|---|---|---|---|
| shadcn registry, `sidebar-09` / `-07` / `-15` (`ui.shadcn.com/r/styles/new-york-v4/*.json`, read 2026-12-21) | `sidebar` primitive and the nested-sidebar block | MIT, maintained | Candidate for rail and list; measured in Plan 2, Task 1 |
| OpenBot (`CopilotKit/OpenBot`, `7fce7ae`, 2026-12-20), run in Docker on its fake-API workbench | its app shell | MIT, active | Ideas only (see OpenBot); it is a whole product, not a component |
| LibreChat (`b3701195`) | `SidePanel/` right panel with an icon nav | MIT | Pattern only |
| assistant-ui (already a dependency) | thread primitives | MIT | Kept: the card move uses `ThreadPrimitive`'s viewport |

No project covers the whole need (a multi-identity agent cockpit shell with a persistent agent
panel). The pieces above cover the layout primitives.

## LibreChat / Hermes

- **LibreChat** (`D:/tmp/LibreChat`, `b3701195`, 2026-12-15).
  - `client/src/components/SidePanel/Nav.tsx` and `hooks/Nav/useSideNavLinks.ts`: one right panel
    with an icon strip (agent builder, skills, automations, prompts, tags, parameters, MCP, hide).
    One panel shows at a time.
  - `SidePanelGroup.tsx`: artifacts get their own resizable split (`artifacts-panel` next to
    `messages-view`).

  Aura takes:
  - one right panel with tabs chosen by icon;
  - artifacts in a resizable split that takes the right side while open.

  Aura leaves the builder tools in the panel. Aura's panel is about the agent's state, not its
  configuration.
- **Hermes** (`D:/tmp/hermes-agent`, `fe8f6d84f0`, 2026-12-16).
  - `web/src/pages/` is an operator dashboard of one page per area (Analytics, Channels, Chat,
    Config, Cron, Files, Logs, Mcp, Models, ...).
  - Its chat is a terminal with a structured-events sidebar beside it (`components/ChatSidebar.tsx`).

  Aura takes nothing for the layout: Hermes is a console for whoever runs it, while the cockpit is
  a person's daily surface. It confirms keeping admin areas (governance) out of the daily rail's
  first rank.

## Muse

Read from screenshots of Muse's own app on 2026-12-21, desktop and mobile:
`D:\tmp\aura-spike-shell\muse-app\` (18 files) and `muse-app\mobile\` (8 files).

What Muse does:
- **Desktop.** An icon rail; a quiet chat list; the chat; a right panel with the avatar, a status
  line and icon tabs (activity timeline, approval history, soul/memory).
- **Mobile.**
  - The avatar sits at the top centre.
  - The panel opens as a bottom sheet.
  - The chat list opens as a drawer.
  - A dock carries ≡, which opens a sheet with the rest.

**Secondary chats** (the operator had Muse asked on 2026-12-22; its own account, except where seen):
- One main chat, and under it the secondary ones, with a + to add one (seen).
- The person opens one from the app, or Muse does when asked: with the main chat's context, or empty.
- They share memory, files, goals and connectors, not the transcript.
- An approval appears in the chat whose work raised it, and in the panel's list.
- Work the main chat hands to a secondary one brings its result back to the main one.
- A scheduled task answers in the chat that made it, or in the main one if that is archived.
- They never close by themselves: the person archives or deletes them.

For Plan 2 only: Aura's conversations are all equal today, and whether one becomes the main one is
the operator's choice, not decided here.

Not done: asking Muse how its mobile layout behaves. It answered again on 2026-12-22. The questions
are owed before Plan 3 (mobile).

## OpenBot

Run on 2026-12-21 in Docker (`oven/bun`, its `desktop-workbench` with the fake API); home screen
captured in `D:\tmp\aura-spike-shell\openbot\`. Two ideas:
- **A label under each rail icon** (Chats, Bots, Routines, Memory, ...). It is more legible than
  icon-plus-tooltip, but wider.
- **A "Needs you (3)" row at the top of the conversation list,** which gathers everything waiting
  for the person.

Neither is adopted yet (see Open questions).

## Threat before defence

This spec adds no gate and no read of another identity's data.
- The panel reads `GET /api/activity` and `GET /api/approvals`, both already scoped to the caller.
- The one new read, the caller's pending drafts, is scoped like the per-conversation read: the
  caller's identity, with RLS on `aura.message_drafts`.
  - What it protects: one identity's drafts from another.
  - What contains it already: the scoped context and RLS that the existing read uses.
  - No extra check is built.
- Retiring the bell removes a surface, not a check.
- Nothing to defend; no guard is built.

## Shape

### What moves where

| Today | After |
|---|---|
| `ModeSwitcher` tabs in the header | rail icons |
| brand in the header | Aura mark at the top of the rail |
| `ApprovalBadge` bell + `ApprovalList` popover | removed; Approvazioni → Da decidere, plus the amber dots in the list |
| `RuntimeStatusChip`, `UpdateIndicator` | ≡ menu (the update indicator also puts a dot on ≡) |
| theme, language, logout | ≡ menu |
| members' chat link | rail (it is a destination) |
| presence disc in `ChatWorkspaceControls`, opening the panel | the panel's head; the chat's title line gets a panel toggle |
| `ThreadApprovalCards` between thread and composer | inside the thread's scroll |
| `MobileAppSidebar`, `ModeTabBar` | mobile dock + ≡ sheet (Plan 3) |

### The right slot

- **Desktop (≥64rem).** The base tenant is `activity`, now the Aura panel. Opening `list`,
  `artifact`, `browser` or `worker` replaces it. Their close returns to `activity`, not to an empty
  slot.
  - An artifact opened from the list keeps `from: 'list'`: closing it returns to the list, and
    closing the list returns to `activity`.
  - A conversation switch that drops a browser or artifact tenant (`followConversation`) falls
    back to `activity`.
  - These are builder-check calls.
- **Auto-opens.** The base `activity` does not count as a tenant the person opened. An auto-open
  (the browser, the artifact list) may replace it, as it may replace an empty slot today
  (builder-check call).
- **Collapsing.** Collapsing is its own stored flag next to the tenant in `aura.shell.side-panel`.
  Today a missing key means closed. After this change a missing key means the base panel, and
  `collapsed: true` means the person closed it. Collapsing unmounts the slot, as closing does
  today (builder-check call).
- **Below 64rem.** The slot stays a drawer (a bottom sheet from Plan 3).

### Aura's presence (builder-check call)

There is one presence at a time.
- **Panel open:** it is in the panel's head.
- **Panel collapsed:** the disc stays in the chat's controls, as today, and its click reopens the
  panel.

The status line's three states come from data that is already fresh:
- the pending count, from the `useApprovals` poll plus the drafts read;
- "working", from the open conversation's run (`useChatActivity`).

Plan 1 adds no poll to the conversation list. Plan 2 decides it, with the dots.

### Calls I made (the operator can overturn each)

- **Approach A, in place.**
- **Plan 1 first.** It is the right panel and the card move: the most visible change, and the
  smallest.
- **Icons with tooltips on the rail,** Muse's way, not OpenBot's labels.
- **No "Needs you" row yet.** The amber dots plus Da decidere cover it.
- **The dock's four destinations:** Chat, Posta, Bacheca, Aura panel.

## Open questions for the operator

1. **OpenBot's labels under the rail icons:** yes or no? This is decided before Plan 2.
2. **OpenBot's "Ti aspetta" row at the top of the list:** yes or no? This is decided before
   Plan 2.
3. **Feed, Idee, Obiettivi** (consolidation items 13 and 14): drop them and correct the
   consolidation spec, or keep them for later? This does not block this spec.

## Plan outline

Each plan has at most five tasks. Each task ends with its own VM E2E and a stop with the operator.
Each plan is pushed before the next one starts.

**Plan 1: the Aura panel and the card in the thread** (detailed here).
1. **Da decidere, and no bell.**
   - The new read of the caller's pending drafts.
   - The Approvazioni tab lists pending approvals, questions and WhatsApp message drafts across conversations.
     Each row opens its conversation.
   - The tab icon gets a dot.
   - `ApprovalBadge` and `ApprovalList` are deleted with their tests, and their wiring in
     `ShellHeader.tsx` and `AppShell.tsx` goes too.
   - VM: park a WhatsApp message draft (to the operator's own number) in conversation A and a tool approval in B, open C, find both in the
     panel, and open A from its row.
2. **The panel's head.**
   - `AgentPresence` moves from `ChatWorkspaceControls` into the panel head, with the status line
     (pending count, working, idle).
   - The chat's title line gets the panel toggle.
   - VM: the head tracks a live run and a pending card.
3. **The panel as the base tenant.**
   - On desktop the slot opens with `activity`.
   - Artifact, browser and worker replace it, and their close returns to it.
   - Collapse is remembered.
   - `AppShell.tsx` is split into slot components in this task.
   - VM: deliver an HTML artifact, close it, get the panel back; reload, keep the collapse.
4. **Cards inside the thread.**
   - `ThreadViewport` (`chat/ExternalStoreChat_viewport.tsx`) gains a slot after the messages.
   - `ThreadApprovalCards` renders there, and its own inner scroll is removed: the thread's scroll
     replaces it.
   - `CompactionStatus`, the live-run hint and `SteerNotice` stay where they are, above the
     composer.
   - The thread scrolls to a new card.
   - The 2026-10-28 phone case (buttons below the clip) is re-checked at 390px.
   - VM: a long mail card on desktop and at phone width, all of it readable, buttons reachable.

**Next: compact cards** (operator, 2026-12-22: "usa pure anche per le tool card, tutto più compatto").
It gets its own spec and plan, and lands before Plan 2. It lifts this spec's non-goal of not
redesigning the cards.
- **Scope:** the approval card and the tool-call cards in the thread, both more compact.
- **Source of the layout:** assistant-ui's `elements-approval-card`, tried next to ours on
  2026-12-22 with the same 24-line mail: 565 px tall, with line breaks added, against our 971 px.
  Part of the difference is its smaller text and fewer choices.
- **Taken:** a plain title, and each value beside its name.
- **Kept from ours:** the three scopes, Rifiuta, Annulla esecuzione, 44 px buttons and the
  value's line breaks. The stock element has only Deny and two of the scopes.
- **Not taken:** `elements-elicitation-form` (no date or number inputs, no countdown),
  `elements-option-list` for approvals (one click commits), and `elements-scroll-anchor` (a timed
  demo).
- **Tool cards, tried and chosen the same day** (operator: "molto bene, prossimo lavoro di UI/UX").
  One turn with five tools, one of them failed, drawn both ways in a throwaway copy of the cockpit
  at 1100 px and 390 px:

  | State | Ours | `run-activity` |
  |---|---|---|
  | working | 147 px | 81 px |
  | finished | 122 px | 62 px |
  | list open | 254 px | 253 px, with `tool-call` rows |

  - **Taken:** `elements-run-activity` as the one line for a turn's work, and `elements-tool-call`
    for each tool, in plain words. An MCP tool uses the title its server declares.
  - **Not taken:** `elements-tool-group` (run-activity already groups), `elements-tool-error`
    (Aura has no per-tool retry or skip), `elements-agent-status` (the presence disc says it) and
    `elements-tool-timeline` (read, not tried: the same job as run-activity).
  - **To fix when adopting:** the closed line must say that a tool failed; `SwapLabel` in
    `elements-surfaces` crashes under the React Compiler ("Should have a queue") and rendered only
    with `"use no memo"`; its 27-31 px rows need a touch height; the open chevron did not turn.
  - **Not measured:** a live run, a reasoning span inside the line, a refused, held or
    interrupted call, and the typed displays our rows open.

- **Several approvals at once** (operator, 2026-12-22: three parallel calls draw three full cards in
  a row, "non è semplice capire"; shape approved the same day). Each parked call has a card of its
  own (`2026-11-27-unified-tool-approval-design.md`), and `ThreadApprovalCards` draws them all in full.
  - One card holds them: a title with the count, and one line per call with its title, recipient and
    state.
  - One call is open at a time, with all its values. Deciding it opens the next, and clicking a line
    opens that one.
  - Each call is decided on its own values. There is no "approve all": nobody accepts what they
    have not seen. "Rifiuta tutte" is left out until asked for.
  - A single call shows no list.
  - **Hermes** (`fe8f6d84f0`, `apps/desktop/src/components/assistant-ui/tool/approval.tsx`): a card
    stack, one request at a time with its position and total. Aura takes that and keeps the whole
    list in view.
  - **VM:** three parallel mails to the operator's own address, decided one by one.

**Plan 2: rail and quiet list.**
1. Measure the shadcn `sidebar` in the cockpit and settle the breakpoint table.
2. The rail and the ≡ menu, and the header row removed.
3. The conversation column with the state dots (amber, working).
4. Answer open questions 1 and 2 and apply them.

**Plan 3: mobile.** Ask Muse first.
1. The dock.
2. The ≡ sheet.
3. The panel as a bottom sheet.
4. The presence at the top.
5. The list as a drawer.

**Plan 4: the composer and a visual pass.**
1. The composer as one rounded field, with attach, effort and send inside it.
2. Type scale and tokens.
3. One colour, one meaning.
4. The four Italian strings missing their accents:
   - `resources.profile.ts:52`;
   - `resources.login.ts:159`;
   - `resources.onboarding.ts:241`;
   - `resources.settings.ts:279`.
5. "Email operatore" becomes "Email", and the English left in governance is translated.

**Later specs, not planned here:**
- the approval card's content (structured fields, the four answers, "why I ask");
- the Memoria tab with readable memory and provenance;
- the unread state;
- the conversation API's per-row state, if the client-side dots prove too stale.

## Tests that will need rebaselining

These change because the markup changes, not to make a red pass. Each change is named in its
task's commit.
- `web/src/__tests__/readabilityTokens.test.ts`: rem sizes only, no px.
- The calm-prism visual baselines (`web/e2e/chat-calm-prism.spec.ts`), and the e2e fixtures that
  hard-code English labels and the old tab bar.
- `web/src/__tests__/AppShell.*.test.tsx`.
- `web/src/shell/ChatSidePanel.test.tsx`, `useSidePanel.test.ts`, `SidePanelDrawer.focus.test.tsx`.
- `web/src/activity/ActivityPanel.test.tsx`, `ApprovalsTab.test.tsx`.

## What the E2E will not prove

- **Other identities' cockpits.** The VM run uses the operator's identity, and one member's if
  available. Every role and locale is not driven.
- **Real phones.** Mobile is checked at 390px in desktop Chrome, not on a real phone.
- **Long-term freshness.** The amber and working dots are checked for freshness on one run. A
  long-lived tab's poll drift is not measured.
- **A third-party MCP card** taller than the Gofer mail card. The tallest card on the VM is the
  mail card.

## PRD

No amendment now. After Plan 1's VM run, prd.md §12 (Workspace, shell and web) records the
measured layout:
- the right slot's base tenant;
- the bell's retirement;
- the card inside the thread.

That paragraph cites the verification file, following the PRD-first rule.

## Left to the builder

- The rail's exact width, icon set and order.
- The status line's wording beyond the three states.
- The scroll behaviour when several cards are pending.
- Whether the right slot's collapse is a button, a drag to zero, or both.
