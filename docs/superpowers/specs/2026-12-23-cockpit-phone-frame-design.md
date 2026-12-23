# The cockpit's frame on a phone — design

Date: 2026-12-23. Status: approved by the operator on 2026-12-23. Builder check done (sonnet, 2026-12-23): four questions and four
wrong or missing points, all settled below as my calls, marked "builder check".

The operator chose among three mock-ups on 2026-12-23
(`https://claude.ai/artifact/Tn2PvnX7TvNfxu5YfjBFuG`, private to the operator): first **B, "Titolo sottile"**,
then, the same day and with the phone in hand, **C: no bar at the bottom**. This text is C. It replaces Goal 7 and
the dock of `2026-12-21-cockpit-shell-muse-layout-design.md`. The rest of that spec stands: the desktop layout,
one presence at a time, no violet, no second shell in the tree.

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

1. **One thin bar on top**, 52 px, on every page.
   - Left: the button that opens the drawer, the same on every page.
   - Middle: the title. In chat, the conversation's; elsewhere, the page's.
   - Right: the page's own actions, then Aura's avatar, which opens her panel. It carries the count of what waits
     for the person, and says "working" on every page: the state the chat publishes today only while it is open
     moves up to the shell (builder check).
   - A page's tabs or sections (CRM, Governance, Impostazioni, Grafo) stay as its second row: this spec merges
     titles, it does not redesign pages (builder check). Documenti's own list opens from its second row.
   - Posta has the bar too, over Gofer's own header: without it nothing there opens the drawer.
2. **No bar at the bottom.** Every page is reached from the drawer, in two taps.
3. **What waits is in Aura's panel,** one tap from any page. It is today's Approvazioni content, first in the
   panel. A row opens its conversation at the card: the decision is still taken there, where all of its content
   shows. Mail follow-ups are the exception: their row keeps its three buttons (prepare the reminder, no longer
   needed, in 3 days), because none of the three sends anything and some have no conversation to open (builder
   check).
4. **Aura's panel is a sheet from the bottom:** what waits, the activity, then cost and context.
5. **The drawer holds everything else.** From the top: Chat, Posta, Bacheca, Documenti, CRM, Studio and Grafo in
   two columns; the conversations, with all the room left; a last row near the thumb with Altro, search and
   "Nuova chat". Archive and multiple selection move behind one button.
6. **Altro is a sheet from the bottom:** Governance (admins only) and Impostazioni, then theme, language, system
   status, the update, and sign-out with its question. When an update waits, Altro and the drawer's button carry
   a dot.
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

**Acceptance on the operator's phone:** at 360×726 the thread is at least 570 px high, and at least 300 with
the keyboard open. The mock-up gives about 610 and 355 on paper. On its side (726×328) the
thread is at least 190 px: today it is 68. In the drawer the conversations get at least
350 px. Nothing is cut at 320 px of width.

## Non-goals

- Nothing changes from the phone breakpoint up. The rail and the quiet list are the older spec's Plan 2.
- No redesign of the pages' content, of the message bubbles, or of the approval cards.
- No Feed, Idee or Obiettivi. No new endpoint: every list here is already served.
- Cost and context leave the chat. They are shown in Aura's panel.

## Anti-goals

- **A second list of what waits.** The panel has the only one.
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
| Nine tabs at the bottom | gone (removed with `2026-12-23-phone-fixes.md`) |
| The nine pages in the drawer | seven there, Governance and Impostazioni in Altro |
| Composer: attachments, skills, effort | "+" |
| Composer: Steer and Stop | the two buttons after the field |
| Panel: Approvazioni tab | the first part of the panel, without tabs |
| Bacheca, CRM, Documenti: their own "≡" and title | the bar |

## Approaches

**The frame** (chosen by the operator from the mock-ups):
- **A. The avatar in the centre**, closest to Muse. It takes 96 px from the chat.
- **B. A thin title and five places at the bottom.** Chosen first, and replaced the same day.
- **C. A thin title and nothing at the bottom (chosen).** The most room. Every change of page takes two taps. The
  operator chose it on 2026-12-23, after seeing the nine tabs and their scroll bar on the phone: the drawer
  already holds the same pages.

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
  navigation in a drawer, with no dock. Taken: both. It is mock-up C.
- **Muse** (Android app 21.0.0.21, seen on the operator's phone; pictures kept out of git). Taken: the one-row
  composer, sheets for details, search and new chat near the thumb.
  Left: the dock, the avatar over the text, icons with no names, and the "+" menu, where Back leaves the app.
- **The mock-up the operator made with Muse.** Taken: the count, "Altro" with the rest. Left: its five
  places, and its composer, taller than today's.

## Threat before defence

No new gate, read or write. The panel shows the caller's own approvals, from the endpoints the panel uses
today. Governance stays hidden from members and refused by the server.

## Calls I made (the operator can overturn each)

- Posta gets the thin bar, so it has two rows on top: its own and Aura's.
- The count sits on the avatar, not on the drawer's button.
- The conversation's actions open from its title.
- The panel loses its tabs on a phone, not on a desktop.
- Cost and context stay visible, in the panel.

## Plan outline

It starts after `2026-12-23-phone-fixes.md` is closed: Back, swipe, page history and the keyboard rule are
its ground. Each task ends on the operator's phone.

1. **The thin bar** on every page, with the count, the conversation's sheet and Altro.
2. **Aura's panel as a sheet**, with what waits first.
3. **The drawer:** pages, conversations, the row near the thumb.
4. **The one-row composer**, and the acceptance run.

## Not proven here

The heights are computed from the mock-up. No iPhone was measured. Between the phone's breakpoint and 64rem,
a tablet keeps today's frame.
