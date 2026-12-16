# Chat side panel, plan 2: the artifact beside the chat, with versions — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An HTML artifact opens in the right-hand panel beside a usable chat. An artifact the agent rebuilds shows as v1, v2, … of one artifact, with a stepper.

**Architecture:**
- **The panel.** The slot from plan 1 (`useSidePanel`, `ChatSidePanel`) gains a fourth tenant, `artifact`, rendered by the existing `HtmlArtifactViewer`. `ArtifactWorkspace`, the viewer that covers the chat, is removed.
- **The source path.** `send_file` passes the box path it was given down to the asset row, as `metadata.box_path`. No migration.
- **The grouping.** The cockpit groups a thread's agent assets by that path into versions.

**Tech Stack:** Go (internal/agent/tools, internal/assets, cmd/aura), React 19, TypeScript, react-resizable-panels v4, TanStack Query, react-i18next, vitest.

**Spec:** `docs/superpowers/specs/2026-12-16-chat-side-panel-design.md`, sections "The panel" (the `artifact` tenant, `ArtifactWorkspace` removed) and "Versions". Pins are plan 3.

## Global Constraints

- **One tenant at a time.** The slot holds one of `list`, `worker`, `artifact` or `browser`. Opening one replaces the one before.
- **An artifact opens only on a click** (spec anti-goal "a panel that steals the screen"). No auto-open of the `artifact` tenant.
- **Sizes.** The artifact uses the browser's size: `defaultSize="50%"`, `minSize="24rem"`, with no `preserve-pixel-size`. The chat keeps `CHAT_WORKSPACE_MIN_WIDTH` (380px). Below `lg` it is the right `Drawer` at full width (`wide`).
- **Conversations.** The `artifact` tenant is never persisted, and it closes when the active conversation changes, like the browser.
- **`metadata.box_path`.** It is the box path `send_file` was given, stored with `path.Clean`, for example `/workspace/artifacts/<name>/bundle.html`. It is set only by `send_file`. `source_ref` stays empty for `send_file`: it is the idempotency key, and a second delivery with the same `source_ref` would return v1 (spec, "Why not `source_ref`").
- **Grouping.**
  - Agent assets of the thread that share `metadata.box_path` are one artifact.
  - Versions are ordered by `created_at`, oldest first.
  - Consecutive deliveries with the same `content_hash` are one version.
  - An asset without a box path is an artifact of its own.
- **No new endpoint.** The cockpit reads `GET /api/assets?thread_id=` through `useThreadArtifacts`'s cached query, `['assets', threadId]`.
- **Copy.** Every new string goes in both English and Italian. Italian uses "tu".
- **No dead code.** `ArtifactWorkspace.tsx`, `artifactWorkspaceContext.ts` and their tests are deleted, as are the `onExpand={closeSide}` wiring and the ArtifactWorkspace comment in `ExternalStoreChat.tsx`.
- **File size.** Every file is ≤ 600 LOC.
- **Where tests run.**
  - Go tests run in WSL, touched tests only: `go test -race -count=1 -run '<names>' ./<pkg>/`.
  - Web tests run on the Windows host from `D:\Aura\web`: `npx vitest run <files>`. Run `npm run typecheck` once per task.
  - The web build that goes on the VM is `npm run build`, which writes `internal/webui/dist`. That directory is committed with the task.
- **Live checks.**
  - Each task goes on the lab VM with `scripts/lab_vm_deploy.sh aura`, with no push. The push happens once, when the plan is done (CLAUDE.md, 2026-12-16).
  - The lab overlay's `AURA_SANDBOX_IMAGE: aura-sandbox:lab-c44951c59` line is added back after each deploy until plan 1's push brings the restore fix into the edge image.
  - The check drives the operator's Chrome with Claude in Chrome. The run's file is `docs/superpowers/verification/2026-12-16-chat-side-panel-artifacts.md`.

## Review Focus

- **Clicking an older chat card.** It opens the version that card delivered, not the newest. *Test in Task 3:* `opens the version the card delivered`.
- **The same bundle delivered twice with no change.** It shows as one version, not v1 and v2. *Test in Task 2:* `collapses consecutive equal content hashes`.
- **A box path that differs only by `./` or `//`.** It is the same artifact. *Test in Task 2:* the Go test `TestIngestAgentFileRecordsTheCleanBoxPath`, with `/workspace/a//b/./bundle.html` stored as `/workspace/a/b/bundle.html`.
- **A deleted version.** It disappears from the stepper, and the others keep their order. *Test in Task 2:* `drops deleted and canceled assets before grouping`.
- **A new version while the panel shows the newest.** The panel moves to it. If the panel shows an older version, it stays there. *Test in Task 3:* `follows a new version only from the newest`.

