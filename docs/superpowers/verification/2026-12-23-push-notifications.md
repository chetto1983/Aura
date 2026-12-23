# Phone notifications without Telegram, part 1: lab VM verification

Plan: `docs/superpowers/plans/2026-12-23-push-notifications-1.md`.
Spec: `docs/superpowers/specs/2026-12-23-push-notifications-design.md`.
All times are UTC, on 2026-12-23.

**The phone.** One Android phone with Chrome 159 and the installed cockpit, on the operator's own public
address behind Cloudflare. From 13:52 the phone's state (screen, lock, Aura's own notifications) was read over
ADB, with the operator's word; before that, what arrived is what the operator said.

**Closed on 2026-12-23:** every CI job green on `3a0c23c41`, run 51396510059.

## Task 1: turn a device on

1. **From an address whose certificate the browser does not trust**, Settings shows "Da questo indirizzo il
   navigatore non permette le notifiche. Apri Aura dall'indirizzo di accesso remoto." and no switch.
2. **On the phone, the first two presses showed nothing** (12:55:53 and 12:58:02, `aura:lab-b7a8b7d5e`). The
   device was saved, and the push service took both notices: Aura logged no refusal. After a fresh start and two
   minutes of waiting, off and on again showed "Notifiche attive" (13:01:11). One device row through all of it.
3. **The cause: the phone still ran the worker of the previous version**, which shows no notifications. Two ways
   were measured, on a desktop at the same address:
   - Cloudflare kept `/sw.js`: Aura sent no `Cache-Control`, and a copy 1929 s old was still served after a deploy.
   - A new worker needs about 40 s to take over, because it first stores 767 files.

   Which of the two hit the phone was not separated. Both are fixed: `/sw.js` is `no-cache`, and turning on
   waits for the new worker.

## Task 2: hear that Aura waits (`aura:lab-6e2c6a011`, migration 0197)

| Case | What happened |
|---|---|
| A `[aura-misura]` mail to the operator's own address, phone locked | Screen off since 13:51:10, notice at 13:51:29: "Aura aspetta la tua conferma", "Send a message". Nothing of the mail. The tap led to the card; approved on the phone, sent at 13:53 |
| A question from Aura | Queued 13:53:37, shown 13:53:59: "Aura ha una domanda per te", no text of the question. Tapped, answered on the phone, the run went on |
| A question answered on the computer 0.7 s after it showed (14:00:19) | No notice. Its row was looked at once and deleted |
| "Non disturbare" set over the current hour | The notice was held at 14:01:55. The hours were put back at about 14:02:30, and it showed at 14:06:59, at its next look five minutes later |
| Three cards of one round | Three rows, one notice on the phone |

**Found here and fixed: each tap asked to sign in again.** Android opens the installed cockpit, from a notice
or from an intent, as a navigation from another site (`Sec-Fetch-Site: cross-site`), so the browser withholds
the `SameSite=Strict` session cookie, and Aura sent the person to the login page.

**Not Aura's doing, but part of the run.** From 13:38:37 to 13:48:26 the VM's disk was full and Postgres was
down, so nobody could sign in. Old images were removed with the operator's word. The device row survived; the
memory tools came back at the next renewal of their access, at 13:50:23.

## Task 3: the offer, and leaving (`aura:lab-1cd27cb55`)

| Case | What happened |
|---|---|
| The installed cockpit opened from outside, signed in (14:28:22) | The cockpit, with no sign-in. The log has one `no_cookie` refusal, the page that asks again, and no second one |
| Sign-out on the phone (14:29) | The device row went, and the phone showed the login page |
| A question raised while the phone was off the list (14:31) | Nothing queued, nothing on the phone |
| That conversation opened on the phone by an intent (14:45:01) | The question at once, with no sign-in, and no offer while the card waited |
| The question answered there | "Vuoi che ti avvisi anche ad Aura chiusa?", with "Non ora" and "Attiva", above the composer. It fits a screen 720 px wide with the keyboard open |
| "Attiva" (14:45:35) | The offer went, "Notifiche attive" showed, one device row |
| Another question, with the cockpit in the background (14:46:19) | The notice, about 20 seconds after the question. The tap led to its card, with no sign-in |
| A question with the cockpit closed on the phone, its window removed (15:00:54) | The notice came. The tap asked for the conversation once without the cookie (15:01:02) and not a second time, so the page that asks again carried the session. The screen itself was not seen: the operator had opened another app |

**Found here and fixed: the sign-out left the mail client's notices on.** Gofer, served under the same address,
has its own worker and its own push subscription, and the browser's permission is the address's. The operator had
turned Gofer's notifications on in its settings on 2026-12-21 (they are off by default). Once Aura's notices gave
the address the permission, opening Posta on the phone subscribed it too (14:04:32), and new mail showed with
sender and subject. Aura's sign-out did not stop that. It now drops every subscription of the address.
Checked on the phone with `aura:edge` at `9d915b676`: signed out at 15:58:09, Aura's device row was gone nine
seconds later. Gofer's row stayed until its next push: a `[aura-misura]` mail sent at 15:59 was refused by the
push service, and by 15:59:35 Gofer had dropped the row. The operator signed in again and the phone registered
anew at 16:02:16.

## Gates

- `internal/push`: 92.2% of statements, unit and `db_integration` together, with `-race`.
- The dead-code gate and knip: clean.
- One review per task, and one whole-branch review on `opus`: no Critical and no Important finding.

## What this does not prove

- An iPhone, Firefox, or a desktop browser. On WebKit with the worker installed, a tap still asks to sign in.
- The sound. The phone was on vibrate for the locked run, and nobody listened to the later notices.
- Notices over days, or to a phone that was off or without a network.
- A notice for a message draft, a scheduled run, a swarm worker or a Telegram-born conversation: tests only.
- "Non ora" on a phone: tests only.
- That a phone which first had an older cockpit always waits long enough when it is turned on: the fixed
  switch ran on a phone whose worker was already new.
- A notice already shown is not withdrawn when its card is answered elsewhere: that is part 2.

**Cards the agent decided:** the deletion of its own test mail (message 3711, twice: the first try failed because
Gofer was being restarted), the test questions, and the mail "[aura-misura] uscita dal telefono" to the
operator's own address. The operator approved the first test mail on the phone.
