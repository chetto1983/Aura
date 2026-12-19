# Important-mail alerts, plan 2: live pipeline — verification

Plan: [2026-12-18-important-mail-alerts-pipeline.md](../plans/2026-12-18-important-mail-alerts-pipeline.md).
Spec: [2026-12-16-important-mail-alerts-design.md](../specs/2026-12-16-important-mail-alerts-design.md).
Lab VM, the operator's own identity and accounts.

## Task 1: the switch, the ledger and a baseline alert (2026-12-18)

**Build.** Commits a2b9441b7, 43e5175bb and 8c552d755, deployed with
`bash scripts/lab_vm_deploy.sh aura` as `aura:lab-84576edef`. Migrations 0175 and 0176 applied:
`schema_migrations` is at 176, not dirty. The `mail` and `crm` mounts open per identity, each with
the identity's stored grant.

**Switching on.** The operator's cockpit session called `PUT /api/mail-alert {"enabled":true}`
(200, 0.8 s).
- **The task.** One `mail_alert` task was created, active, on the Telegram route, every 5 minutes.
- **The old watch.** The three `pim_watch` tasks and the `pim_digest` task were cancelled in the
  same call.
- **The backlog.** The last 2 days of inbox mail went into the ledger as `seen`: 25 rows across the
  two accounts that had inbox mail. No alert was sent.
- **Known accounts.** All 4 accounts were recorded as known, the two with no inbox mail in the
  window included.

**A baseline alert.**
- **The test mail.** One `[aura-misura]` mail, sent from the operator's Outlook address to their
  Gmail address. Gmail has written to that Outlook address before.
- **Its subject carried markup:** `[aura-misura] avviso <b>*prova*</b> [a](b)`.
- **Spam first.** Gmail filed it in Spam. The 09:09 UTC tick read `new=0`: mail outside an inbox is
  skipped, as the spec says. The operator moved it to the inbox.
- **The alert.** The 09:15 UTC tick read `inbox=17 new=1 alerted=1 quiet=0 skipped_list=0
  unjudged=0 failing=none`. Its ledger row says `alerted`, with reason "le hai già scritto".
- **On Telegram.** The alert arrived with the account kind, the sender, the subject verbatim (markup
  shown literally) and the reason line. The operator confirmed it in chat, and it was read again in
  Telegram Web.

**Ids across a move (Review Focus 1, plan decision "Gofer ids across a move").**
- **The moves.** The mail went Spam → Inbox (by the operator), then Inbox → Archive → Inbox (by
  Claude in Posta).
- **The id held.** It kept Gofer id 3385 through every move, and Gofer's `message_folder_state`
  shows one message in three folders.
- **No second alert.** The 09:20 UTC tick after the move back read `new=0 alerted=0`, and the ledger
  still holds one `alerted` row.

**Clean-up.** The received copy and the sent copy of the test mail were moved to Trash in Posta.

**Cards and approvals.** No approval card was raised or approved: the test mail was sent from Posta
by Claude in the operator's Chrome, between the operator's own addresses.

**What this does not prove.**
- **One alert, one route.** It was one mail, on the baseline's "written before" arm. The CRM arm, the
  own-thread arm, list skipping and the 10-line cap were not exercised live; they are covered by
  unit tests only.
- **No failure was seen live.** No re-authorization failure and no Gofer outage were exercised. They
  belong to Task 4.
- **No new account.** No account was added after switch-on (I4), so that path is proven only by
  tests.
- **The decision model was not involved.** Task 2 brings it in.
- **Not cross-provider.** Id stability across a move was measured on one Gmail message.

## Task 2: the decision model, the sentence and the cap (2026-12-18)

**Build.** Commits 6a0056b04, 3addec6e6 and 376c9a0b5. They ran on `aura:lab-aa57671d9`, built from
local master by a peer session's `lab_vm_deploy.sh aura`, so no deploy of this task's own. Migrations
0177 (`tags_read_at`) and 0178 (`model_calls`, `model_calls_since`) were applied. The day's tag pass
ran at 10:26 UTC.

**The sentence.** The operator's cockpit session called `PUT /api/mail-alert` with the sentence
measured in plan 1 (140 characters): 200, and the GET returns it.
- **Too long.** A PUT with 301 `è` answered 400 `sentence_too_long`, and the stored sentence
  stayed as it was.

**Two test mails**, sent from Posta between the operator's own addresses at 11:06 UTC.
- **A routine notice.** From the work address to Gmail: "[aura-misura] Notifica automatica:
  backup settimanale completato", "Nessuna azione richiesta". The 11:09 UTC tick read
  `inbox=27 new=5 alerted=0 quiet=5 asked=5 capped=0 dropped=0 failing=none`.
  - Its row: `quiet`, probability 0.01, threshold 0.5.
  - The baseline would have alerted it: the row's context fact is "le hai già scritto". The
    model overruled it.
  - The other four new mails that tick were real inbox mail, all `quiet` (e.g. a vendor promotion
    at 0.00).
