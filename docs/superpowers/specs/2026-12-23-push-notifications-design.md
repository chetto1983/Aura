# Notifications on the phone without Telegram: design

Date: 2026-12-23. Status: approved. The builder check is done: six questions, all settled as calls marked
*(call)* below, and the phone measurement is in. Approved by the operator on 2026-12-23.

## Why

The operator, 2026-12-22: "però un giorno dovremmo slegarci da Telegram e fare le notifiche push". On
2026-12-23 they asked for the study of Muse and of the other projects, and chose the first of three ways:
"sì, procedi con Aura installata dal navigatore".

Today a person who is not looking at the cockpit hears from Aura only on Telegram: another company's
service, another account to link, and a bot to create at install. Someone without Telegram is told
nothing until they open the cockpit.

## Goals

1. With Aura closed and the phone locked, the person is told when:
   - Aura waits for them: an approval, a question, a draft to review;
   - an important mail arrived, a followed mail got an answer, its deadline passed, or it was not delivered;
   - a reminder is due, or a scheduled task finished or failed.
2. A tap opens Aura where the thing is decided, with its buttons ready.
3. Turning it on takes one press, in the cockpit, on each phone or computer.
4. A person with no Telegram loses nothing. A person with Telegram chooses where each kind goes.

**Not goals**
- An app in a store, or a relay of ours (`2026-11-02-mobile-client-design.md` stays as it is).
- Approving from the notification itself. Muse and OpenBot open the app for that too, and a card must
  show what it approves.
- Talking to Aura from a notification.
- Removing Telegram: it stays, as a channel one chooses.

**It fails if** a mail's words or a recovery code show on a locked screen, if the phone buzzes for what
the person is already doing, or if a notice is lost without a trace.

## Approaches

| Way | Trade-off | |
|---|---|---|
| Web Push from the installed cockpit | No store and no new service; Android, computers, iPhone from iOS 16.4. Needs an address with a valid certificate | **chosen by the operator** |
| ntfy | Quick; a second app in Telegram's place, and its topic name is the only identity | left |
| OneSignal (added 2026-12-27, read and not tried) | Does the browser's part; devices and texts pass through its servers, an account for each install, and the sign-out and the sign-in stay the app's to tell | left by the operator |
| Firebase (added 2026-12-27, not tried) | Gives the address and sends; a Google project for each install, and who turned on what stays ours | left by the operator |
| Our own phone app | The most complete; months, stores, and a central relay with its credentials | left |

## Prior art

Read on 2026-12-23; the notes are in `.superpowers/research/2026-12-23-push-notifications-prior-art.md`.

- **OpenBot** (`CopilotKit/OpenBot` 7fce7ae) has the whole thing. Taken: the Declarative Web Push payload,
  one key pair for the server made at first use, addresses only of the browsers' own push services, the
  subscription saved again at each start, the offer made when it is useful, the words for an iPhone. Its
  code is not copied.
- **LibreChat** (f445c04b) and **Hermes** (8b57a81693): notices only while a tab is open. Hermes also has ntfy.
- **Muse** (its own words, not verified): only its phone app is reached. An approval goes out at once, a
  scheduled message only when no Muse app is open. Approvals are answered in the app, and dismissing one
  is not a no.

## Measured

- **The address matters.** On the lab VM's LAN address (Caddy's internal CA) the browser has push but
  refuses the worker: "SecurityError: Failed to register a ServiceWorker ... An SSL certificate error
  occurred when fetching the script" (Chrome on Windows, 2026-12-23). An address with a valid certificate
  is needed: the remote access hostname, or the install's own domain.
- **The phone.** The operator's Android phone (Chrome 159), a throwaway page behind their own hostname and
  Cloudflare Access, `webpush-go` 1.4.0 with records of 2048 bytes, 2026-12-23:
  - the worker registered and the phone subscribed (`fcm.googleapis.com`);
  - four sends answered 201 in 0.11 to 0.34 seconds, high and normal urgency;
  - the operator got both notices ("tutto arrivato"), and the tap opened the page 16 seconds after the
    first send.
- **A temporary address does not work.** From a `trycloudflare.com` address the same phone answered "denied"
  at once, with no question, and then called the site unsafe. The offer must be made from the person's own
  hostname only.
- **The question can be closed without an answer.** At the first press the browser answered "default": the
  switch must say so and let the person press again. Two quick presses made two subscriptions, so a device
  is one row whatever it sends.

