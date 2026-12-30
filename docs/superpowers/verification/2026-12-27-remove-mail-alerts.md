# The important-mail alerts removed: run on the lab VM, 2026-12-27

- **Plan:** remove-mail-alerts, Tasks 1 and 2 (closed on 2026-12-30, the file is in git).
- **Build:** `aura:lab-2a6a6aa1e`, this work at `2cdd317af` on master `3c6240aa3` with its cockpit built, over the
  operator's own data. `aura-migrate` exited 0 and Aura came up healthy. Times are Europe/Rome.
- **How:** the operator's signed-in Chrome, the lab database read before and after, Telegram Web.
- **Decided by the agent:** two cards its own `[aura-misura]` message raised. The mail between the operator's two
  accounts was approved, a one-shot task the agent proposed for the reply was declined.

## The data

| | Before | After |
|---|---|---|
| schema version | 204 | 205, not dirty |
| `mail_alert` runs | 887 | 0 |
| ledger rows, settings rows | 378, 1 | the tables are gone |
| rows in `pending_notifications` | 5, all delivered, all of `mail_alert` runs | 0 |
| runs of the followed mails | 508 | 508, then growing |
| runs of the other kinds, the phone's device | as they were | none lost |

In the ten minutes after the start the scheduler ran `mail_follow`, `memory_embed_backfill` and
`observability_check`: all completed, none failed, and no warning in the log names `mail_alert`.

## What a person sees

| What was done | What happened |
|---|---|
| the old link `?settings=mail-alerts` | Impostazioni → Notifiche, with no "Mail importanti" |
| Posta e calendario | the accounts and the provider apps only |
| Servizi | "Smistamento dei documenti · In rete": the decision model's place, now named for the documents |
| `GET /api/mail-alert` | 404 |
| the Attività panel, over a day that had two alerts | drawn, without them |
| "Utile" pressed on an alert of that morning in Telegram | "Avviso non più disponibile", at once |
| a mail to follow, asked in chat with a deadline four minutes away | in the panel under "Aura aspetta"; Aura said the notice comes on Monday at 9, as deadlines are told on working days only |

## The notice, on 2026-12-30

The lab VM was off from 2026-12-28 shortly after 8:00 to 2026-12-30 at 8:30, so the deadline's own 9:00 went by with nobody running. At 9:01 of the next working
day it was up, Aura told it on Telegram: "«[aura-misura] prova risposta»: nessuna risposta da … entro dom 27 dic.", with its three buttons.

| What was pressed | What happened |
|---|---|
| "Rimandami tra 3 giorni" (by mistake) | the mail is followed again |
| "Non serve più" | the mail is no longer followed |

The two copies of the test mail are in the Trash, the test chat is deleted, and so is the database copy taken before the migration.

## A followed mail where reminders are, on 2026-12-30

The operator's account, builds `aura:lab-af1b8f651` (`d3d955681`) and `aura:lab-938d94c31` (`886a71e56`). One mail, "[aura-misura] preventivo <b>tetto</b> 🏠 per la casa di via dei
Carpini, …", sent by Aura from the operator's Gmail to their own Hotmail (one card, approved by the agent) and followed with a deadline a few minutes away.

| Choice in Impostazioni, Notifiche | What happened |
|---|---|
| from "Telegram" to "Aura" | the running sweep changed place at once; at 17:50:09 the line was in the main chat, with its buttons under Approvazioni; at 17:50:33 the phone's push service had taken the notice; nothing on Telegram |
| to "Nessuna notifica", the same mail followed again until 18:03 | at 18:06:39 the line was in the main chat; no push, nothing on Telegram |
| "Non serve più" in the panel | no longer followed |
| back to "Telegram" | as the operator had it |

**Found and fixed:** the line was drawn as a block of code that scrolls sideways, was copied with its fence, and could not be read aloud (400).
Now it is a plain bubble on the computer and on the phone, "Copia" gives its words only, and the voice reads it. The notice was on the phone's lock screen, "Mail seguita" with the subject and the address, and a tap opened the main chat.

## What this does not prove

- **A notice for an answer that arrives:** an answer from the operator's other account does not count as one.
- **An installation with a notice held for the quiet hours.** Here all five were already delivered: the
  held case is covered by the migration's test only.
- **An outage of the alerts open at the update,** covered by a test only.
