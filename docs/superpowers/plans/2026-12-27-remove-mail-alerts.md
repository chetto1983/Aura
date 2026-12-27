# Remove the important-mail alerts, and tell followed mails on the phone: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:subagent-driven-development. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Aura stops judging which mail is important, data included, and a followed mail is told on the phone by Aura to whoever chose Aura for their reminders and results.

**Architecture:** The alerts leave as the PIM watch did (migration 0183): their tasks, runs and tables go, then the kind, then the code, the pages and the words. The followed mails keep their sweep. Where it reports follows the person's one choice, "Promemoria e risultati", and its notice goes through part 2's run notices.

**Tech Stack:** Go 1.27, Postgres (sqlc, golang-migrate), React 19, the push queue of `internal/push`.

**Spec:** [phone notifications](../specs/2026-12-23-push-notifications-design.md), as changed on 2026-12-27 by the operator, whose words are: "io toglierei proprio del tutto le mail importanti", "sì, toglile del tutto, dati compresi. adesso con 2 riepiloghi al giorno e l'agente che si adatta come muse.ai non serve più", and of a notice with sender and subject on the lock screen, "basta fare così".

## Global Constraints

- **Followed mails stay as they are** except where they report. Gofer's own notices, the daily proposals and the rules of Posta are not touched.
- **The decision model stays, with no caller** (operator, 2026-12-27: "modello decisionale lo lasciamo per i documenti come fa paperless"): `internal/decide`, `settings.DecideRoute`, `cmd/aura/serve_decide_route.go`, its setting, its model picker, its sidecar, installer and scripts. What no `main` reaches any more goes in `scripts/deadcode_production_allowlist.txt`, with the reason "kept for the documents, operator 2026-12-27". Its words in the settings and in `.env.example` say documents, not mail.
- **Applied migrations are not edited.** The new one takes its number at landing (`ls internal/db/migrations/ | tail -1`). The lab database is at 0204 with the main chat's, not yet on master.
- **On the lock screen:** who wrote and the subject. Never the text of a mail.
- **No new setting, no new environment variable, no count, no new button, no "three days" line.**
- **Tests:** only the task's own, by name; `db_integration` on a disposable database, never the live `aura` one. Web from `web/` on Windows, `vitest related` on the touched sources, then typecheck, lint, format, knip.
- **Commits:** one per task, no AI attribution. One push at the end.
- **Models:** `opus` implements both tasks and does the final review.

## Review Focus

1. **An installation with the alerts on updates:** no task of a removed kind is left to fail at each tick, and a notice of theirs still waiting for the quiet hours is not sent. Task 1.
2. **An old alert on Telegram whose "Utile" is pressed after the update:** an answer in words, no error and no spinner. Task 1.
3. **The Activity panel over days that hold old alerts or an old outage:** the days are drawn without them. Task 1.
4. **The choice changes while a sweep runs:** the next one reports in the new place, and nothing is told twice or lost. Task 2.
5. **A followed mail whose subject is long, empty or holds markup:** cut on a character, "(senza oggetto)", shown as plain text. Task 2.

## Decisions taken while writing this plan

1. **One choice for all that Aura tells by herself.** Followed mails follow "Promemoria e risultati": with "Aura" they are written in the chat and pushed; with any other value they go where they go today. A second row for mail would ask the same question twice.
2. **The notice is the line the chat shows,** such as «Offerta quadro»: ha scritto Mario Rossi. It is read when the notice is sent, cut at 120 characters as a reminder is. Its title is "Mail seguita".
3. **The down migration brings the tables back empty,** as 0183's does. What is deleted needs the backup made before the update.
4. **`mail_alert`'s spec stays as a record,** with a line on top that says when and why it was removed.

## File structure

- Deleted: `internal/mailalert/`, `cmd/aura/{mail_alert_arms,mail_alert_cli,serve_mail_alert}.go`, `internal/cron/handlers/mail_alert.go`, `internal/agui/mail_alert_api.go`, `internal/channels/telegram/alert_feedback.go`'s alert half, `internal/db/queries/mail_alert.sql`, `web/src/settings/mail/{MailAlertsPage.tsx,mailAlertApi.ts,useMailAlert.ts}`, their tests and words.
- New: a migration, `cmd/aura/serve_mail_route.go` (what the followed mails keep of `serve_mail_alert.go`: the mount's caller, the route, the sweep's creation).

---

### Task 1: The important-mail alerts are gone

**Interfaces — Produces:** `mailRoute.DeliveryFor(ctx, identityID)`, `createMailTask`, `rerouteMailTask` and `mountCaller` in `cmd/aura/serve_mail_route.go`, named without "alert"; Task 2 uses them.

- [ ] **Step 1: Failing test, Postgres.** Up: an identity with an active alert task, a paused one's runs, ledger rows, settings and a held notice; after it none is left, a followed mail's task and runs are whole, and the kind is refused. Down then up again. An installation that never had them passes.
- [ ] **Step 2: Failing tests, Go.** An old alert's button answers "Avviso non più disponibile". The panel's snapshot over a day with an old alert run is drawn without it. `mail_alert` is no address of the API any more (404).
- [ ] **Step 3: Failing tests, web.** The notifications page has no "Mail importanti" and no "Quali mail contano"; an old link to that page opens the notifications page; "Posta e calendario" keeps what is not of the alerts.
- [ ] **Step 4: Run** them. Expected: FAIL.
- [ ] **Step 5: Remove,** then follow the compiler, `deadcode` and `knip` until nothing of the alerts is named outside old migrations, dated verifications and the record spec. Counted lists in tests (kinds, routes, tables, retention sweeps, capabilities) change with the code.
- [ ] **Step 6: Run** the tests of every touched package, both dead-code gates, and Playwright's `settings` specs. Expected: PASS.
- [ ] **Step 7: Commit** "Remove the important-mail alerts".
- [ ] **Step 8: Live, lab VM.** The update over the operator's data: the tables gone, no failing task in ten minutes of the scheduler, the settings page and the panel in the cockpit, a followed mail still told.

### Task 2: A followed mail is told where reminders are

**Interfaces — Consumes:** `mailRoute`, `RunNotices.QueueRun`, `push.RunNotice`. **Produces:** `push.RunFollowedMail`, whose `Text` is the line the chat shows.

- [ ] **Step 1: Failing tests, Go.** `DeliveryFor` answers the cockpit when the profile says "Aura" (`stdout`) though Telegram is linked, and what it answers today for every other value. Saving the profile moves the live sweep; a move that fails is logged and the save stands. A sweep that has something to say on the cockpit route queues one notice, one that has nothing queues none, and on Telegram none.
- [ ] **Step 2: Failing tests, push.** The title "Mail seguita" and the line; two lines on one notice, folded; cut at 120 on a rune; silent while the cockpit is in use; held by "Non disturbare"; its conversation as the tap's address; a run whose record is gone says nothing.
- [ ] **Step 3: Failing test, web.** The row reads "Promemoria, risultati e mail seguite", and in English "Reminders, results and followed mails".
- [ ] **Step 4: Run** them. Expected: FAIL.
- [ ] **Step 5: Implement.** `queueForDevices` names the kinds it tells; the sweep joins them.
- [ ] **Step 6: Run** them, `internal/push` and `internal/cron` with `-race`. Expected: PASS.
- [ ] **Step 7: Commit** "Tell a followed mail on the phone".
- [ ] **Step 8: Live, lab VM and the operator's phone.** With the choice on "Aura": a `[aura-misura]` mail between the operator's own accounts, followed and answered; the notice on the locked phone with who and the subject, the tap, the line in the chat, nothing on Telegram. The choice put back as it was found.
