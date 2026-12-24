# Changing a page by pointing at it, implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.
> Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person points at a part of a page Aura made, writes what to change beside it, and sends it.

**Architecture:** the picker inside the page says where the open mark is; the cockpit draws the box over the frame.
`usePins` keeps the marks, the page's note and which mark is open. The composer registers how to send, the panel's slot
uses it, and the user's bubble reads the packed text back.

**Tech Stack:** React 19, assistant-ui, Tailwind 4, vitest, Playwright; one embedded script in Go.

**Spec:** `docs/superpowers/specs/2026-12-24-change-a-page-design.md`

## Global Constraints

- Strings in English and Italian. No file over 600 lines. No new dependency.
- `packPins` gives the same text as today for the same marks.
- Notes never enter the frame. Targets of 44 px on a phone.
- `localStorage` keys `aura.unsent.pins.<assetId>` keep reading what the version before wrote.

## Review Focus

- A mark opened, left empty, another opened: no empty mark, no wrong number.
- A forged `at` or `open` from the page: no crash, no box outside the frame.
- Sent during a run, while an approval waits, with no signal: the notes go once, or stay.
- A text of the agent's or a person's that looks like a packed one, or half of one.
- A new version landing while a box is open.

## Decisions taken while writing this plan

- The number of a mark is the highest plus one, so an emptied mark leaves no hole. The stored `next` is ignored.
- The rows stay, one line each and only for closed marks: a mark on the page cannot be reached with a keyboard.
- When the chat cannot take a message the notes stay in the panel. The composer never receives the packed text.

## File structure

- `web/src/chat/artifacts/pins/`: `usePins.ts`, `pinProtocol.ts`, `packPins.ts`; new `targetName.ts`, `placeCard.ts`,
  `ChangeField.tsx`, `ChangeCard.tsx`, `ChangeBar.tsx`, `readPageChanges.ts`, `PageChangesMessage.tsx`; `PinList.tsx` goes.
- `web/src/chat/artifacts/ArtifactPanelView.tsx`, `HtmlArtifactViewer.tsx` (an `overlay` over the frame).
- `web/src/chat/composer/chatSender.ts` (new), `Composer.tsx`, `web/src/shell/sidePanelContext.ts`, `useSidePanel.ts`.
- `web/src/chat/ExternalStoreChat_messages.tsx`, `web/src/i18n/resources.display_artifacts.ts`.
- `internal/agui/artifact_picker.js`.

### Task 1: The box beside the part

- [ ] Failing tests: the picker posts `at` for the active mark, again at a scroll, and `open` for a click on a mark; its
  Escape posts `end` and stays on. `usePins`: opening another drops an empty mark, keeps a written one; numbers; the
  page's note is kept and read back; a forged `at` with a number that is no mark is dropped. `placeCard`: below the part,
  above when there is no room, inside the frame always.
- [ ] Implement, with `ChangeField`, `ChangeCard`, `ChangeBar` and the words; remove `PinList`.
- [ ] `ArtifactPanelView.test.tsx`: pointing opens a named box with focus; Escape closes the box, then ends; rows.

### Task 2: Send, and a message people can read

- [ ] Failing tests: `packPins` with a page note, and the old cases unchanged; `readPageChanges(packPins(x))` gives x's
  parts and notes; anything else gives null. `chatSender`: append, steer, refused while an approval waits.
- [ ] Implement in `Composer.tsx`, the slot, the panel and the user's bubble.
- [ ] Playwright, desktop and phone: point, write, send; the message is readable; the composer's text stays.

### Task 3: Live, review, landing

- [ ] `opus` reviews the branch; fixes.
- [ ] The spec's acceptance on the lab VM and the phone; ask Muse how it changes a page;
  `docs/superpowers/verification/2026-12-24-change-a-page.md`.
- [ ] Rebuild `dist`, prd.md, the roadmap's row and this file go, push, CI green.