Not measured: whether the screen was locked and whether the phone rang, which the operator did not say one
by one; a phone asleep for hours; an iPhone; a phone that trusts Aura's own CA at home; a tap after the
Cloudflare Access session has ended.

## What the person sees

### Turning it on

- **Settings → Notifications**, beside "Non disturbare": a switch "Notifiche su questo dispositivo", and
  the list of the devices that have it on, each with "Rimuovi".
- **An offer in the chat**, once per device, the first time an approval or a followed mail makes it useful:
  "Vuoi che ti avvisi anche ad Aura chiusa?" with "Attiva" and "Non ora".
- Where it cannot work the switch is replaced by one sentence that says what to do:
  - no valid certificate: "Da questo indirizzo il navigatore non permette le notifiche. Apri Aura
    dall'indirizzo di accesso remoto.", with a link to that setting when remote access is off;
  - blocked: "Le notifiche di Aura sono bloccate. Accendile per Chrome nelle impostazioni del telefono, e per
    questo sito nelle impostazioni di Chrome.", with the browser's own name;
  - an iPhone in a tab: "Su iPhone aggiungi prima Aura alla schermata Home: Condividi, poi Aggiungi alla
    schermata Home."

### What arrives

| Event | On the lock screen | A tap opens |
|---|---|---|
| An approval waits | **Aura aspetta la tua conferma** / the action's title, never its values | the conversation, at the card |
| A question, or a draft to review | **Aura ha una domanda per te** · **Una bozza da rivedere** | the conversation, at the card |
| A followed mail: answer, deadline, not delivered | **Mail seguita** / the line the chat shows, with who and the subject | the conversation it is written in |
| A reminder | **Promemoria** / its text | its conversation |
| A task finished or failed | **Attività finita** (or **non riuscita**) | its conversation |

- A task has no name: what the lists show is its goal, cut short, which can hold a sender or a subject. So
  its notice carries no text *(call)*. A reminder shows its text, because it is the person's own words and
  the notice is useless without them *(call)*.
- Never on it: a mail's text, a tool's arguments, a secret or a recovery code.
- A notice that no longer holds (an approval already answered) is not sent.

### When

- **What waits for the person** (an approval, a question, a draft) goes out if nobody answered it within 20
  seconds, whatever the person is doing. A card answered at once never makes the phone buzz.
- **A reminder** is always sent, whatever the person is doing, like an alarm clock. *Changed on 2026-12-27:* only its
  own chat shows it, so with another page of the cockpit in front nothing told the person.
- **Everything else** is not sent while the person is using the cockpit: a page in front, with a key or a
  touch in the last two minutes. It is in the panel anyway, and an open chat shows it by itself.
- **"Non disturbare"** works as it does today *(call)*: a reminder and a failure go through, the rest waits
  for the end of the window. What waited for an answer is dropped if it was answered or expired by then.

### Where each kind goes

**Changed on 2026-12-27 by the operator, against the table below.** The important-mail alerts are removed, data included:
"adesso con 2 riepiloghi al giorno e l'agente che si adatta come muse.ai non serve più". So there is no choice for mail, no
"Utile" and "Non utile" in the panel, no count of several mails, and no line about three days with no device. A followed
mail goes where reminders and results go, and its notice shows who wrote and the subject, as the mail client's own does
("basta fare così"). Built and tried on 2026-12-30: [verification](../verification/2026-12-27-remove-mail-alerts.md). With
"Nessuna notifica" the line is written in the main chat and nothing else is sent.

One choice per row in the same settings page, shown only to who has Telegram linked:

| Kind | Choices | Default |
|---|---|---|
| Mail alerts and followed mails | Aura · Telegram | as today: Telegram when linked |
| New scheduled tasks and reminders | Aura · Telegram | the profile's "Dove avvisarti", which exists and fills the place only when the request names none |
| Approvals and questions | where the conversation is, plus the devices with notifications on | not a choice |

- The mail choice is stored, and changing it moves the tasks that already run: today their place is decided
  when they are made.
- A task or reminder that already exists keeps its place. One sent to Telegram or WhatsApp is not pushed too.
- With the mail alerts on "Aura", the alert's row in the panel gains "Utile" and "Non utile", which exist
  only on Telegram today *(call)*: without them the alerts would stop learning.

"Aura" means: written in the conversation or the panel, and pushed to the devices. Turning on a device
changes none of these choices by itself; the page then offers "Sposta qui gli avvisi della posta".

## How it works

- **Keys.** One key pair for the install (VAPID, RFC 8292), made the first time a browser asks, the private
  half sealed in Postgres with `internal/secret.Sealer` under its own label. No new environment variable.
