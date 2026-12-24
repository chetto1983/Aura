# The cockpit's frame on a phone: live checks

Plan: `docs/superpowers/plans/2026-12-23-cockpit-phone-frame.md`, closed on 2026-12-24 and read from git. The
operator's Android phone (Chrome 159, the installed app, three-button navigation), 360×726 CSS px. Taps, drags and
Back are real input over ADB; the page is only read.

## Task 1: one thin bar

2026-12-23, `aura:lab-1e00fca86` on the lab VM.

| Check | Result |
|---|---|
| Chat, Posta, Bacheca, CRM, Studio, Grafo, Documenti, Governance, Impostazioni | One bar, 52 px, with the page's title and Aura; no page wider than 360 px. Posta keeps Gofer's own row under it |
| The conversation's room, nothing focused | 549 px (466 before, 345 before the phone fixes) |
| Title, then its sheet | Voice, Share, Artifacts. Share and Artifacts take the sheet's place; Back closes them |
| Closing a sheet | A long drag, a quick flick, a tap outside, Back. A short slow drag leaves it open |
| Altro | Governance, Impostazioni, theme, language, status, update, community, sign-out. Back over the open status box closes the box, then the sheet |
| Impostazioni after Governance after Bacheca, Back twice | Governance, Bacheca |
| Bacheca's card editor | Fits: "Salva" goes to a second row, no field is cut (394 px in 360 before) |
| A run left going, seen from CRM | The avatar says "Sto lavorando…" and "Disponibile" when it ends |

**Not proven:** voice switched on from the sheet, a waiting count (Task 2), an agent's report from the sheet, and
the update started from Altro.

## Task 2: what waits, one tap away

2026-12-23, `aura:lab-997fc89c7`, a test conversation in which Aura asked a question with `ask_user`.

| Check | Result |
|---|---|
| The question asked while the person is on CRM | The avatar shows 1, and says "1 decisione ti aspetta" |
| The avatar tapped on CRM | A sheet from the bottom, 617 px of 726, no tabs, "Da decidere" first |
| Its row tapped | The conversation at its card, the panel gone. Back returns to CRM |
| The question answered on its card | The count goes |
| Dragging the sheet | From its handle or its head it closes; from a list that is scrolled it does not |
| The artifact list | A sheet too; Back closes it |
| Cost and context, first build | At the end of 8674 px of scrolling, with a real day in the panel: nobody finds them |

## All four tasks, in Chrome at a phone's size

2026-12-24, `aura:lab-7ca3119f8` on the lab VM, the operator's Chrome, the cockpit in a 360×726 frame of the same
origin: the phone's layout, the real server and data, a mouse. The phone was locked for the night, so what only a
phone can show waits (below). The test chat is `[aura-misura]`.

| Check | Result |
|---|---|
| The drawer | Seven pages in two columns, the conversations, and Altro, search and "Nuova chat" at the bottom |
| Search "Racconto" | The pages step aside, the hit shows with its passage, the field sits above the last row. Escape closes the search, not the drawer |
| Options, "Seleziona conversazioni" | The rows get their boxes, the last row holds the selection's actions; Escape leaves the selection, the drawer stays. Nothing was selected |
| The conversation's room | 626 px at 360×726, 561 with a four-line draft, 228 at 726×328 |
| "+" | Files, effort with its level, skills. A skill goes into the field, with the focus |
| Aura working | Stop alone; with text, the correction and Stop. The correction left the field; Stop stopped, and the correction not yet read came back to the field |
| A mail waiting for approval, asked in the chat while on CRM | The count, then the panel: the row opens in place with recipient, subject and whole text. "Non inviare": the row and the count go, the sheet stays, Aura says in the chat that nothing was sent |
| Cost and context, on the chat | Two rows fixed at the sheet's bottom; none on CRM |
| The head | "Disponibile" under Aura |
| Turned, 726×328 | Altro, search and "Nuova chat" in view, the pages above them; the conversations start after a scroll |
| 900 px wide with the drawer open | The frame from before, with its own drawer |

A slip of the test, not of the cockpit: my first text did not reach the field and the bare skill was sent. It was
stopped before Aura did anything.

## On the last approval fixes, in the browser suites

2026-12-24, `24ab252ce`: the frame on top of `a451038fd`, a disposable server with its own Postgres.

| Suite | Result |
|---|---|
| Vitest | 5557 of 5558. The red one, a file drop in Documenti, passes alone; the machine was loaded |
| Every Playwright spec, desktop and phone | 409 passed, 133 skipped, 24 failed. Twenty need Garage or the MCP servers, or compare Linux pictures on Windows; four were ours |
| The four | The conversation's link in the panel was 42.6 px high, now 44.6; the decide spec looked for the focus on the dialog, not on its content |
| The phone, panel and approval specs after that | 180 of 180 |
| The same with the shell, sign-in and search specs, on `7a5988bae` | 202 of 202 |
| The chat's reference pictures, on Linux, on `0e5fc0ea7` | Four of four, not redrawn |

`7a5988bae` sized two drawer buttons and the dialogs' close button in pixels; the pictures showed the first two moving
the desktop's conversation list by a pixel, so `0e5fc0ea7` puts them back and keeps the close button. The specs were not
run again on it.

## On the operator's phone

2026-12-24, 08:22-08:36, `aura:lab-e6c79f6a9`: `a451038fd`, the frame at `7a5988bae` and the first part of the settings
redesign in one build. The frame was not seen on the phone without that part. Test messages are `[aura-misura]`.

| Check | Result |
|---|---|
| The conversation's room | 626 px at rest, 371 with the keyboard open, 228 on its side. The newest message stays in view |
| The drawer, on Impostazioni and on Posta | Seven pages, the conversations, the last row at the bottom. On its side the last row stays and the list starts after a scroll |
| Search | The field sits above the keyboard, the hit shows its passage. Back closes the keyboard, the search, then the drawer |
| The list's options, the selection | Back closes the menu; leaves the selection, then closes the drawer. Nothing was selected |
| Back over Posta, Studio, Governance | Studio, then Posta |
| Sign-out question over Altro, on the chat and on Posta | Back closes the question, then the sheet. Not confirmed |
| "+", a skill | The skill goes into the field and the keyboard comes back |
| A draft, the phone turned and turned back | The draft stays |
| "Aggiungi file", then Back from Android's chooser | Back on the chat, nothing attached |
| A file made by Aura while the person is elsewhere | The list opens on the chat; the file opens from it; Back, the list; Back, the chat |
| A question asked while the phone shows its home screen | A notification within 25 s, the count on the avatar |
| That notification tapped with a sheet open on another chat | The question's chat, and no sheet left open |
| The question's row tapped from CRM | The chat at its card. Answered there, the count goes |
| A mail to approve, the panel opened on CRM | Recipient, subject and whole text in the sheet. "Non inviare" there: the row and the count go, the sheet stays, the chat says that nothing was sent |

Cards decided by the agent: the question ("Rosso") and the test mail (refused).

**Not proven:** a picture taken or chosen on the phone, which needs the operator's own photos; Share left open under a
notification, which the browser suite covers; an iPhone; days of use.

**Seen, not of this plan:** in an open artifact two of the bar's buttons leave its file name two letters wide.
