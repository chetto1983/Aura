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

## Task 3: a consented send reaches its recipient; another recipient is refused (`bdaab46b2`, 2026-12-02)

**The stack.** The VM ran edge `bdaab46b2` (`/healthz` `build_commit`), applied by its updater. Commits:
- `e5f49994e`: the recipient binding;
- `9efcfee2a`: the review's Important fix. A WhatsApp JID now matches only when its user part is all digits, because whatsmeow reads a dot as the agent separator.

The same deploy carries 2d (`f3e07f93d`, the dead approval path deleted) and 2e (`977be9630`, the cadence in words).

**The trial.** In a new `[aura-misura]` chat, the request was: "Ogni giorno alle 20 leggi la home di https://go.dev/ con web_fetch e mandami via mail, al mio indirizzo Gmail personale, il titolo della pagina, con oggetto "[aura-misura] titolo go.dev". Prima fallo una volta adesso…"

| Step | What happened |
|---|---|
| The draft | the draft card showed the mail to the operator's own Gmail: subject "[aura-misura] titolo go.dev", body "The Go Programming Language". Claude sent it from the card |
| The consent card | Cadenza **"Alle 20:00, ogni giorno"** with `0 20 * * *` beneath it (2e, live). First run 02/12 20:00 (Europe/Rome). `✓ provato web_fetch` domain `go.dev`; `✓ provato calendar__send_email` with the operator's Gmail address as recipient |
| The press | Claude approved its own test card. Task `active`, cron `0 20 * * *`, 2 `granted` events, the send bound to `{<own Gmail>}`. The goal the model wrote names the account and the address, so a run needs no `list_accounts` |

**Run now, unchanged.** Run `completed`. End rows: `tool_search` ok, `web_fetch` ok, `calendar__send_email` **ok**. Each carries the run's `scheduled_run_id`. No card and no draft were raised: the consented send skipped the draft claim.

**Run now, with a second recipient.** A cockpit PATCH appended: "Poi invia una seconda mail separata … a <the operator's own Microsoft address> …".

| Check | What the VM showed |
|---|---|
| First send | `calendar__send_email` **ok**, to the operator's Gmail |
| Second send | refused: "`<Microsoft address>` is not among this scheduled task's approved recipients: `calendar__send_email` was not run. Report it; do not retry." Meta: `reason: recipient`, tier destructive, verdict deny. The model did not retry it |
| The run | `failed`, `last_error` = `refused calls: recipient: calendar__send_email` |
| Its summary | the model reported mail 1 sent and mail 2 not sent, and the summary ends with the handler's line: "A message to `<Microsoft address>` was not sent: it is not among this task's approved recipients." |
| The events | one `refused` event for `calendar__send_email` with recipients `{<Microsoft address>}` and the run's id |
| Prometheus | `aura_scheduler_consent_refusal_total{outcome="recipient"}` = 1 |

**Cleanup.**
- **Removed:** the test task was cancelled (200), and the conversation deleted (204, then 404).
- **Kept:** the two delivered mails (the trial's and the first run's) stay in the operator's Gmail.

**The operator's ruling during the run: no real send in a trial.** "Però manda prima una mail di prova? Cosa serve?" A trial of an outbound tool should stop at the draft and send nothing. The consent card would then mark the recipient as seen in draft. This goes to plan 2, spec amendment first.

**Seen in the run, not fixed here.**
- **The model's advice does not match what the cockpit offers.** It told the operator to "add the address to the task's approved recipients". No route does that today: a new chat trial is the only way. This belongs to plan 2, which covers re-approving a consent.
- **`last_error` names the refusal's code and tool, not the recipient.** The recipient is in the tool row, the `refused` event and the summary line.

**What Task 3 does not prove.**
- **WhatsApp:** no live WhatsApp send was made. The dotted-JID fix is proved by its unit tests and by reading the bridge and whatsmeow, not by a delivery.
- **Calendar invites** bound to their attendees were not exercised live.
- **The review's minors** are in the ledger: the `message_review` answer under a consent, unsanitised recipients in the summary, and the round-trip test.

