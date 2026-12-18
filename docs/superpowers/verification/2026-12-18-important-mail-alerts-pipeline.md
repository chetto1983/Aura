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
