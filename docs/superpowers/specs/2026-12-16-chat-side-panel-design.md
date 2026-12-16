# One panel beside the chat: the agent's browser and its web artifacts

Date: 2026-12-16. Status: draft, builder check done (one correction: versions use `metadata.box_path`, not `source_ref`); awaiting the operator's approval.

## Why

The operator (2026-12-16): "rifare la card anche per agent browser come ce l'ha ChatGPT con i
pannelli divisi", and for web artifacts: "iterarci con l'agente commentando punti precisi e vedere
il browser". Asked where: "un solo pannello a destra della chat".

Today:

- **The live browser.** `BrowserLiveView` sits inside the agent's message
  (`web/src/chat/ExternalStoreChat_messages.tsx:196`), 70dvh tall. It scrolls away with the
  chat, and it squeezes the chat while it is in view.
- **An HTML artifact.** It opens in `ArtifactWorkspace` (`web/src/chat/artifacts/
  ArtifactWorkspace.tsx`), which covers the whole chat. While the artifact is open, the
  operator cannot read the conversation or write to the agent.
- **Pointing at a spot of an artifact.** There is no way to do it. Feedback is free text ("il
  grafico in alto a destra"), and the agent has to guess which element is meant.
- **Versions.** Two deliveries of the same artifact are not linked. Every `send_file` makes a
  separate asset, the adapter (`cmd/aura/send_file_asset_adapter.go`) records no source path, and
  every bundle is named `bundle.html`.

## Goals

1. **One right-hand panel beside the chat** shows either the agent's live browser or one web
   artifact. The chat stays readable and writable next to it.
2. **The live browser moves into the panel.** The agent's turn keeps a compact card that shows
   the current step and opens the panel.
3. **Artifact versions.** An artifact the agent rebuilds shows as v1, v2, … of one artifact, with
   a stepper in the panel.
4. **Pins.** The operator clicks a precise point of an artifact, writes a note, adds more pins,
   and sends them to the agent in one message. The agent fixes the source and delivers a new
   version.

## Non-goals

- **No stored comments, threads or replies (operator, 2026-12-16: "pin solo nel pannello").**
  Pins live in the panel until they are sent. Once sent, they are a chat message, which is
  already stored.
- **No pins on the live browser.** Take-control already covers "click here".
- **No sharing of artifacts outside Aura.** No public links.
- **No change to Telegram or to the `/browser` page.**
- **No change to the Craft apps' preview** (`PreviewModal`, `EditInCraft`).

## Anti-goals

- **A panel that steals the screen.** An artifact opens there only when the operator clicks it.
- **Two live views of one browser session at once.** The server keeps one viewer per session,
  and a second viewer ends the first.
- **A pin that carries a note the operator did not write.** The note is typed in the cockpit,
  never inside the artifact frame.

## Approaches (operator chose C, 2026-12-16)

- **A — artifact-server's UI inside the panel.** Dropped after a measurement. On 2026-12-16
  `ghcr.io/plannotator/artifact-server` v0.2.0 was tried locally: publish, versions, a comment
  read and answered over MCP. The loop works and its MCP annotations are clean. It still cannot
  sit behind Aura:
  - its team mode signs in only through OIDC/WorkOS (the trusted-header adapter is deferred
    upstream, decision 0025);
  - it serves content from a wildcard content domain, which IP access such as the lab VM cannot
    have;
  - one installation is one trust boundary (decision 0015), while Aura isolates each identity.
  - It also has no Italian: upstream issue plannotator/artifact-server#176 is open.
- **B — artifact-server headless over MCP, with Aura's own UI.** Dropped for the same isolation
  reason. Each identity would need its own server, all to get comment storage, which the
  operator does not want.
- **C — everything inside Aura (chosen).** The panel reuses the right-hand slot and the sealed
  artifact preview Aura already has. Versions come from one field the asset already carries.
  Pins come from Hermes's MIT picker, injected server-side.

## Ecosystem search (2026-12-16)

The queries were: `WebSearch` "open source library annotate web page elements visual feedback
for AI coding agents pick element selector comment", `gh repo view`, and the artifact-server
trial above.

| Candidate | Licence | Activity | Verdict |
|---|---|---|---|
| plannotator/artifact-server | Apache-2.0/MIT | v0.2.0, active | Approach A, dropped (above) |
| maxritter/open-claude-artifacts | does not allow reuse | — | Its core is a sync with claude.ai, so there is nothing to take |
| benjitaylor/agentation | "Other" (PolyForm Shield, per its listing) | pushed 2026-12-05, 5.7k★ | Closest in function, but the licence rules it out for a product that is resold |
| aidenybai/react-grab | MIT | pushed 2026-12-11, 7.8k★ | Picks elements of the React app that hosts it, not of a page framed inside that app |
| pi-annotate, browser-annotations, ZingIt, Astrotation | MIT per their listings, not verified | — | An extension, a CDP injector or a dev toolbar: none injects into a sandboxed frame |
| Hermes `apps/desktop/src/lib/preview-annotate/` | MIT (Nous Research) | fe8f6d84f, 2026-12-16 | **Taken.** Vanilla JS, written to be injected into a guest page |

## LibreChat / Hermes

Read at LibreChat `b3701195` (2026-12-15) and Hermes `fe8f6d84f0` (2026-12-16).

- **LibreChat**
  - `client/src/components/SidePanel/SidePanelGroup.tsx`: a resizable group in which the
    messages default to 50% and keep at least 30%. Below the breakpoint the artifact becomes a
    bottom sheet.
  - `client/src/components/Artifacts/Artifacts.tsx` and `ArtifactVersion.tsx`: a version
    dropdown.
  - There are no comments back to the model and no browser view.
  - Aura takes the 50/50 default with a floor for the chat, and the version stepper.
- **Hermes**
  - `apps/desktop/src/app/chat/right-rail/preview-pane.tsx`: one right rail that hosts both the
    browser and the artifacts (`iframe sandbox="allow-scripts"`). It opens only when the user
    clicks ("no-hijack").
  - `lib/preview-annotate/in-page.ts` (913 lines): pick an element or an area, numbered pins.
  - `pack.ts` (158 lines): one pin becomes labelled lines (target, selector, markup, styles,
    note), because "an agent given only the picture greps for the wrong div".
  - `flush.ts`: the pins go to the composer as one message.
  - Hermes crops an image of each pin with Electron's `capturePage`, which a browser page cannot
    call.
  - Aura takes the single rail with two tenants, the in-page picker and the packing, and the
    composer as the destination.
  - Aura leaves the crop: the agent can take its own screenshot of the selector with the
    Playwright already in its box.
  - Aura also leaves Hermes's no-hijack rule for the browser (see Shape).

## Threat before defence

- **Pins**
  - *What they protect:* nothing. They are input the operator gives the agent.
  - *The threat:* the artifact's own scripts share the frame with the injected picker, so they
    can forge a pin's selector, text or markup and push instructions into the agent's next turn.
  - *What already contains it:* "Invia all'agente" fills the composer, and the operator sees and
    edits the text before sending it. The note is typed in the cockpit. The artifact was built by
    the same agent that reads the pins. So the only check is a length cap per field; there is no
    content filter.
- **The postMessage channel from the frame**
  - The frame's origin is `"null"`, so an origin check proves nothing.
  - The cockpit accepts a message only when `event.source` is that frame's `contentWindow`, and
    only in the pin shape it expects.
  - Every other message is dropped.
- **The browser in the panel**
  - The relay, the one-viewer rule and take-control do not change, so there is nothing new to
    contain.
- **Versions**
  - `metadata.box_path` is a path inside the identity's own box, on an asset row the owner already
    owns.
  - `ListForThread` is already owner-scoped. Nothing new is exposed.

## Shape

### The panel

```
┌ nav ┐┌──────────── chat ────────────┐┌──────────── panel ─────────────────┐
│     ││ … agent: apro il sito …      ││ [Browser]  www.example.it    LIVE ✕│
│     ││ ┌──────────────────────────┐ ││ ┌────────────────────────────────┐ │
│     ││ │ 🌐 Browser · clic su     │ ││ │                                │ │
│     ││ │   "Accedi"        [Apri] │ ││ │       live frame               │ │
│     ││ └──────────────────────────┘ ││ │                                │ │
│     ││                              ││ └────────────────────────────────┘ │
│     ││ [ composer ……………………… ]     ││ [Prendi il controllo]              │
└─────┘└──────────────────────────────┘└────────────────────────────────────┘

artifact tenant:
┌──────────── panel ─────────────────────────────┐
│ ← dashboard.html   ‹ v2 di 3 ›  [Commenta] ⤓ ✕ │
│ ┌────────────────────────────────────────────┐ │
│ │  artifact (sealed frame)       ①           │ │
│ │                         ②                  │ │
│ └────────────────────────────────────────────┘ │
│ ① il titolo è troppo grande   ✕                │
│ ② manca la legenda            ✕                │
│              [Invia all'agente (2)]            │
└────────────────────────────────────────────────┘
```

- **One slot, one tenant.** The slot `AppShell.tsx` already mounts after the chat holds exactly
  one of four tenants:
  - the worker,
  - the artifact list,
  - one artifact,
  - the browser.
- **One state for the slot.** `useArtifactsPanel` and `useWorkerPane` are replaced by one hook
  that holds which tenant is in the slot. The last tenant opened replaces the one before.
  Today's worker-versus-list exclusion becomes a general rule.
- **AppShell is split.** `AppShell.tsx` is at 595 lines, so the slot's mounting moves out of it
  in the same change.
- **Widths.**
  - The worker and the list keep their sizes (24rem and 19rem).
  - The artifact and the browser open at 50% of the chat-plus-panel width, at least 24rem.
  - The chat keeps its 380px floor (`CHAT_WORKSPACE_MIN_WIDTH`).
- **Mobile.** Below `lg`, the slot is the right-hand `Drawer` it already is, at full width.
- **`ArtifactWorkspace` is removed.** It is the viewer that covers the chat. Its "expand" becomes
  "open in the panel", and `HtmlArtifactViewer` renders inside the panel.

### The browser tenant

- **The card in the turn.** When the latest turn has a live browser session
  (`turnBrowserSession`, `web/src/chat/browser/liveBrowserSession.ts`), the turn shows a compact
  card in place of the 70dvh view. The card has the site, the current step (the last
  `browser__*` call) and a button that opens the panel.
- **Opening (operator's ChatGPT model, not Hermes's no-hijack).** The panel opens by itself the
  first time a turn starts a session, if the slot is empty or shows the artifact list. It does
  not replace a worker or an artifact the operator opened. Once the operator closes it, it does
  not reopen during that turn. *(Builder's call, stated here so it can be corrected.)*
- **Content.** The panel shows `BrowserLiveView` as it is, with its header, LIVE state and
  take-control. The chat beside it already shows the steps, so the panel does not repeat them.
- **One video at a time.** Only one of the panel, the card and `/browser` mounts the live view;
  the card never mounts it.
- **The viewer's lifetime.** The panel mounts `BrowserLiveView` only while the browser tenant is
  shown. When another tenant replaces it, or the panel closes, the view unmounts. That closes its
  stream and gives back take-control, as closing the view already does. If `/browser` or another
  tab takes the viewer over, the panel shows the ended state `BrowserLiveView` already has. The
  auto-open fires once per session, so the two never fight. *(Builder's call.)*
- **Older turns.** Only the latest turn shows the card, as only the latest turn shows the view
  today. When the session ends, the card shows the last step and has no open button.
  *(Builder's call.)*

### Versions

- **Recording the source path.** `send_file` passes the box path it was given to the adapter,
  through `AssetDeliverer` and `assets.AgentIngestRequest`, which both gain the field; their
  fakes change with them. The box path has passed `withinBoxWorkspace`, so it is absolute; it is
  stored cleaned with `path.Clean`, for example `/workspace/artifacts/<name>/bundle.html`. The
  adapter writes it to the asset's existing `metadata` jsonb as `box_path`. No migration is
  needed.
- **Why not `source_ref`.** The builder check, verified 2026-12-16, found that `source_ref` is
  the idempotency key of agent deliveries. Migration 0112 has a unique index on
  `(identity_id, source_kind, source_ref)`, and `CreateAsset` resolves a conflict on it by
  returning the existing row. A second delivery with the same `source_ref` would come back as v1
  and never become v2. `source_ref` therefore stays empty for `send_file`, as it is today.
- **Grouping.** The cockpit groups the thread's assets (`GET /api/assets?thread_id=`, already
  scoped to the owner and the thread) that share a `metadata.box_path` into one artifact.
  Versions are ordered by `created_at`.
  - Consecutive deliveries with the same `content_hash` show as one version.
  - The thread's artifact list shows one row per artifact.
  - The stepper moves between versions.
- **Deliveries without a box path.** Older deliveries stay single, as today.
- **The skill.** `web-artifacts-builder`'s `SKILL.md` already keeps each artifact's source under
  one folder. It gains one line: rebuild in place, then `send_file` the same path, so the
  cockpit shows the new delivery as a version.

### Pins

- **Injection.** `prepareArtifactHTML` (`internal/agui/artifact_render_html.go`) injects the
  picker next to the runtime shim, under the same sealed CSP. This happens only when the render
  URL asks for it (`?annotate=1`). Without it, the document is byte-identical to today's.
- **The picker.** It is a port of Hermes's `in-page.ts`, trimmed to pick an element or an area
  and draw numbered markers. It sends `{n, selector, tag, text, rect}` to the parent by
  `postMessage`. The port keeps Hermes's MIT notice.
- **The note.** The cockpit receives the pick (checking the source, as in Threat), and the
  operator types the note in the panel's pin list. A pin can be removed.
- **Pins and versions.** *(Builder's calls.)*
  - "Commenta" is offered on the newest version only. Older versions are for looking.
  - Opening an artifact from a chat card shows the version that card delivered.
  - A new version arriving while the panel is open:
    - with no unsent pins, the panel moves to it;
    - with unsent pins, it stays and shows "v3 disponibile".
  - Closing the panel or moving to another version with unsent pins asks for confirmation,
    through the close guard the previews already use (`previewCloseGuardContext`).
- **"Invia all'agente".** It packs every pin into one text in the composer
  (`requestComposerDraft`), in the shape of Hermes's `pack.ts`:
  - the artifact name and version,
  - its `box_path` (where the source lives: the agent edits the source, not the bundle),
  - then for each pin its number, target line, selector, text excerpt and note.
  The operator reads it and sends it. No new API carries it.

## Plans (each ends in an E2E on the lab VM, through Claude in Chrome, and a stop with the operator)

1. **Panel and browser.** Frontend only.
   - The single slot state and the AppShell split.
   - The browser tenant and the card in the turn.
   - E2E: the agent opens a site, and the panel opens beside a usable chat. Take-control works,
     `/browser` still works, and the 390px drawer works.
2. **Artifact in the panel, with versions.**
   - `ArtifactWorkspace` is removed.
   - `send_file` records `metadata.box_path`.
   - The versions stepper.
   - The skill line.
   - E2E: the agent builds a dashboard and then changes it, and the panel shows v1 and v2. This
     run also measures pnpm 12.29.0 on the VM box, building the artifact template.
3. **Pins.**
   - The injected picker.
   - The pin list and the note.
   - Packing into the composer.
   - E2E: three pinned requests on a real dashboard. Each fix must touch the pinned element
     (3/3), with a version appearing for each.

## What the plan-3 measurement will not prove

Three pins on one dashboard do not show that pins beat a plain description on every artifact. They
show that the agent can find and fix a pinned element from the packed text. Free-text feedback
stays available, and nothing is gated on pins.

## Left to the builder

- The exact names of the slot hook and the extracted shell component.
- How `?annotate=1` reaches the render route from `HtmlPreview`.
- The packed text's exact labels. They are in English, like every prompt Aura gives a model; the
  operator's note stays in their own words.
- The length caps on the pin fields.
- The card's look, within the cockpit's blue palette and its premium bar.
