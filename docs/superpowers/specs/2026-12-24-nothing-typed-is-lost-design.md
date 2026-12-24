# Nothing typed is lost, and the phone frame's small faults

Date: 2026-12-24. Asked by the operator the same day: "correggi il testo non inviato che si perde con
l'avviso e le altre". It closes what the plans cockpit-phone-frame and mail-notification-inside-aura left.

## What is wrong today (read in the code, `b51040fca`)

- **The composer keeps its text only while the chat is on screen.** `AppShell` renders
  `ExternalStoreChat` on the chat alone, so opening any other page drops what was typed. A mail
  notification tapped with Posta never opened loads Aura again, which drops it too. Changing conversation
  does the opposite: the text follows into the other one, where it does not belong.
- **Documenti has addresses of its own.** Its address names no conversation, so the open one is forgotten,
  and Chat comes back as a new chat. A mail address opened cold forgets it in the same way.
- **Unsent pins live in one slot of memory** (`usePinKeeper`). Another artifact, version or conversation
  empties it. Only a close or a step asks first.
- **An open office file or drawing with unsaved edits** (`CraftFrame` under `PreviewModal`) asks on its own
  close and on a reload. Back, and a tapped notification, take it away with the page, unasked.
- **Small faults of the frame:** the decisions of two days all open in the panel; an open artifact's name
  two letters wide on a phone; `min-h-11` at 42.6 px; two main headings on Documenti and Studio; and at
  1280 px the status over "Impostazioni". The header's template has four tracks, but the menu button of
  the first is not displayed from `lg` up: the pages take an `auto` track, and the status shrinks.

## What Aura does

1. **Every conversation keeps its unsent text,** in this browser, until it is sent or deleted by hand. A
   new chat keeps its own. The text comes back after another page, another conversation, a reload, or an app
   the phone closed. "Nuova chat" takes the new chat's text along. A send that starts no run (no signal,
   Aura restarting, a refusal) gives the text back to the composer.
2. **Aura returns to the open conversation** from Documenti, and from a mail address opened cold.
3. **Unsent pins stay with their version** until sent or removed, in this browser. Closing, stepping and
   changing conversation no longer ask, because nothing is lost.
4. **Back, or a tapped notification, asks before leaving a file with unsaved edits:** "Chiudere senza
   salvare?". The preview's own close keeps its notice.
5. **The panel folds yesterday's decisions** under their heading and count. Today's stay open.
6. **On a phone** an artifact's buttons are icons, with their names for a screen reader, and its name takes
   the room. `11` in the spacing scale is 44 real pixels on a touch screen, everywhere at once.
7. **One main heading per page:** on a phone the bar's, and the page's own title is a second-level one.
8. **At 1280 px** the pages take the room that is left and scroll inside it; the status covers nothing.
   A page's scroll bar has its place kept, so cards do not move.

## Where the text is kept

`localStorage`, one key per conversation, `aura.unsent.<conversation>`. A new chat's key carries the
identity, `aura.unsent.new.<identity>`, so the next person on the same browser does not find it.
Conversation and artifact ids are random and belong to one identity. Signing out removes every key: Aura
already drops then what was read. A session that merely ends keeps them, because the same person signs in
again a moment later.

## LibreChat / Hermes

- **LibreChat** (`b3701195`, `client/src/hooks/Input/useAutoSave.ts`, `client/src/utils/drafts.ts`): one
  `localStorage` key per conversation and one for the new chat, swapped when the conversation changes.
  Taken. Not taken: files, and the ownership of a draft between tabs, about 1,700 lines.
- **Hermes** (`8b57a81693`, `apps/desktop/src/app/chat/composer/hooks/use-composer-draft.ts`): a stash per
  session in `localStorage`, and attachments dropped after a restart with a notice. Same idea.
- **assistant-ui 0.15.44**: no composer persistence. Its persistence exports belong to interactables.

## Muse

Looked at on 2026-12-24 in the operator's Chrome. The text stays with its conversation when another is
opened, and is there again on return. A reload loses it. The panel's days are groups with a chevron.
Aura takes both, and keeps the text through a reload as well: on a phone a notification is a reload.

## What this does not do

- **A file attached and not sent** is still lost with the page: it is an upload, not text.
- **Two tabs on one conversation** share one text: the last to type wins.
- **A message left or stopped while it is on its way** counts as sent. After a network failure the opposite can
  happen, rarely: the server had it, the reading of the history failed too, and the text comes back.
- **A reload while a message with no signal is still being retried** (about 15 seconds) loses it.
- **Hands-free voice** still replaces what was typed, and so does a starter of an empty chat.
- **A steer refused, or a dictation that ends, after another conversation was opened** lands in that one.
- **A conversation deleted on another device** and open last here is what a cold mail address returns to:
  it says that it cannot be loaded.
- **The pins of a deleted conversation** stay in the browser, unseen, until the sign-out.
- **A pin's page state:** the pins come back, what the person did inside the artifact does not.
- No server change, no new dependency.

## Acceptance

On the lab VM, desktop and a phone-sized window, and the Android phone when it is connected:

- text typed in a chat is there after Impostazioni, after another conversation, after a reload, and after a
  cold `/mail/...` address; it is not in the other conversation; once sent it does not come back;
- Documenti, then Chat, shows the conversation that was open;
- pins survive a change of conversation; an edited file asks before Back leaves it;
- yesterday's decisions are folded; the artifact's name is readable; touch targets measure 44 px; one `h1`
  per page;
- at 1280 px the last page name is not covered, and a page's cards do not move with its scroll bar.