## Decisions taken while writing this plan

- **The tenant.** `{ kind: 'artifact'; assetId: string; fileName: string; mimeType: string; from: 'chat' | 'list' }`.
  - `from: 'list'` gives the viewer's close button a "back to the list" meaning: it reopens the list tenant.
  - `from: 'chat'` closes the slot.
  - The panel id is `SIDE_PANEL_IDS.artifact = 'chat-artifact'`.
- **The context.** `SidePanelBrowser` becomes `SidePanelSlot`, the hook becomes `useSidePanelSlot`, and it gains `shownArtifactId: string | null` and `openArtifact(artifact: RendererProps, from: 'chat' | 'list'): void`. `BrowserTurnCard` is updated to the new names.
- **The list.** A row whose `mime_type` is `text/html` opens the `artifact` tenant with `from: 'list'`. Every other row keeps the `PreviewModal` it opens today, because the spec does not change the Craft previews.
- **The chat card without a slot.** Outside the chat shell there is no `SidePanelContext`. There, `InlineHtmlArtifact` keeps its existing full-screen `Dialog` fallback.
- **The deliverer seam.** Its positional strings become one struct, so the new box path cannot be swapped with a neighbouring string: `tools.AgentDelivery{IdentityID, ThreadID, ToolCallID, BoxPath, HostPath, FileName, MIMEType string; Size int64}`, and `IngestAgentDelivery(ctx, d AgentDelivery) (string, error)`. `image_generate` passes an empty `BoxPath`.
- **Where `path.Clean` runs.** In `assets.IngestAgentFile`, once, for every caller.

## File structure

- `web/src/shell/useSidePanel.ts`: the `artifact` tenant and `openArtifact`.
- `web/src/shell/sidePanelContext.ts`: `SidePanelSlot`, `useSidePanelSlot`.
- `web/src/shell/ChatSidePanel.tsx`: renders the `artifact` tenant, through `ArtifactPanelView`.
- `web/src/chat/artifacts/ArtifactPanelView.tsx` (new): the tenant's view, which is the expanded `HtmlArtifactViewer` and, from Task 3, the stepper.
- `web/src/chat/artifacts/InlineHtmlArtifact.tsx`, `ArtifactsPanel.tsx`: open the tenant.
- `web/src/AppShell.tsx`, `web/src/chat/ExternalStoreChat.tsx`: lose `ArtifactWorkspace`.
- `web/src/chat/artifacts/artifactVersions.ts` (new): `groupArtifactVersions`, `versionOf`.
- `web/src/chat/attachments/types.ts`: `Asset` gains `content_hash?` and `metadata?`.
- `internal/agent/tools/send_file_ingest.go`, `send_file.go`, `send_file_sandbox.go`, `image_generate.go`: the box path through the seam.
- `cmd/aura/send_file_asset_adapter.go`, `internal/assets/types.go`, `internal/assets/ingest_agent.go`: `BoxPath` to `metadata.box_path`.
- `internal/skills/embed/web-artifacts-builder/SKILL.md`: one line in Step 5.

---

### Task 1: The artifact opens in the panel

**Files:**
- Modify: `web/src/shell/useSidePanel.ts`, `web/src/shell/sidePanelContext.ts`, `web/src/shell/ChatSidePanel.tsx`, `web/src/chat/browser/BrowserTurnCard.tsx` and its two tests that type the context (`BrowserTurnCard.test.tsx`, `browserLiveThread.test.tsx`: the rename only), `web/src/chat/artifacts/InlineHtmlArtifact.tsx`, `web/src/chat/artifacts/ArtifactsPanel.tsx`, `web/src/AppShell.tsx`, `web/src/chat/ExternalStoreChat.tsx`, i18n resources for any new string
- Create: `web/src/chat/artifacts/ArtifactPanelView.tsx`
- Delete: `web/src/chat/artifacts/ArtifactWorkspace.tsx`, `web/src/chat/artifacts/artifactWorkspaceContext.ts` and any test of theirs
- Test: `web/src/shell/useSidePanel.test.ts`, `web/src/shell/ChatSidePanel.test.tsx`, `web/src/chat/artifacts/ArtifactsPanel.test.tsx`, a new `web/src/chat/artifacts/InlineHtmlArtifact.test.tsx`