- **A request with a deadline.** From the Outlook address to Gmail: "[aura-misura] Offerta revisione
  impianto: mi serve la tua conferma entro venerdì", asking for a yes before Friday.
  - Gmail filed it in Spam; it was skipped. Claude marked it "not spam" in Posta.
  - The 11:14 UTC tick read `new=1 alerted=1 quiet=0 asked=1`.
  - Its row: `alerted`, probability 0.83, threshold 0.5, reason "le hai già scritto".

**The cap counter.** `model_calls` read 6 after the two ticks (5 + 1), with `model_calls_since` at
2026-12-17 23:00 UTC, midnight in the operator's zone. Two earlier calls that morning, at 10:28 and
10:42 UTC, ran on the edge build before migration 0178 and are not in the counter.

**Clean-up.** The two received copies, the two sent copies and one stray draft of the Outlook mail
were moved to Trash in Posta.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **Two mails, one of each.** This is no precision measure; plan 1 measured that (F0.5 0.690-0.854
  against the baseline's 0.354-0.367).
- **The cap was not reached live.** The 201st call handing over to the baseline is proven by unit
  and db_integration tests only (two racing ticks took exactly 200).
- **No route failure live.** An unjudged mail, a drop after two days, and the 30 s margin before
  the run's end were not exercised on the VM.
- **The arms stayed off.** Memory and documents were not switched on; their identity scoping was
  checked by the review in code, not live.
- **The Telegram alert of 11:14** was sent by the tick; its delivery is to be confirmed by the
  operator.

## Task 3: "Utile" and "Non utile" (2026-12-19)

**Build.** Commits e8b618cea and dd65b81ea (migration 0179). They ran on `aura:lab-9f679d91d`, local
master deployed by a peer session after the VM came back from a hard reset and an `apt upgrade`. No
deploy of this task's own.

**The alert.** One `[aura-misura]` mail, sent from Posta from the operator's Gmail address to their
Outlook address at 12:56 UTC: "Contratto manutenzione: serve la tua firma entro lunedì", asking for
a signature by Monday.
- **The tick.** The 13:00 UTC tick read `inbox=22 new=14 alerted=1 quiet=6 skipped_list=7 asked=7
  capped=0 dropped=0 tags=read failing=none`; the other 13 new mails were the night's real inbox
  mail.
- **Its row.** Ledger `ref` 61: `alerted`, probability 0.99, threshold 0.5.
- **On Telegram.** Seen in Telegram Web, in the bot's chat: the alert line with the account kind
  ("outlook"), the sender, the subject and "le hai già scritto", with two inline buttons, "Utile"
  and "Non utile". No `pending_notifications` row held buttons: it went out at once.

**The answers** (pressed by Claude in Telegram Web, with the operator's go-ahead).
- **"Non utile".** Telegram showed the toast "Grazie, ne terrò conto". Row 61 read
  `feedback = not_useful`.
- **"Utile" on the same alert.** Row 61 read `feedback = useful`: the last press wins.

**Alerts sent before Task 3** (12-18) carry no buttons, as expected.

**Clean-up.** The received copy was moved to Trash in Posta. The sent copy in Gmail's Sent folder is
still there: the VM rebooted again before it could be moved, and the cockpit is down until the
pushed master reaches `aura:edge`. It gets moved at the next E2E.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **Another identity's chat.** A press from a chat linked to another identity, or on an unknown or
  forged ref, was not tried live; it is pinned by tests, and the review traced the identity to the
  chat's linked account only.
- **The retune.** It needs at least 5 "yes" and 5 "no" points; one answer moves nothing. The
  threshold stayed 0.5. Its tie rule and marks are proven by tests only, and the retune is not
  measured against a fixed 0.5 (the live week and plan 2b do that).
- **A deferred alert with buttons.** Quiet hours were off; Task 3b checks it live.
- **A keyboard Telegram refuses.** The text-only fallback is proven by tests only.

## Task 3b: "Non disturbare" for each person (2026-12-19)

**Build.** `aura:lab-0a6fcaff1`, deployed by a peer session. It contains `d0a5e728e`, `0a9cdd878`, the
rebuilt bundle `6d2e7b2b0` and the fix round `13ee0210f`. Migration head 180.

**The section.** It is in Impostazioni → Il tuo profilo, below "Salva profilo": the switch, "Dalle",
"Alle" and "Salva". It already held 22:00–07:30 for the operator's identity. Turning it off deleted
the row, and turning it on again stored 22:00–07:00 at once.

**A held alert follows the window's end.**
- **The window.** Set in the cockpit at 15:15–15:50 local, stored as `915|950`.
- **The mail.** "[aura-misura] Preventivo impianto: mi serve la tua conferma entro domani", sent
  from Posta, Gmail to Outlook.
- **The tick.** The 14:21 UTC tick judged it: ledger `ref` 96, `alerted`, probability 0.99. The log
  read "notification deferred to quiet-hours window end". The `pending_notifications` row was
  `pending` with `notify_after` 14:50 UTC (15:50 local), and its buttons were kept.
- **Moving the end.** Changing "Alle" to 15:27 and saving re-stamped the held row to 14:27 UTC.
- **The delivery.** The row went `delivered` at 14:27 UTC, and the operator confirmed the Telegram
  message arrived then.

**Switching off releases at once** (operator's ruling, 2026-12-19).
- **Held.** The window went back to 15:15–15:50. A second mail, "[aura-misura] Fermo macchina dal
  cliente: serve il tuo intervento oggi", was judged at 14:32 UTC: `ref` 97, `alerted`, 0.99. It was
  held to 14:50 UTC with its buttons.
- **Switched off.** At 14:33:27 UTC the switch was turned off: the row's `notify_after` became
  14:33:27 at once.
- **Delivered.** The row went `delivered` at 14:33:34 UTC, and the operator confirmed it "arrivata
  subito".

**Clean-up.**
- The window is back to 22:00–07:30 (`1320|450`).
- Moved to Trash in Posta: both received copies, both sent copies, and the Task 3 sent copy (3424)
  left from the morning.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **A press on a released alert.** "Utile" and "Non utile" were not pressed on these two; Task 3
  proved the press. The rows kept their buttons, and that the deferred messages showed them on
  screen is the operator's to confirm.
- **Isolation between identities.** Another identity's window was not tried live: only one
  identity has a Telegram chat on the VM. It is pinned by the db_integration tests.
- **Midnight, DST and the zone.** A window across midnight, a DST change, and a profile zone that
  differs from the task's zone are proven by tests only.
- **The race.** A save racing a deferral in the same instant can keep the old end; this was not
  provoked.

## Task 4: failures, one alarm (2026-12-19)

**Builds.**
- The outage began on `aura:lab-c61d10295`, the task's first commit.
- At 15:32 UTC it moved to `aura:lab-b6378764d`, after fix round 1 and the m3 change. 0181 had changed in place, so its `account_failing` column was added by hand to match.
- The alarm and the recovery below ran on `b6378764d`.

**The outage.**
- **Stopped.** Gofer was stopped at 15:05:51 UTC. Every tick from 15:10:21 failed with `down=mail` and "list_accounts: call failed". `failing_since` was 15:10:21. Nothing reached Telegram.
- **Hung.** At 15:32:29 UTC Gofer was started and frozen at once with `docker pause`. A probe from the aura container connected in 2 ms and never got an answer. This is the hung case of review I3.
- **Hung ticks.** From 15:37 every tick ended on its 4-minute deadline ("list_accounts: context deadline exceeded"), and each was counted as unreachable. `failing_since` stayed 15:10:21, so the hung stretch kept the clock of the stopped one.
- **The alarm.** The 16:15:39 UTC tick, past the hour, claimed the alarm (`failing_alarmed = t`). One alarm reached Telegram, and the operator confirmed it ("ALLARME ARRIVATO"). The run before it, at 16:10:09, was still 2 s short of the hour and said nothing.
- **Unfrozen.** Gofer was unpaused about a minute after the claim.

**The recovery.**
- **The tick.** The 16:21:09 UTC tick read `inbox=23 new=4 alerted=1 quiet=2 skipped_list=1 unjudged=0 asked=3`, and cleared `failing_since` and `failing_alarmed`.
- **The backlog.**
  - **The test mail.** "[aura-misura] Offerta ricambi: rispondimi entro stasera o perdiamo lo sconto" was sent from Gmail on the web at 15:06:59 UTC, while Gofer was stopped. It was judged at 16:21 (`ref` 102, `alerted`, 0.97), and the operator confirmed it arrived ("mail arrivata").
  - **The rest.** The other three mails of the outage were judged quiet or list mail.
  - **No storm.** There was one notice, and nothing was alerted twice.

**Clean-up.** Both copies of the test mail were moved to Trash in Posta.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **A single failing account.** An account Gofer reports failing, with the others reading, is the per-account hour of the operator's ruling of 2026-12-19. No account could be broken live without touching a real credential. It is proven by tests only.
- **The model outage.** The "… a chiedere al modello …" alarm, and the m3 stop after the first failed call of a tick, are proven by tests only. The decision route stayed up.
- **The deferred alarm.** An alarm held by quiet hours, which then says "dalle HH:MM", was not provoked; the outage fell outside 22:00–07:30.
- **The exact alarm text.** It was not recorded on the stack: an immediate notice keeps no `pending_notifications` row.

## Task 5: the settings in Impostazioni (2026-12-19)

**Build.** `aura:lab-671df4857` (commits 58d9aa668 and the dist rebuild 671df4857), on the VM
with Gofer 0.28.0-aura.1 (both Gofer databases upgraded from schema 168 to 171 at 16:54 UTC,
without errors). Driven with Claude in Chrome on the operator's cockpit, Impostazioni → Posta e
calendario.

**The section.** "Avvisami delle mail importanti" showed the switch on, the consent line (sender,
subject, first 600 characters, the decision model's route), the operator's saved sentence with
"140 su 300", and both arm switches off.

**The switch.** Off: the identity's `mail_alert` scheduler task went `paused`. On again: `active`.

**The sentence changes the verdict.** Two `[aura-misura]` mails on a topic the sentence did not
name, sent from Posta from the work address to the operator's Gmail.
- **Before.** "Novità dalla scuola di pianoforte: calendario dei saggi di primavera", sent at
  17:29 UTC with the sentence unchanged, informational, "non serve rispondere". The 17:33 tick
  judged it `quiet` (ledger `ref` 128, probability 0.01, threshold 0.5).
- **The edit.** The sentence gained "Avvisami anche per le mail sulla scuola di pianoforte e i suoi
  saggi." and was saved: 210 characters in `aura.mail_alert_settings`.
- **After.** "Scuola di pianoforte: cambio sala per il saggio di marzo", as informational, sent at
  17:35 UTC. The 17:39 tick judged it `alerted` (`ref` 129, probability 0.95). The operator
  confirmed the Telegram alert ("sì, arrivato su Telegram").
- **Restored.** The sentence went back to the operator's 140 characters.

**The arms.** The documents switch, turned on and off, wrote `documents = t` then `f`; `memory`
stayed `f`. Both are left off, their default.

**Clean-up.** The four copies of the two test mails (received and sent) were moved to Trash in Posta.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **One pair of mails.** The sentence moved one borderline topic from 0.01 to 0.95; the reason
  string stayed "le hai già scritto" for both, so the ledger does not show the sentence as the
  cause, only the before/after pair does.
- **The arms' effect on a verdict.** Turning an arm on was checked as a stored value only; no mail
  was judged with memory or documents added.
- **A failed save in the UI**, and two quick toggles, are proven by the component tests only.
- **The live week** starts now; its numbers are owed to the PRD and spec amendment when it ends,
  and they are in-sample for the threshold retune of Task 3 (Task 3 m5).

## Phase close: the minor sweep and the final review's fix wave (2026-12-19)

**Build.** `aura:lab-9fd5f3926`, with migration 0182 (`baseline_rejected` verdicts, `failing_cause`)
applied at boot: `schema_migrations` read 182.

**What changed.** The sweep (8e96c30bc..9125d4bc3) and the fix wave (7aad4ac43..9fd5f3926):
- a decide call refused for one mail (400, 413, 422, malformed) settles that mail by the baseline at
  once;
- any other failure stops asking the model for the tick;
- every failure, context reads included, feeds the hour clock, and only the stretch's own cause
  ends it;
- quiet hours run on the Profile zone;
- the memory context exists from boot, so a memory server mounted live reaches the alerts;
- the ledger is pruned without a tick.

**Live.**
- **The ticks.** After the deploy, the ticks of 21:17, 21:22, 21:28 and 21:33 UTC completed with
  `failing=none`, and the hour-clock columns were empty.
- **The test mail.** One `[aura-misura]` mail, "Ordine ricambi bloccato: mi serve la tua conferma
  entro domattina", was sent from Posta from the work address to the operator's Gmail at 21:34 UTC.
  The 21:38 tick read `new=1 alerted=1 asked=1 failing=none`: ledger `ref` 136, `alerted`,
  probability 0.99.
- **Clean-up.** Both copies were moved to Trash.

**Cards and approvals.** No approval card was raised or approved.

**What this does not prove.**
- **A refused mail and a refusing route.** A 400 or a malformed answer from the live route, and the
  alarm a route that refuses every mail raises, were not provoked: the live route answers. They are
  proven by tests only (`TestARefusedMailIsSettledByTheBaselineAtOnce`,
  `TestARouteThatRefusesEveryMailStillAlarms`).
- **A context-read stretch.** A Sent search or `read_message` failing for an hour, and its alarm,
  are proven by tests only.
- **The live memory mount.** A memory server mounted after boot reaching the arm is proven by a
  test, not on the VM.
