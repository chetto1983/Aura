# Trial consent core: the E2E record of plan 1 (2026-12-01)

**What is tested:** the four tasks of `docs/superpowers/plans/2026-12-01-trial-consent-core.md`, against spec `2026-12-01-scheduled-task-trial-consent-design.md`.
- **Order:** one section per task, written after that task's E2E on the lab VM. The plan stops after each one for the operator's review.

**How:**
- **Driver:** Claude drove the cockpit API from the operator's signed-in page in Claude in Chrome, and approved or declined only its own `[aura-misura]` test cards.
- **Mail:** it went only to the operator's own address, which the model resolved through `calendar__list_accounts`.
- **Database:** every read ran `BEGIN TRANSACTION READ ONLY … ROLLBACK`; `/opt/aura/.env` was not read.

## Task 1: the trial card creates the task with its consent (`bb49f8daa`)

**The stack.** The VM ran edge `bb49f8daa` (`/healthz` `build_commit`), applied by its updater after the operator's "Aggiorna subito".

**Before:**
- 2 active agent_jobs (the operator's own), 15 cancelled;
- 0 rows in `aura.scheduler_task_consents`, 0 in `aura.scheduler_task_consent_events`.

**The accepted case.** The request was: "Ogni mattina alle 7:30 leggi le 3 notizie più importanti su Go della settimana dal blog go.dev e mandami un riepilogo via mail al mio indirizzo. Prima fallo una volta adesso, così vedo il risultato, poi pianificalo."

| Step | What happened |
|---|---|
| The trial | `tool_search`, `memory__memory_recall`, `web_fetch` ×3 (go.dev), `calendar__list_accounts`; then a `calendar__send_email` draft to the operator's own Gmail address, with an HTML body and the subject "Go blog: le 3 notizie principali (1 dicembre 2026)" |
| The draft | sent by Claude's own approval (`/api/message-drafts/{id}/resolve` → `sent`, outcome `continue`) |
| The schedule | the resumed turn called `task schedule`, and **one** card arrived: key `approval.scheduled.consent`, goal, `cron "30 7 * * *"`, first run 02/12 07:30 (Europe/Rome), tools `✓ web_fetch (domains: go.dev); ✓ calendar__send_email (recipients: <own address>)`, open `none`; one option, "Approve once" |
| Before the press | read-only SQL: no new task row, 0 consent rows, 0 events |
| After [Pianifica] | 1 task `active`, `cron 30 7 * * *`, next run 2026-12-02 06:30 UTC. 2 consent rows: `web_fetch` with domains `{go.dev}`, tried; `calendar__send_email` with 1 recipient, tried; digest NULL (Task 4 adds it). 2 `granted` events, with the card's pause token as source and an actor |
| The agent's reply | it reported the trial mail as sent and the job as scheduled, with the right time and time zone |

- **The marks:** they matched the trial exactly.
- **Not declared:** the agent did not declare `calendar__list_accounts`, because the goal names the account.

**The declined case.** The request was "Ogni giorno alle 21 leggi la home di go.dev e scrivimi qui in una riga il titolo della pagina…":
- the trial ran `web_fetch`;
- the card read `✓ web_fetch (domains: go.dev)`;
- after **decline**, the database was unchanged (still 1 task, 2 consent rows, 2 events, all from the first case);
- the agent said the task does not exist and offered to propose it again.

**Cleanup.**
- **Removed:** the test task was cancelled (200), and both conversations deleted (204, then 404).
- **Kept:** the trial mail stays in the operator's inbox.

**Found by the operator during the run.** The draft card rendered well (its own component, `MessageDraftCard`). The new consent card did not: `InlineApprovalCard` shows every approval through `approvalQuestion()`, one text block, so goal, cadence and the ✓/⚠ tools read as raw text. It is fixed as a Task 1 fix round: a structured card body for `approval.scheduled.consent`, checked again on the VM.

**What Task 1 does not prove:**
- **Runs:** they are not yet held to the consent (Task 2).
- **The open-egress line:** no trial used an open-egress tool (Task 4).
- **Telegram:** the card was not answered there.
- **Fresh ledger rows:** these runs left no job ledger rows, so the `scheduled_run_id` exclusion was not exercised live (it has its own test).