**Interfaces:**
- Consumes: plan 1's `useSidePanel(surfaces, basePanelIds, conversationId)`, `ChatSidePanel`, `SidePanelContext`.
- Produces:
  - `SidePanelTenant` gains `{ kind: 'artifact'; assetId; fileName; mimeType; from: 'chat' | 'list' }`;
  - `SidePanelSlot { shownSession; openBrowser; autoOpenBrowser; shownArtifactId: string | null; openArtifact(artifact: RendererProps, from: 'chat' | 'list'): void }`;
  - `ArtifactPanelView({ artifact: RendererProps; onClose: () => void })`.

- [ ] **Step 1: Write the failing tests**
  - `useSidePanel.test.ts`:
    - `opens an artifact in the slot and replaces the browser` (after `open({kind:'browser',…})`, `open({kind:'artifact',…})` leaves `tenant.kind === 'artifact'` and `panelIds` ending in `'chat-artifact'`);
    - `never auto-opens an artifact` (`autoOpen({kind:'artifact',…})` on an empty slot leaves `tenant === null`);
    - `closes the artifact tenant when the conversation changes`;
    - `does not persist the artifact tenant` (localStorage `aura.shell.side-panel` is absent after opening one).
  - `ChatSidePanel.test.tsx`:
    - `renders the artifact tenant at 50% with a 24rem floor` (the panel with id `chat-artifact` has `defaultSize` `50%`);
    - `closing an artifact opened from the list shows the list again`;
    - `closing an artifact opened from the chat empties the slot`.
  - `ArtifactsPanel.test.tsx`:
    - `an HTML row opens the artifact tenant` (the slot's `openArtifact` is called with `from: 'list'`);
    - `a non-HTML row still opens the preview modal`.
  - `InlineHtmlArtifact.test.tsx`:
    - `the expand button opens the panel` (inside a `SidePanelContext`, `openArtifact` is called with `from: 'chat'`);
    - `falls back to the dialog outside the shell`.

- [ ] **Step 2: Run them to verify they fail**

Run: `npx vitest run src/shell/useSidePanel.test.ts src/shell/ChatSidePanel.test.tsx src/chat/artifacts/ArtifactsPanel.test.tsx src/chat/artifacts/InlineHtmlArtifact.test.tsx`
Expected: FAIL. The `artifact` kind does not exist yet.

- [ ] **Step 3: Implement**
  - **The slot.** Add the tenant and `openArtifact` to `useSidePanel`. The `artifact` is dropped in `followConversation` like the browser. `autoOpen` ignores the `artifact` kind. `writeStored` already removes every tenant but list and worker.
  - **The context.** Rename it to `SidePanelSlot` / `useSidePanelSlot` and update `BrowserTurnCard`.
  - **The view.** `ArtifactPanelView` renders `<HtmlArtifactViewer {...artifact} expanded onClose={onClose} />` under `Suspense` with `PreviewLoading`, keyed by `assetId`.
  - **The panel.** `ChatSidePanel` renders it with the browser's sizes, `wide` and `hideHeader` in the `Drawer`. Its `onClose` is `open({kind:'list'})` for `from: 'list'` and `close()` otherwise.
  - **The callers.** `InlineHtmlArtifact` and the `ArtifactsPanel` HTML rows call `openArtifact`.
  - **The removal.** Remove `ArtifactWorkspace` from `AppShell` and delete its files.

- [ ] **Step 4: Run the tests and typecheck**

Run: the vitest command of Step 2, then `npm run typecheck` and `npx oxlint --type-aware --max-warnings=0` on the touched files.
Expected: PASS, with no output from oxlint.

- [ ] **Step 5: Build and commit**

`npm run build`, then commit the touched `web/src` files, the deleted ones and `internal/webui/dist`: "Open an HTML artifact in the side panel, not over the chat".

- [ ] **Step 6: VM E2E and stop**
  - Deploy with `scripts/lab_vm_deploy.sh aura` and restore the overlay line.
  - Ask the agent: "[aura-misura] Costruisci una piccola dashboard HTML con tre KPI di vendite inventati e mandamela".
  - Expected:
    - the expand button on the chat card opens the artifact in the panel;
    - the chat stays writable beside it;
    - the list's HTML row opens it too, and its close goes back to the list;
    - at 390px it opens in the full-width drawer.
  - Also record `pnpm --version` from the box's build output, which should be 12.29.0, and whether `init-artifact.sh` and `bundle-artifact.sh` succeeded.
  - Write Task 1 in the verification file, then stop for the operator.

### Task 2: Versions are recorded and the list shows one row per artifact

**Files:**
- Modify: `internal/agent/tools/send_file_ingest.go`, `internal/agent/tools/send_file.go`, `internal/agent/tools/send_file_sandbox.go`, `internal/agent/tools/image_generate.go`, `cmd/aura/send_file_asset_adapter.go`, `internal/assets/types.go`, `internal/assets/ingest_agent.go`, `internal/skills/embed/web-artifacts-builder/SKILL.md`, `web/src/chat/attachments/types.ts`, `web/src/chat/artifacts/ArtifactsPanel.tsx`, `web/src/chat/artifacts/ArtifactRow.tsx`
- Create: `web/src/chat/artifacts/artifactVersions.ts`
- Test: `internal/agent/tools/send_file_ingest_test.go`, `cmd/aura/send_file_asset_adapter_test.go`, `internal/assets/ingest_agent_test.go`, a new `web/src/chat/artifacts/artifactVersions.test.ts`, `web/src/chat/artifacts/ArtifactsPanel.test.tsx`

**Interfaces:**
- Consumes: Task 1's `openArtifact`.
- Produces:
  - `tools.AgentDelivery` and `IngestAgentDelivery(ctx context.Context, d AgentDelivery) (string, error)`;
  - `assets.AgentIngestRequest.BoxPath string`;
  - `interface ArtifactVersion { readonly asset: Asset; readonly assetIds: readonly string[] }` (the first asset of a run of equal hashes, and every asset id in that run);
  - `interface ArtifactGroup { readonly key: string; readonly versions: readonly ArtifactVersion[] }`;
  - `groupArtifactVersions(assets: readonly Asset[]): ArtifactGroup[]` (newest group first);
  - `versionOf(groups: readonly ArtifactGroup[], assetId: string): { group: ArtifactGroup; index: number } | null`.

- [ ] **Step 1: Write the failing Go tests**
  - `TestIngestAgentFileRecordsTheCleanBoxPath` (`internal/assets`): `BoxPath: "/workspace/a//b/./bundle.html"` gives `asset.Metadata["box_path"] == "/workspace/a/b/bundle.html"`. An empty `BoxPath` leaves `Metadata` without the key.
  - `TestSendFileHandsTheBoxPathToTheDeliverer` (`internal/agent/tools`): a `send_file` of `/workspace/artifacts/kpi/bundle.html` through the box reaches `fakeDeliverer` with `BoxPath` equal to that path and `HostPath` the staged copy.
  - The adapter test (`cmd/aura`) passes `BoxPath` through to `AgentIngestRequest`.
  - The existing fakes (`fakeDeliverer`, `noAssetIDDeliverer`) and the adapter test move to the struct signature.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test -race -count=1 -run 'TestIngestAgentFileRecordsTheCleanBoxPath|TestSendFileHandsTheBoxPathToTheDeliverer|TestSendFileAssetAdapter' ./internal/assets/ ./internal/agent/tools/ ./cmd/aura/`
Expected: FAIL to compile on the new struct.

- [ ] **Step 3: Implement the Go side**
  - Add the struct and the new signature.
  - `ingestForDelivery(ctx, deliverer, boxPath, hostPath, filename string, size int64)`.
  - `emitDelivery(ctx, boxPath, hostPath, caption string)`. `deliverFromBox` passes its `boxPath`, and `image_generate` passes `""`.
  - The adapter maps the struct to `AgentIngestRequest` with `BoxPath`.
  - `IngestAgentFile` sets `metadata: {"box_path": path.Clean(req.BoxPath)}` when `BoxPath != ""`.
  - Update the doc comments of the seam that name the old parameters.

- [ ] **Step 4: Write the failing web tests**

`artifactVersions.test.ts`:
- `groups agent assets by box path, oldest version first`;
- `collapses consecutive equal content hashes` (three deliveries with hashes A, A, B give two versions, the first with `assetIds` of both A assets);
- `keeps a non-consecutive repeat as its own version` (A, B, A gives three);
- `an asset without a box path is a group of its own`;
- `drops deleted and canceled assets before grouping`;
- `orders groups by their newest version, newest first`;
- `versionOf finds a collapsed asset id`.

`ArtifactsPanel.test.tsx`: `shows one row per artifact with its version count` (two deliveries of one box path show one row labelled `v2`).

- [ ] **Step 5: Implement the web side**
  - `Asset` gains `content_hash?: string` and `metadata?: Readonly<Record<string, unknown>>`.
  - `groupArtifactVersions` filters as `selectAgentArtifacts` does and reads `metadata.box_path` only when it is a non-empty string.
  - `ArtifactsPanel` renders one `ArtifactRow` per group, showing the newest version. `ArtifactRow` gains an optional `versionCount` and shows `v{n}` when it is above 1. Its accessible name says "version n of n" in both languages.
  - Download-all keeps every delivered file, as today.

- [ ] **Step 6: The skill line**

In `web-artifacts-builder/SKILL.md`, Step 5 gains one sentence: "Rebuild in the same project folder and `send_file` the same `bundle.html` path: Aura then shows the new delivery as the next version of the same artifact."

- [ ] **Step 7: Run every touched test and typecheck**

Run the Go command of Step 2, `npx vitest run src/chat/artifacts/artifactVersions.test.ts src/chat/artifacts/ArtifactsPanel.test.tsx`, and `npm run typecheck`.
Expected: PASS.

- [ ] **Step 8: Build and commit**

Commit the Go files first: "Record the box path a send_file delivery came from". Then `npm run build`, and commit the web files with `internal/webui/dist`: "Show an artifact's deliveries as one row with its version".

- [ ] **Step 9: VM E2E and stop**
  - Deploy and restore the overlay line.
  - In the Task 1 conversation, ask: "[aura-misura] Nella stessa dashboard aggiungi un grafico a barre delle vendite mensili e rimandamela".
  - Expected:
    - the list shows one row for the dashboard, labelled `v2`;
    - `GET /api/assets?thread_id=` shows both rows with the same `metadata.box_path`.
  - Record the box path the agent used. If it built in a new folder, the skill line did not hold: write that down, do not paper over it.
  - Stop for the operator.

### Task 3: The stepper in the panel

**Files:**
- Modify: `web/src/chat/artifacts/ArtifactPanelView.tsx`, `web/src/chat/artifacts/HtmlArtifactViewer.tsx` (a slot for header content), i18n resources
- Test: a new `web/src/chat/artifacts/ArtifactPanelView.test.tsx`

**Interfaces:**
- Consumes: `groupArtifactVersions`, `versionOf`, `useThreadArtifacts`'s query key `['assets', threadId]`, and the slot's `openArtifact`.
- Produces: `HtmlArtifactViewer` gains `headerExtra?: ReactNode`, rendered after the file name when `expanded`.

- [ ] **Step 1: Write the failing tests** (`ArtifactPanelView.test.tsx`, with a seeded QueryClient)
  - `shows the version stepper for a grouped artifact` (the text "v2 di 3" / "v2 of 3"; previous and next buttons labelled in both languages);
  - `opens the version the card delivered` (opened with the v1 asset id, it shows v1 of 2);
  - `steps to the next version` (next calls `openArtifact` with the v3 asset and the same `from`);
  - `disables previous on v1 and next on the newest`;
  - `follows a new version only from the newest` (the cache gains v3 while v2, the newest, is shown: `openArtifact` is called with v3. While v1 is shown, it is not called);
  - `hides the stepper for a single version`.

- [ ] **Step 2: Run them to verify they fail**

Run: `npx vitest run src/chat/artifacts/ArtifactPanelView.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement**
  - `ArtifactPanelView` reads the thread's assets with `useThreadArtifacts(threadId)`. `threadId` comes from the slot's `conversationId`, which `ChatSidePanel` passes down.
  - It finds the group with `versionOf` and renders the stepper through `headerExtra`.
  - **Following a new version.** Keep the id of the group's newest version in a ref. When the newest changes, and the shown asset was the previous newest, call `openArtifact` with the new newest. In plan 3 this rule gains the unsent-pins exception.

- [ ] **Step 4: Run the tests, typecheck, build, commit**

Run the vitest command of Step 2 and `npm run typecheck`. Then `npm run build` and commit with `internal/webui/dist`: "Step between an artifact's versions in the panel".

- [ ] **Step 5: VM E2E, verification file, stop**
  - Deploy and restore the overlay line.
  - Expected:
    - in the Task 2 conversation, the panel shows "v2 di 2" and steps back to v1, which renders the dashboard without the chart;
    - the first chat card opens v1, and the second opens v2;
    - ask for one more change while the panel shows v2: the panel moves to v3 by itself.
  - Complete the verification file with what was and was not shown, then stop for the operator.
  - The plan's push follows the operator's go.