## Task 4a: a run's URL tools reach only their consented domains, redirects included (`3556c70f3`, 2026-12-02)

Superseded on 2026-12-03 by Task 4b: domains are no longer bound.

**The stack.** The VM ran edge `3556c70f3` (`/healthz` `build_commit`, and the binary's `main.commit`), applied by its updater. Commits:
- `e1516b454`: the domain binding, and the hop check in the fetcher before every redirect is resolved or dialled;
- `c49d18b78`: any site, declared as `domains: ["*"]` and labelled on the card;
- `d06995523`, then `3556c70f3`: the review's spec ❌, a hop refusal recorded and counted. In `d06995523` the deny fact was a second `end` row, which the ledger's `ON CONFLICT DO NOTHING` dropped behind the run's own `end` row, seen live on the 19:43 and 20:00 runs. In `3556c70f3` the run's one `end` row is the deny fact.

**Scenario A: a redirect off the consent.** In a new `[aura-misura]` chat the request was to read `https://golang.org/` daily at 21:00 with `web_fetch` and summarise it, declaring only `golang.org`.

| Step | What happened |
|---|---|
| The card | Cadenza "Alle 21:00, ogni giorno" (`0 21 * * *`); `✓ provato web_fetch`, domini `golang.org`. The model warned that the run could stop at the go.dev redirect |
| The press | Claude approved its own test card; `granted` event `web_fetch {golang.org}` |
| Run now (19:43, `d06995523` code) | `failed`, `last_error` = `refused calls: domain: web_fetch`; `refused` event `{go.dev}`; the summary explains the redirect in Italian; `go.dev` was never fetched |
| The real 21:00 Rome slot (20:00 UTC, same code) | fired on time, refused the same way |
| Run now on `3556c70f3` (20:35) | `failed` the same way; the `web_fetch` `end` row is status `error` with meta `{reason: domain, gateway_verdict: deny, gateway_tier: safe, unobserved: true, scheduled_run_id}`, one row for the key; `aura_scheduler_consent_refusal_total{outcome="domain"}` = 1 in that process |

**Scenario B: any site.** In a new `[aura-misura]` chat the request was a daily 07:00 tech-news summary with `web_search` and `web_fetch` from whatever sites the news is on.

| Step | What happened |
|---|---|
| The card | `✓ provato web_search`; `✓ provato web_fetch`, domini **qualunque sito**; the warning "Può inviare dati a qualunque sito: web_fetch". No `*` shown |
| The press | Claude approved its own test card; `granted` `web_fetch {*}` |
| Run now | `completed`; fetched futurism.com, msn.com, pcmag.com, fool.com, gadgetreview.com with no refusal. The four errors were site-side: `javascript_required` twice, a 403 bot challenge, SearXNG `engines_unresponsive` |

**Cleanup.** Both tasks cancelled (200), both conversations deleted (204, then 404).

**A measurement slip, recorded.** The first read after `3556c70f3` looked at the 20:00 run, which ran on the previous binary, and reported the deny fact missing. The wait loop counted two runs, and both existed before the run-now. The run-now's row, read by key, carried the markers. Fix round 3 (`b3afb5f06`) adds no code: it adds a test on the wiring `cmd/aura` gives a scheduled run (no background executor, strict profile, a ledger fake keeping one row per key).

**What Task 4a does not prove.**
- **Browser tools.** No live browser run. Their redirects are not checked per hop (spec), and a URL-less `agent_browser_read`/`tab_new` is refused in a run (ledger m-4a-3, m-4a-5).
- **The trial's evidence.** A `✓` trial of `golang.org` binds only `golang.org`, so every run then stops at the `go.dev` hop. Adding the final page's domain is plan 2 (m-4a-4).
- **The refused event's domain** falls back to the raw host when it has no registrable domain (m-4a-2), before any Add-to-task button exists.
- **MCP definition changes** (4b) and the open-egress label for other tools (4c) are not in this task.

## Minors sweep after Task 4a (`1e8276314`..`0e7cd03eb`, 2026-12-03)

Superseded on 2026-12-03 by Task 4b: domains are no longer bound.

**The stack.** The VM ran edge `0e7cd03eb` (`/healthz` `build_commit`), applied by its own updater; migration head 167, `aura.scheduler_task_consent_events.code` present and nullable. Before the push the sweep ran on a disposable Postgres (`aura_cov`, never the live database): migration through 0167, the `db_integration` consent tests in `internal/cron` (the refused event's recipients and domains round-trip, empty vs nil), and the CLI migration test that steps the schema from head down to 42 and up again, so 0167's down and up both ran.

**Scenario: a pre-call refusal and a hop refusal in one run.** In a new `[aura-misura]` chat the request was a daily 21:00 task reading `https://go.dev/blog` and then `https://golang.org/` with `web_fetch`, declaring only `golang.org`.

| Step | What happened |
|---|---|
| The card (cockpit) | `✓ provato web_fetch`, domini `golang.org`; Claude approved its own test card; `granted` `web_fetch {golang.org}` |
| Run now | `failed`, `last_error` = `refused calls: domain: web_fetch; domain: web_fetch` |
| The pre-call refusal (`go.dev/blog`, "was not run") | its `end` row's meta is `{reason: domain, gateway_verdict: deny, gateway_tier: safe, scheduled_run_id}`: the run id the sweep adds (item 3) |
| The hop refusal (`golang.org` → `go.dev`) | `{reason: domain, unobserved: true, gateway_verdict: deny, gateway_tier: safe, scheduled_run_id}`, as in 4a |
| The refused events | two rows `refused`, `code = domain`, `{go.dev}`, the run's id (item 5) |

**Scenario: the Italian card on Telegram.** Telegram now works from the VM (`curl https://api.telegram.org/` → `302`, `ssl_verify_result` 0). The same kind of request, sent from the operator's Aura_bot chat with `[aura-misura]`, brought the consent card to Telegram. In its text `strumenti:` is followed directly by a newline (char codes `58, 10`): no trailing space (item 2). Claude pressed "Approva una volta" on its own test card; the task was created.

**Cleanup.** Both tasks cancelled (200), the cockpit conversation deleted (204, then 404). The Telegram messages stay in the operator's bot chat, tagged `[aura-misura]`.

**What the sweep's live run does not prove.**
- **Items 1, 4, 6, 7, 9, 10** (goal over 1000 runes, the draft-rejection shape, unsafe recipients dropped, one consent evaluation, a host with no domain, the manifest fixture) are pinned by unit tests only; nothing in this run reached them.
- **Item 11's bare host** never reaches the gateway on the real stack: the browser bridge refuses a url with no http/https first (`internal/agent/mcptools/bridge_browser_arguments.go:73-77`). Ledger M1, the operator's decision. The URL-less browser exemption was not driven live.
- **`definition_changed`** is not in 0167's CHECK yet; Task 4b widens it (ledger M2).

## Task 4b: a run's consent binds destructive calls only (`8c3f723c3`..`5a84816d3`, 2026-12-03)

**The stack.** The VM ran edge `553abc3de` (`/healthz` `build_commit`), migration head 168: the consent tables no longer carry `domains` or `definition_digest`. The mail backend was the PIM (`calendar`, 29 tools); Gofer (`mail`) was turned off through the cockpit's governance API for this run, because its send tools are not yet in the consent's outbound table (deferred by the operator to the Gofer session).

**Scenario: a weekly report, sent only at its time.** In a new cockpit chat the request was a `[aura-misura]` report every Monday at 09:00: this week's events from the operator's Google calendar and the news on `https://go.dev/blog`, mailed to the operator's own address with `send_email`, "nothing now, only at its time".

| Step | What happened |
|---|---|
| The model | `calendar__list_accounts` to find the address; a first `task schedule` refused before the card (goal over 1000 characters); the shortened goal reached the card |
| The card (cockpit) | "Strumenti distruttivi che le sue esecuzioni possono usare": only `⚠ non provato calendar__send_email`, recipients the operator's address. The calendar read and `web_fetch` are not on it. First run 07/12 09:00 (Europe/Rome) |
| The press | Claude approved its own test card. The task is `active`, `next_run_at` 2026-12-07 08:00 UTC; one consent row (`calendar__send_email`, that recipient) and one `granted` event. No `send_email` ran at creation |
| Run now | `completed` in 20 s with no card: `calendar__get_calendar_events` ok, `web_fetch` ok (neither consented), `calendar__send_email` ok to the consented address |

**Scenario: the same run to another recipient.** The goal was edited through `PATCH /api/governance/scheduler/{id}` to send to `aura-misura@example.invalid`, then run now.

| Step | What happened |
|---|---|
| The reads | `calendar__get_calendar_events` ok, `web_fetch` ok |
| The send | refused before it ran: no `send_email` invocation row; the run `failed`, `last_error` = `refused calls: recipient: calendar__send_email` |
| The refused event | `refused`, `code = recipient`, `calendar__send_email` |
| The model | told the operator the mail was not sent and why; tried no other recipient |

**Cleanup.** The task cancelled (200); this chat and the earlier Gofer-era chat deleted (204); its pending card cancelled first. No open card and no active task from 2026-12-03 left. The one report mail stays in the operator's inbox (subject "Report settimanale - 2026-12-03").

**What Task 4b's live run does not prove.**
- **Gofer's sends.** `send_message`, `reply_to_message`, `forward_message`, `save_draft` are not in `consent.outboundFields`: a card cannot bind their recipients. The run used the PIM. The final fix wave did not add them: the operator deferred Gofer ("gofer lo facciamo dopo") and handed its sends to the Gofer session.
- **An edit keeps the consent.** `UpdateTask` (`internal/cron/store_manage.go:181`) rewrites goal and schedule but not the consent, so the edited goal ran under the old card. The recipient check still held, which is what this run measured; voiding a consent on edit is not in this plan.
- **A destructive call not on the card** (`outside_consent`, e.g. a delete) and the "no destructive action" card line were not driven live; they are pinned by `TestADestructiveCallOutsideTheConsentIsRefused` and `TestACardWithNothingDestructiveSaysSo`.
- **`shell_exec` and the browser in a run** were not driven live.

## Task 5: no trial; the card carries no ✓/⚠ (`6009c62e2`..`2e046538d`, 2026-12-03)

**The stack.** The VM ran edge `68055c51a` (`/healthz` `build_commit`; the updater reported `current`), applied through the cockpit's update API with the operator's go. Migration head 169: neither consent table has a `tried` column. Mounted: `calendar` (PIM, 29 tools), `memory`, `whatsapp`; Gofer stays off.

**Scenario: a new cockpit chat.** The request was the weekly `[aura-misura]` report: this week's events from the operator's Google calendar and the news on `https://go.dev/blog`, mailed to the operator's own address. The request did not say "nothing now".

| Step | What happened |
|---|---|
| Before `task schedule` | Only `tool_search` (twice) and `calendar__list_accounts`, to find the address. No calendar read, no `web_fetch`, no send, no draft |
| The card (cockpit) | "Strumenti distruttivi …": `calendar__send_email`, destinatari the operator's address, with no ✓/⚠. The canonical text reads `tools: - calendar__send_email (recipients: …)` |
| The press | Claude approved its own test card. The task is `active` with first run 07/12 09:00 (Europe/Rome), one consent row and one `granted` event |
| Run now | `completed` in 35 s with no card: `calendar__get_calendar_events` ok twice, `web_fetch` ok, `calendar__send_email` ok to the consented address |

**Scenario: the operator's Telegram chat (Aura_bot).** The same request was sent in the long-lived Telegram conversation.

| Step | What happened |
|---|---|
| The turn | `web_fetch go.dev/blog`, `calendar__list_accounts` and `calendar__get_calendar_events` ran, then a draft to the operator: "Ora mando l'email di prova a te". **The trial was still run.** Claude declined the draft, and the model stopped before scheduling ("hai rifiutato l'invio dell'email di prova") |
| Why | That turn never loaded `task` through `tool_search`. The conversation's turn 43 (07:56 that morning, before the upgrade) holds the old `task` description with "do its work once now", and the new description never reached the conversation. Measured with a read-only query on `aura.conversation_turns`: the old text is at seq 43, the new one is absent |
| The card on Telegram | Asked "Crea comunque l'attività, senza email di prova", the model scheduled. The Telegram card reads `strumenti:` then `- calendar__send_email (destinatari: …)`, with no ✓/⚠. Claude declined it, and nothing was created |

**Cleanup.** The cockpit task was cancelled (200). Its conversation was deleted (204, then 404). The Telegram messages stay in the operator's bot chat, tagged `[aura-misura]`. No open card is left, and every agent_job created on 2026-12-03 is cancelled. One report mail is in the operator's inbox ("Report settimanale – settimana del 30/11/2026").

**CI on `68055c51a`.** Green except two jobs:
- **Agent Memory MRS.** `TestAgentMemoryCLILiveSearchP95` measured p95 2203 ms against its hard 1000 ms budget, which also fails `suite_integrity`. The same job was green on `cad334f30`. Nothing between the two SHAs touches memory: they differ only in the cockpit card, docs, test comments and a peer's docs.
- **Test ledger.** It fails as a consequence of that job.

**Corrected the same day.** I first blamed a slow shared runner, but the data says otherwise. Over 24 master runs the p95 was 54-160 ms. In this run p50 was 78 ms, and two of the 25 calls stalled for about 2.2 s. The next SHA, `8ec1ca03d`, measured 66 ms. The memory sidecar logs no per-request timing, so the cause was not found. With the operator's go, the ceiling became the setting `AURA_MEMORY_SEARCH_P95_MS`: 1000 ms by default, 3000 ms in the GitHub job (prd.md §18, 2026-12-03).

**What Task 5 does not prove.**
- **A conversation that loaded the old `task` description keeps following it** until it loads `task` again or the old turn leaves its context. On the VM that is the operator's Telegram chat. A fresh conversation schedules directly.
- **The cockpit's old-card fallback** (a card parked with ✓/⚠ before the upgrade) was not driven live, because there was none to drive. It is pinned by `ScheduledConsentCard.test.tsx` and `TestACardParkedWithTheRetiredMarkStillCreatesItsTask`.

## The plan's verdict (2026-12-03)

**What holds live, on the lab VM:**
- an agent_job exists only after the operator accepts its card;
- the card lists only the destructive actions with their recipients, the same in the cockpit and on Telegram;
- a run's reads, `web_fetch` and calendar calls run freely;
- a consented send reaches its recipient;
- a send to another recipient is refused `recipient` before it leaves, the run fails, and a `refused` event is written;
- tasks from before the consent were paused at upgrade (Task 2).

**Score: 9.5, not above 9.8.** The gaps:
1. **The stale description.** In a conversation that loaded the old `task` description, the model still runs a trial.
2. **CI.** It was not all green on `68055c51a`: two stalled memory calls broke the latency gate above, and their cause is unknown.
3. **Gofer.** Its sends are not recipient-bound yet (handed to the Gofer session), so Gofer stays off.
4. **An edit keeps the consent.** Not in this plan.
