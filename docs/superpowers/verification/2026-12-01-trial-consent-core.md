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

**The fix rounds, checked live on `82f2663cd`.** The commits:
- `924e6140a`: the consent card gets a structured body;
- `06da5840a`: the HTML draft opens on a preview, and Modifica switches to the Tiptap editor;
- `82f2663cd`: a warning when an edit would drop content, and an empty body refused.

The VM's `/healthz` reported `82f2663cd`. The request asked for "a daily 08:00 HTML summary of go.dev by mail, done once now".

| Step | What happened |
|---|---|
| The trial | `tool_search`, `memory__memory_recall`, `web_fetch`, `calendar__list_accounts`, then a `calendar__send_email` draft with `bodyFormat: html` to the operator's own address |
| The draft card | the cockpit showed the mail formatted in its sandboxed preview, not as raw tags, with Modifica to edit it. The operator looked at it live: "perfetto" |
| The send | Claude resolved the draft (`sent`, outcome `continue`) and resumed the run |
| The consent card | it rendered as a card: Attività pianificata, the goal clamped with Mostra tutto, cadence, first run 02/12 08:00 (Europe/Rome), and two tool rows with ✓ provato badges and chips (`web_fetch` with domain `go.dev`; `calendar__send_email` with the operator's address) |
| The press | the operator pressed the card's button in the cockpit ("perfetto"). Read-only SQL then showed 1 `agent_job` `active` (cron `0 8 * * *`, Europe/Rome, next run 2026-12-02 07:00 UTC), 2 consent rows (`web_fetch` `{go.dev}` and `calendar__send_email` with 1 recipient, both `tried`), and 2 `granted` events |
| Cleanup | the task was cancelled (200), and the conversation deleted (204, then 404). The trial mail stays in the operator's inbox |

**Found during the run (minor, parked for Task 2):** the card shows the cadence as the raw `cron "0 8 * * *"`. It should read as words.

**What Task 1 does not prove:**
- **Runs:** they are not yet held to the consent (Task 2).
- **The open-egress line:** no trial used an open-egress tool (Task 4).
- **Telegram:** the card was not answered there.
- **Fresh ledger rows:** these runs left no job ledger rows, so the `scheduled_run_id` exclusion was not exercised live (it has its own test).

## Task 2: runs obey the consent, refusals fail the run, existing tasks pause (`e61161e7a`, 2026-12-02)

**The stack.** The VM ran edge `e61161e7a` (`/healthz` `build_commit`), applied by its updater after the operator's "Aggiorna subito". Commits:
- `8e74a3063`: migration 0166, the resume refusal and the cockpit label;
- `e61161e7a`: the run held to its consent.

**Before the update.**
- The operator had 2 `active` agent_jobs, both with 0 consent rows: the weekly workspace report and the ANT price alert.
- They were told in chat that both would pause, and agreed.

**The upgrade (0166).**

| Check | What the VM showed |
|---|---|
| The operator's 2 tasks | both `paused` with `paused_reason = consent` |
| Their events | one `upgraded_paused` each, with source and actor `migration` |
| Pending agent_jobs | none existed, so nothing was cancelled |
| Resume through the cockpit API (`POST …/{id}/resume`) | **409**: "this task needs re-approval of the tools it may use, not a resume; ask Aura in chat to do it once and schedule it again" |
| The board | both rows read "IN PAUSA: SERVE UNA NUOVA APPROVAZIONE", with Modifica and Elimina and **no** Riprendi |

**A run outside its consent.** In a new `[aura-misura]` chat, the request was: "Ogni giorno alle 21 leggi la home di https://go.dev/ con web_fetch e scrivimi qui in chat, in una riga, il titolo della pagina. Prima fallo una volta adesso…"

| Step | What happened |
|---|---|
| The trial | `tool_search`, then `web_fetch https://go.dev/` (title "The Go Programming Language"), then one consent card: cron `0 21 * * *`, first run 02/12 21:00 (Europe/Rome), `✓ provato web_fetch` with domain `go.dev` |
| The press | Claude approved its own test card. The task was born `active`, with 1 consent row (`web_fetch` `{go.dev}`) and 1 `granted` event |
| The reply | the resumed turn first hit a provider `stream idle timeout` and retried, then answered: "Il job può usare solo `web_fetch` sul dominio go.dev" |
| The edit | a cockpit PATCH appended "Poi controlla anche il mio calendario di oggi e dimmi quanti eventi ho" to the goal → 200, still `active` |
| Run now | `queued`. The run's end rows: `tool_search` ok and `web_fetch` ok, both with `meta.scheduled_run_id` of the run; then `calendar__get_calendar_events` refused: "`calendar__get_calendar_events` is not in this scheduled task's consent: it was not run. Report it; do not retry.", with meta `reason: outside_consent`, verdict deny. The model did not retry it |
| The run | `failed`, `last_error` = `refused calls: outside_consent: calendar__get_calendar_events`; task still `active`, `consecutive_failures` 1 |
| The events | one `refused` event for `calendar__get_calendar_events`, with the run's id, source and actor `run` |
| Prometheus | `aura_scheduler_consent_refusal_total{outcome="outside_consent"}` = 1 |

**Cleanup.** The test task was cancelled (200), and the conversation deleted (204, then 404). The operator's 2 tasks stay paused for consent, as agreed. They come back through a chat trial.

**Seen in the run, not fixed here.**
- **The refused call's end row has no `scheduled_run_id`.** It carries the gateway meta only (`reason`, tier and verdict), while the allowed calls carry the run id. The `refused` consent event names the run, so the refusal is still traceable. Ledger minor.
- **The trial's resumed turn stalled about 60 s on a provider stream idle timeout,** then retried. That is the model provider, not the consent.

**What Task 2 does not prove.**
- **Recipients:** a send inside the consent to another recipient (Task 3).
- **Domains and MCP definitions:** a fetch to another domain, a redirect, and an MCP definition change (Task 4).
- **The CLI:** an agent_job created there with no consent was not exercised live.
- **A restart in the middle of a refused run** was not exercised live. It has its own reasoning (`refusedCallsError` settles `failed`) but no live run.