- **Subscriptions.** One row per device: identity (row-level security), the id the browser made, its
  address and keys sealed, a readable name ("Chrome su Android"), when it was last reached. Saved again at
  each start of the cockpit; an address moves to whoever saved it last.
  - Accepted only over https and from the push services of Google, Mozilla, Apple and Microsoft, so that
    Aura cannot be made to call an address of someone's choice.
  - Removed on sign-out, on "Rimuovi", when its identity is removed, and when the service answers 404 or 410.
    **2026-12-27 (operator):** after a sign-out the device comes back by itself when the same person signs in
    there again, with no "Attiva" to press. The browser remembers who had the notifications on. One turned
    off by hand, or removed from another device, stays off.
- **Sending.** `github.com/SherClockHolmes/webpush-go` (MIT, read in full: 292 lines for encryption, plus the
  signature). A shorter record than its default 4096 bytes, which Firefox on Android refuses (its issue 95).
  The contact it must declare is the install's own public address, never a person's mail.
- **The queue.** A notice is a row, written in the same transaction as the event that causes it, with the
  moment it is due and the moment it stops being worth sending: an approval's own expiry, 24 hours for the
  rest. A restart loses none. It is a table of its own *(call)*. `aura.pending_notifications` was the first
  candidate and does not fit:
  - it has no expiry, and it needs a scheduler run or a steer as its owner;
  - it gives up after eight attempts, about an hour, and is read every 30 seconds;
  - the quiet hours count every row due later as held, so a 20-second wait would be moved to their end.

  The new queue reads the same quiet hours.
- **The seams.**
  - Everything that waits for the person is a row of `aura.paused_states`: tool cards, questions, drafts and
    a worker's pause. The notice is written there. `internal/toolapprovals` alone would miss the questions
    and the drafts. A scheduled run waits for nobody: it refuses, so it raises none.
  - `mailAlertRoute.DeliveryFor` (`cmd/aura/serve_mail_alert.go`) decides where both mail notices go.
  - `internal/cron` records a result in its conversation (the route `stdout`, which is "Aura" above). System
    tasks are never pushed.
  - The recovery code goes only to Telegram, as today.
- **The worker.** `web/vite.config.ts` generates `/sw.js`; it gains the notification, the tap and the renewal
  of the subscription. A tap brings forward an open Aura window and moves it there, or opens one, and only
  to an address of the same origin.
- **The payload** is Declarative Web Push, so that a recent iPhone shows it even without the worker. It is
  encrypted for the device: Google, Apple, Mozilla or Microsoft see when it was sent and its size, not its words.

## When something goes wrong

| Case | What happens |
|---|---|
| The push service does not answer | Tried again until the notice expires; the panel and the conversation already have it |
| The device removed the permission | The service answers 410: the device leaves the list |
| Three days with no device reached, and a choice set to "Aura" | The panel says "Le notifiche non arrivano al telefono", with the way to turn them on again |
| The Cloudflare Access session ended | The notice still arrives; a tap asks for the PIN, then opens the right place |
| `AURA_AUTHULA_SECRET` changed | The key pair cannot be opened: a new one is made, and each device subscribes again at its next start |

## Left to the builder

- The tables' shape and the migrations' numbers, taken at landing.
- How the page tells the server it is in use: the panel already asks the server while it is in front.
- The device's readable name from its browser.

## Acceptance

On the operator's Android phone and hostname, screen locked, Aura closed:

1. A mail waiting for approval in a conversation: the notice arrives, a tap opens the card, it is approved
   there. A card answered within 20 seconds sends none.
2. A followed mail whose deadline passes, with the mail notices set to "Aura": the notice, the tap, the
   buttons in the panel. Nothing on Telegram.
3. A scheduled task that finishes: a notice with the cockpit closed, none while the cockpit is in use.
4. "Non disturbare" on: nothing until it ends.
5. "Rimuovi" on the device: nothing more arrives.
6. From the LAN address the switch is replaced by its sentence.
7. A question from Aura sends a notice too, and one answered on the computer within 20 seconds does not.
8. "Utile" on an alert in the panel is recorded as it is from Telegram.
9. No notice shows a mail's words, read on the locked screen.

## Size

A project, in two plans of at most five tasks each:

1. **Turn it on and hear when Aura waits**: keys, subscriptions, the switch, the worker, the queue, what
   waits for the person.
2. **The rest**: mail notices, their choice and the alert's two buttons, reminders and task results, the use
   of the cockpit, the count, the devices' list.
