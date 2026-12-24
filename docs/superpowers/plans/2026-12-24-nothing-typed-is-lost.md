# Nothing typed is lost — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** what a person typed and did not send is still there after a page, a conversation, a notification or a reload, and the phone frame's small faults are gone.

**Architecture:** one small store over `localStorage` holds unsent text by key. The composer and the pins read and write it; the shell gives the composer its key through a context, so `ExternalStoreChat` does not change. The open conversation outlives an address that names none.

**Tech Stack:** React 19 with the React Compiler, React Router, assistant-ui 0.15, Tailwind 4, vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-24-nothing-typed-is-lost-design.md`

## Global Constraints

- Web only: no server change, no new dependency. `web/src/settings/`, `governance/`, `graph/` and `chat/voice/` belong to live sessions and are not edited.
- Files stay at 600 lines or fewer. EN and IT copy. No text size outside `readabilityTokens`.
- The desktop's calm-prism pictures do not change.
- Tests: vitest on the touched files, from `D:\…\web`; then typecheck, lint, deadcode, build.
- `internal/webui/dist` is rebuilt once, after the rebase onto the settings' part 2a, and pushed with it.
- Model of the whole-branch review: `opus`.

## Review Focus

1. **The first message of a new chat:** its text is not found again in the new conversation, and what is typed while the conversation is being created is not lost. Task 1.
2. **A prepared text** (a reminder, a card's "discuss") arriving in a conversation with a kept text: both are there. Task 1.
3. **A remembered conversation deleted here:** the next cold mail address opens on a new chat. Task 1.
4. **Pins of a version that is no longer the newest** come back with their markers and the offer of the newest. Task 2.
5. **A file being saved when the person leaves:** the question goes away if the save ends, and the person stays. Task 2.

## Decisions taken while writing this plan

- **Pins no longer hold a close.** The hold existed because closing lost them.
- **The question for a file is its own small component,** not `useUnsavedGuard`: that one lets a change of address alone pass, which here is the very case.
- **`chat/ExternalStoreChat.tsx` changes by four lines,** agreed with the session that owns it, to give back a text that started no run.
- **44 px through the theme:** `--spacing-11` is `2.75rem`, and `max(2.75rem, 44px)` on a coarse pointer. One rule instead of 25 classes.

### Task 1: The composer's text and the open conversation

**Files:** create `web/src/chat/unsentText.ts`, `web/src/chat/DraftKeeper.tsx`, `web/src/shell/openConversation.ts`; modify `web/src/chat/Composer.tsx`, `web/src/AppShell.tsx`, `web/src/shell/useRoutedSurface.ts`, `web/src/shell/useLogoutSession.ts`, `web/src/admin/useAdmin.ts`; tests beside each.

**Produces:** `readUnsent(key): string`, `writeUnsent(key, text)` (empty removes), `forgetUnsent()`, `ComposerDraftKeyContext`.

- [ ] Failing tests: the text is there after a remount, after a change of key and back, and not under the other key; sent text does not come back; the text typed during the first send follows from the new chat to its conversation; a prepared text goes ahead of a kept one; sign-out removes every key.
- [ ] Failing shell tests: `/c/one` → Documenti → Chat is `/c/one`, also through Studio; a cold `/mail/x` with a remembered conversation settles on `/c/<it>`; deleting it here forgets it.
- [ ] Implement, run, commit.

### Task 2: Pins and edited files

**Files:** create `web/src/chat/artifacts/UnsavedEditsQuestion.tsx`; replace `web/src/shell/usePinKeeper.ts` with `usePinsInSight.ts`; modify `usePins.ts`, `ArtifactPanelView.tsx`, `ChatSidePanel.tsx`, `useSidePanel.ts`, `sidePanelContext.ts`, `PreviewModal.tsx`, `useHeldClose.ts`, `resources.display_artifacts.ts`; tests beside each.

- [ ] Failing tests: pins are there after another artifact, another version and a remount; a close with pins closes at the first press; sent pins do not come back.
- [ ] Failing test: with unsaved edits, Back and a change of conversation ask "Chiudere senza salvare?"; "Resta" stays, "Esci senza salvare" goes, and with nothing unsaved nobody asks.
- [ ] Implement, delete the pins' hold and its copy, run, commit.

### Task 3: The panel, the artifact's bar and the touch targets

**Files:** modify `activity/ActivityParts.tsx`, `activity/ApprovalsTab.tsx`, `chat/artifacts/HtmlArtifactViewer.tsx`, `chat/artifacts/ArtifactPanelView.tsx`, a rule in `styles/`; tests beside each; `web/e2e/phone-panel.spec.ts`.

- [ ] Failing tests: yesterday's decisions are in a closed `<details>` whose summary has the heading and the count; today's are open; on a phone the artifact's buttons have names and no visible text.
- [ ] Failing E2E: on `mobile-chrome` a `min-h-11` control measures at least 44 px.
- [ ] Implement, run, commit.

### Task 4: One heading, and the header at 1280 px

**Files:** modify the `documents/` pages with an `<h1>`, `studio/StudioStage.tsx`, `shell/ShellHeader.tsx`, `styles/responsive-containers.css`; `web/e2e/phone-frame.spec.ts` and one desktop case.

- [ ] Failing tests: on a phone every Documenti page and Studio have exactly one `h1`; at 1280 px no header control overlaps the pages' names.
- [ ] Implement, run, commit.

### Task 5: Live, review, landing

- [ ] Whole-branch review (`opus`), fixes.
- [ ] The spec's acceptance on the lab VM with Claude in Chrome, and on the phone when connected; `docs/superpowers/verification/2026-12-24-nothing-typed-is-lost.md`.
- [ ] Rebase after settings 2a, rebuild `dist`, remove from the roadmap what the run proved, delete this plan, push, CI green.
