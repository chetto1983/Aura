# The cockpit's frame on a phone — design

Date: 2026-12-23. Status: approved by the operator on 2026-12-23. Builder check done (sonnet, 2026-12-23): four questions and four
wrong or missing points, all settled below as my calls, marked "builder check".

The operator chose mock-up **B, "Titolo sottile"**, among three on 2026-12-23
(`https://claude.ai/artifact/Tn2PvnX7TvNfxu5YfjBFuG`, private to the operator). This spec replaces Goal 7
and the dock's four destinations of `2026-12-21-cockpit-shell-muse-layout-design.md`. The rest of that
spec stands: the desktop layout, one presence at a time, no violet, no second shell in the tree.

## Why

The operator uses Aura installed on an Android phone. Measured there on 2026-12-23 (360×726 px page, 471
with the keyboard open):
- the chat gets 345 px, and 90 with the keyboard open;
- nine tabs need 396 px, so Impostazioni is off the screen;
- the conversation list gets 179 px of the drawer, because the nine pages are repeated above it;
- most pages carry two header rows, Aura's and their own;
- sign-out, updates and status sit in the header, while theme and language are out of reach.

The pages themselves hold up: none is wider than the screen.

## Goals

1. **One thin bar on top**, 52 px, the only header of every page.
   - Left: the button that opens the page's own list. In chat it is the conversations.
   - Middle: the title. In chat, the conversation's; elsewhere, the page's.
   - Right: the page's own actions, then Aura's avatar, which opens her panel. It says "working" on every page,
     so the state the chat publishes today only while it is open moves up to the shell (builder check).
   - A page with no list has no left button. A page's tabs or sections (CRM, Governance, Impostazioni, Grafo)
     stay as its second row: this spec merges titles, it does not redesign pages (builder check).
   - Posta shows Gofer's header alone, without Aura's bar (builder check).
2. **A dock with five named places:** Chat, Posta, Decidere, Documenti, Altro.
   - Decidere carries the count of what waits for the person, on every page.
   - The dock goes away while a field has focus and the keyboard is open.
3. **Decidere is a page.** It lists what waits, from every conversation, then the active grants with
   Revoca, then what was already decided. It is today's Approvazioni tab with room to breathe. A row opens
   its conversation at the card: the decision is still taken there, where all of its content shows.
   Mail follow-ups are the exception: their row keeps its three buttons (prepare the reminder, no longer needed, in 3 days), because none of
   the three sends anything and some have no conversation to open (builder check).
4. **Altro is a sheet from the bottom.** It holds Bacheca, CRM, Studio, Grafo, Governance (admins only) and
   Impostazioni; then theme, language, system status, the update, and sign-out with its question. When an
   update waits, Altro carries a dot.
5. **Aura's panel is a sheet from the bottom.** On a phone it shows the activity. One line, "N decisioni ti
   aspettano", leads to Decidere, so nothing is listed in two places.
6. **The conversations get the whole drawer.** Search and "Nuova chat" sit at the bottom, near the thumb.
   Archive and multiple selection move behind one button.
7. **The composer is one row** of 48 px that grows with the text. "+" opens attachments, skills and effort.
   After the field there are at most two buttons (builder check):
   - Aura idle: the microphone; Send joins it when there is text or an attachment.
   - Aura working: Stop; the button that steers the current turn joins it when there is text. Dictation waits until she is done.
8. **Every overlay closes the same ways:** a swipe or a drag on its handle, a tap outside, Back, Escape.
   Focus returns to where it was.
9. **One phone breakpoint, 48rem,** for CSS and JS, from one table. Today the phone layout starts at 44rem in
   the container rules and at 48rem in the tab bar's `md:` class, and in between there would be no way to change
   page. A phone turned sideways (about 750 px) counts as a phone (builder check). From 48rem up, today's
   frame stays until the older spec's Plan 2.

**Acceptance on the operator's phone:** at 360×726 the thread is at least 520 px high, and at least 300 with
the keyboard open. The mock-up gives about 550 and 355 on paper. No dock item is cut at 320 px of width.

## Non-goals

- Nothing changes from the phone breakpoint up. The rail and the quiet list are the older spec's Plan 2.
- No redesign of the pages' content, of the message bubbles, or of the approval cards.
- No Feed, Idee or Obiettivi. No new endpoint: every list here is already served.
- Cost and context leave the chat. They are shown in Aura's panel.

