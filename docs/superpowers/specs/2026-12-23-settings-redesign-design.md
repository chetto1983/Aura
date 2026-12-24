# The settings, redesigned — design

Date: 2026-12-23. Status: approved by the operator on 2026-12-23, on the clickable drawing ("il disegno va bene, scrivi
il progetto", then "close E2E approved design"). Builder check done (sonnet, 2026-12-23): nine questions and eight
wrong or missing points, all settled below as my calls, marked "builder check".
Part 1, "Per te", is built since 2026-12-24 ([what was checked](../verification/2026-12-23-settings-redesign.md));
what is left is in the [roadmap](../ROADMAP.md).

## Why

The operator turned the phone's notifications on and could not find the switch again: "non va bene, è in fondo
al profilo e nessuno lo vede", then "ridisegna completamente le impostazioni". Seen the same day on their phone
and in the cockpit:
- the notifications sit under the profile's form of 17 fields, four swipes down;
- on a phone the sections are a strip that scrolls sideways and shows two or three of ten;
- topics are mixed: the spend and the standing approvals are in "Identità e permessi", a monthly limit is among
  the models, the mail alerts are in Posta and "Non disturbare" in the profile;
- the words are a technician's: Runtime, Instradamento, Sidecar, an `AURA_*` name and a "Ripristina" on every card;
- a member cannot see their own standing approvals, tool rules and shared links, though the server lets every
  identity use them (`cmd/aura/serve_webui_routes.go`, `serve_webui_share.go`).

## Goals

1. **One list, one page per topic.** On a phone Impostazioni opens on the list, and a row opens its page. On a
   desktop the list stays on the left and the page opens on the right.
2. **Notifiche is the first row.** Its page holds everything about being told, in one screen on a phone.
3. **A row says its state** where Aura knows it ("Attive", "Scuro"), so the list answers without a visit.
4. **Plain words.** The environment names, the reset to the default and the measures for a technician stay, inside
   "Dettagli tecnici", closed by default on each page that has them.
5. **Nothing is lost.** Every control of today has a place in the table below.
6. **Back works as elsewhere.** From a page to the list, from the list to where the person was.

## Non-goals

- No new notification. Reminders and important mail on the phone are part 2 of the notifications.
- No new server route, no migration, no change to who may do what.
- No search in the settings: thirteen rows fit in two screens.
- Governance keeps its own rail. The header's theme and language controls stay, on a desktop and in the phone's Altro.

## Anti-goals

- **A choice that does nothing.** The drawing shows "Telefono" for reminders; the page offers only the channels that
  exist on the day it ships.
- **A list that waits.** The rows are there at once; a state fills in when its read answers.
- **Two places to change one thing.** A second page links to the first. Theme and language are the exception above:
  one stored value with a shortcut.

## The list

| Group | Row | State shown | Who |
|---|---|---|---|
| Per te | Notifiche | Attive, Spente, Bloccate, Non disponibili qui | everyone |
| | Aspetto e lingua | Chiaro, Scuro, Come il dispositivo | everyone |
| | Il tuo profilo | the name | everyone |
| | Posta e calendario | none | everyone |
| | Permessi di Aura | none | everyone (new for a member) |
| | Link condivisi | none | everyone (new for a member) |
| | Sicurezza | none | everyone, when Aura signs in through Authula |
| Amministrazione | Modelli | the service in use | admin |
| | Spesa e limiti | none | admin |
| | Persone | how many | admin |
| | Telegram | none | admin |
| | Accesso remoto | none | admin |
| | Servizi | none | admin |

A state comes from a read the page itself already makes, and only from Aura's own data. The spend asks OpenRouter
three times (`internal/agui/spend_overview_api.go`), remote access can ask Cloudflare
(`cmd/aura/serve_remote_access.go`) and the links' read stops at 20, so those rows show none (builder check). A failed
read shows no state and no error in the list; the page says it.

## What moves where

| Today | After |
|---|---|
| Profilo: notifications on this device | Notifiche, first card |
| Profilo: "Non disturbare" with its hours | Notifiche, "Quando" |
| Profilo: channel for reminders and scheduled results | Notifiche, "Promemoria e risultati", saved on the choice |
| Posta: "Avvisami delle mail importanti" | Notifiche, "Mail importanti" |
| Posta: the alert's words, what Aura remembers, the documents | "Quali mail contano", a page opened from Notifiche |
| Posta: the accounts in Posta, the providers' apps | Posta e calendario, with a link to the mail alerts; the apps in "Dettagli tecnici", admin only |
| Profilo: "Anima Aura" | Aspetto e lingua |
| Header: theme, language | also Aspetto e lingua, plus "Come il dispositivo" for the theme |
| Profilo: the other 16 fields | Il tuo profilo, in the three cards below |
| Profilo: a member's ChatGPT account | Il tuo profilo, its own card |
| Identità: standing approvals, tool rules | Permessi di Aura |
| Identità: spend overview | Spesa e limiti |
| Identità: create, roster, credit, removal | Persone |
| Instradamento: provider, key, model, the local server's address, the admin's ChatGPT account | Modelli, "Conversazione" |
| Instradamento: image and video models | Modelli, "Immagini, video e voce" |
| Sidecar: speech models and voice | Modelli, "Immagini, video e voce" |
| Instradamento: services' monthly limit, OpenRouter management key | Spesa e limiti, one form, saved in today's order |
| Instradamento: OpenRouter's provider order | Modelli, "Dettagli tecnici" |
| Budget token e turni: eight limits | Spesa e limiti, "Per ogni risposta": steps and time in view, the rest in "Dettagli tecnici" |
| Sidecar: the services' health, embedding, embedding space, mail's decision model | Servizi; the models' choice in "Dettagli tecnici" |
| The restart, on all three model panes | Servizi, and on Modelli and Spesa when a saved change waits for it |
| Telegram, Link condivisi, Accesso remoto, Sicurezza | their own pages, in the new clothes |

## The pages of "Per te"

- **Notifiche.** Card 1: the switch of this device. "Che cosa ti avvisa": "Aura aspetta una tua risposta" (always, no
  control), "Mail importanti" (switch), "Quali mail contano" (opens its page, while the switch is on), "Promemoria e
  risultati" (opens the choice of the channel, today's five). "Quando": "Non disturbare" (switch) and, while it is
  on, the two times.
- **Quali mail contano.** The words with their save button, then the two switches for memory and documents.
- **Aspetto e lingua.** "Colori": Come il dispositivo, Chiaro, Scuro. "Lingua": Italiano, English. "Aura": the switch
  of her animations.
- **Il tuo profilo.** "Chi sei": name, role, company, place, time zone, language of the answers. "Come ti risponde":
  tone, length, personal instructions, never do. "Altro su di te", closed: skills, stack, projects, goals,
  interests, people. One save button for all. A member's ChatGPT account follows.
- **Posta e calendario.** The way to the accounts in Posta, the link to the mail alerts, and an admin's provider apps.
- **Permessi di Aura.** "Approvate per sempre", then "Le tue regole".
- **Link condivisi** and **Sicurezza.** Today's controls, in rows.

## How it looks and behaves

- **Rows and cards as in the drawing** (`.superpowers/sdd/2026-12-23-settings-redesign/mock/`, not in git): a card with
  rounded corners, rows of at least 56 px with a hairline between them, a label, at most one sentence under it, and
  the value or the control on the right. Aura's own colours, fonts and icons, light and dark. The whole row of a
  switch is its target.
- **"Mail importanti" keeps its consent sentence** beside the switch, because the switch is the consent to send each
  mail's sender, subject and first 600 characters to the model (builder check).
- **When notifications can be turned on and are off,** Notifiche opens with a box that says so and an "Attiva". When
  the browser or the address refuses them, the same box says what to do, with today's sentences and today's link
  to Accesso remoto.
- **A switch or a choice applies at once** and goes back by itself, with a message, if the save fails. A form (the
  profile, the two times, the words, a key, a limit) keeps its save button.
- **The channel for reminders** is a field of the profile's document, which is saved whole. Both pages that write it
  read it again just before, and send it back with only their own fields changed, so neither undoes the other
  (builder check).
- **On a phone** the page's title and a back arrow are in the shell's thin bar (`PhoneBar`, from the phone frame
  plan), in place of the menu button: one bar, never two. The breakpoint is that plan's, 48rem.
- **The list and each page are entries of the history,** named in the entry's state beside the shell's `surface`, and
  dropped when the person leaves Impostazioni. A phone's list keeps its scroll position on the way back; focus goes
  to the page's title, then back to the row. On a desktop Impostazioni opens on Notifiche, and moving between topics
  adds one entry each.
- **`?settings=<id>` keeps working,** and gains the new pages. On a phone it puts the list under the page for Back,
  which in Chrome finds it only once the person has tapped the page: Chrome skips the entries a page adds without a
  user activation, while the bar's arrow always works (measured on the phone, 2026-12-23). The remembered
  last section goes: the phone starts at the list, the desktop at Notifiche.
- **Unsaved text is asked about** before the page is left, by a row, by Back or by another page of the cockpit: the
  profile and the words of the mail alerts in plan 1, the admin forms in plan 2. The shell has no such question
  today; Documenti has the pattern (`useBlocker` in `documents/DocumentDetail.tsx`), and it is lifted from there
  (builder check).
- **The theme with nothing stored stays dark,** as today. "Come il dispositivo" is a new third choice that follows
  the device while Aura is open. The header's two buttons show the theme in force, and pressing one leaves the
  device's (builder check).

## Approaches

- **A. A list with a page per topic (chosen).** What Muse's phone app does, and what a phone's own settings do.
  Every page is one tap further than in a single scroll.
- **B. Move the notifications up and keep the rest.** Small, and it leaves the strip, the mixed topics and the words.
- **C. One page with a search box.** Fast for who knows the name of the thing; the complaint is about what nobody
  knows is there.

**The clothes:** shadcn's `item` (`item.tsx`, 194 lines, registry new-york-v4, read on 2026-12-23) has the card's row,
its icon, text and actions, and is a Tailwind copy-in like the parts already in the tree. Taken. Its `field` is for
stacked forms, which `Label` and `Input` already cover. Left.

## Prior art

- **Muse** (web and Android app, seen on 2026-12-23). Its phone app opens Impostazioni on one list of rows;
  "Notifiche" is one of them and holds one switch and one sentence. On a desktop the same topics are a rail in a
  dialog. Taken: the list, the page per topic, big rows, one sentence, the values on the right. Left: the dialog
  over the chat, and twenty-odd rows in no groups.
- **LibreChat** (`b3701195`): `client/src/components/Nav/Settings/` has one registry of tabs and sections, each with
  the condition that shows it (`registry.tsx`, `types.ts`), and "notifications" is a section of General. Taken: one
  registry that also decides who sees a row. Left: the dialog and its search.
- **Hermes** (`8b57a81693`): `apps/desktop/src/app/settings/settings-home.tsx` is a home of grouped rows with an
  icon, and `settings-back.ts` brings Back to that home and no further. Taken: both.

## Threat before defence

No gate is added or removed. The admin pages stay refused by the server for a member, whatever the list shows. The
two pages new to a member read and change only the caller's own approvals, rules and links, behind the routes that
already allow it.

## Calls I made (the operator can overturn each)

- A member sees Permessi di Aura and Link condivisi: the server already let them, only the page was missing.
- Only five rows show a state: Notifiche, Aspetto e lingua, Il tuo profilo, Modelli, Persone. The drawing had more
  ("2 account", "1,42 $", "Attivo", "Tutto a posto"): Aura has no read of its own for the first, and the others ask
  an outside service at each visit.
- The channels for reminders stay today's five. Showing only the linked ones needs a new read, a non-goal.
- The first run keeps today's form for the model, with every field a new install needs (builder check).
- The last open section is no longer remembered.
- The management key of OpenRouter sits with the spend, because that is what it reads and caps.

## Plan outline

Two plans, each on the lab VM and on the operator's phone before the next.

1. **Per te.** The list, the history and the back arrow; Notifiche; Aspetto e lingua; Il tuo profilo; Posta, Permessi,
   Link and Sicurezza. The admin rows open today's panels, with their new names, until plan 2. The first task ends
   with the list and Notifiche on the phone.
2. **Amministrazione.** Modelli, Spesa e limiti, Persone, Telegram, Accesso remoto, Servizi, with "Dettagli tecnici".

It needs `PhoneBar` from the phone frame plan's first task. If that has not landed, plan 1 starts with the pages and
takes the bar when it lands.

**Acceptance, on the operator's phone (360×726):** from the chat to the notifications' switch in four taps at most (the
drawer, Altro, Impostazioni, Notifiche), with no sideways scroll and no swipe inside Notifiche to reach the switch;
nothing cut at 320 px; every control of "What moves where" found and working, as an admin and as a member.

## Not proven here

The drawing was opened on one Android phone and one desktop, with invented values. No member account has seen it. No
iPhone was tried. How the admin forms fit in rows is drawn for Modelli and Spesa only roughly: plan 2 settles it.