## Anti-goals

- **A second list of what waits.** Decidere is the only one on a phone.
- **Deciding from a row.** A row without the whole mail must not have an "Invia".
- **A control that disappears without a new home.** The table below is the inventory.
- **A sheet over a sheet.** From Altro or the panel, the next place replaces it. Only a question may open
  over another layer.

## What moves where

| Today, on a phone | After |
|---|---|
| Header: drawer button, brand | the bar's left button; the brand goes |
| Header: update, status, sign-out | Altro |
| Chat controls: avatar | the bar, right |
| Chat controls: voice, share, artifacts | a sheet opened from the conversation's title, which shows a small arrow |
| Chat controls: active workers | the same sheet; the arrow by the title carries a dot while one works |
| Cost and context line | Aura's panel |
| Nine tabs | the dock and Altro |
| The nine pages in the drawer | gone |
| Composer: attachments, skills, effort | "+" |
| Composer: Steer and Stop | the two buttons after the field |
| Panel: Approvazioni tab | the Decidere page |
| Bacheca, CRM, Documenti: their own "≡" and title | the bar |

## Approaches

**The frame** (chosen by the operator from the mock-ups):
- **A. The avatar in the centre**, closest to Muse. It takes 96 px from the chat.
- **B. A thin title (chosen).** It says which conversation is open, and decisions are one tap away.
- **C. No dock.** The most room, but every change of page takes two taps.

**The order of work** (my call, the operator can overturn it):
- **The phone before the desktop rail (proposed).** It is what the operator uses and asked for, and none of
  it waits for the rail. Goal 9 comes with it, instead of with the older spec's Plan 2.
- The older order, rail first, would leave the phone as it is for one more plan.

**The sheet:**
- **Measure first (proposed).** shadcn's `drawer` and `sheet`, against Aura's own `Drawer`, on the phone:
  drag, Back, focus, the keyboard. The tree already has several hand-made sheets (`governance/BoardLayout.tsx`,
  `graph/GraphExplorer.tsx`): they move to the chosen one or stay out of the count with a reason.
- A new sheet of our own, only if neither fits.

## Prior art

- **LibreChat** (`b3701195`): `client/src/hooks/Nav/useDrawerSwipe.ts` moves the drawer with the finger: 10 px
  to start, then closed past 35% of its width or with a quick flick. Taken as the numbers to start from.
- **Hermes** (`8b57a81693`): below its `lg` breakpoint `web/src/App.tsx` shows a fixed 56 px bar and the whole
  navigation in a drawer, with no dock. It is mock-up C, which the operator did not choose. Taken: one bar only.
- **Muse** (Android app 21.0.0.21, seen on the operator's phone; pictures kept out of git). Taken: the one-row
  composer, the dock that leaves with the keyboard, sheets for details, search and new chat near the thumb.
  Left: the avatar over the text, icons with no names, and the "+" menu, where Back leaves the app.
- **The mock-up the operator made with Muse.** Taken: five places, the count, "Altro" with the rest. Left: its
  composer, taller than today's.

## Threat before defence

No new gate, read or write. Decidere shows the caller's own approvals, from the endpoints the panel uses
today. Governance stays hidden from members and refused by the server.

## Calls I made (the operator can overturn each)

- Bacheca is in Altro and Documenti in the dock, as in the mock-up.
- The conversation's actions open from its title.
- The panel loses its Approvazioni tab on a phone, not on a desktop.
- Cost and context stay visible, in the panel.

## Plan outline

It starts after `2026-12-23-phone-fixes.md` is closed: Back, swipe, page history and the keyboard rule are
its ground. Each task ends on the operator's phone.

1. **The dock and Altro**, on the measured sheet. The nine tabs and the drawer's page grid go.
2. **The Decidere page**, and the panel as a sheet with the activity.
3. **The thin bar** on every page, with the conversation's sheet.
4. **The conversations drawer.**
5. **The one-row composer**, and the acceptance run.

## Not proven here

The heights are computed from the mock-up. No iPhone was measured. Between the phone's breakpoint and 64rem,
a tablet keeps today's frame.
