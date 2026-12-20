# An Activity panel beside the chat — design

Date: 2026-12-20. Status: draft. The builder check is done: eight questions, all settled as calls
marked in the text, plus two corrections (`origin_conversation_id` is not in the board's
projection; `identityTaskKinds()` is unexported). It awaits the operator's approval.

## Why

The operator (2026-12-20), after comparing OpenBot and Muse: "a me interessa anche la UX non solo
la UI", then "scrivi la spec del pannello Attività". On 2026-12-19 the operator liked Muse's
right-panel timeline: each action the agent took, as a title and a one-line result.

What the operator should see without leaving the chat:

- **what Aura will do**: the next scheduled tasks;
- **what Aura did on its own**: today's and yesterday's runs, each with a title and a one-line
  outcome;
- **what was decided together**: the approvals decided, and the grants still active, which can be
  revoked from there.

Today these sit in three other places:

- The scheduled tasks and their runs are on the Governance page (`web/src/governance/SchedulerBoard.tsx`,
  `TaskRunHistory.tsx`). That is a separate surface, and the history is per task: there is no
  view across tasks.
- Pending approvals are behind the header's bell (`web/src/approvals/ApprovalBadge.tsx`).
  Decided approvals are shown nowhere. `GET /api/approvals` returns only the pending ones
  (`internal/agui/approvals_api.go`, `ListPendingAllForIdentity`).
- Active grants have an API (`GET /api/approvals/grants`, `POST /api/approvals/grants/revoke`)
  that a settings screen reads.

The data already exists:

- `aura.agent_job_runs` holds one row per scheduled run, with `status`, `summary` and
  `last_error`. `internal/cron/dispatch.go` writes it for every kind.
- `aura.tool_approvals` (0160) holds every parked call through its whole life: `status`
  (`pending → accepted | declined | expired | not_run | cancelled`, then `running → done |
  unknown | not_run`), `brief`, `approval_scope` (`once | session | always`), `decided_at`, and
  `conversation_id`.
- `aura.mail_alert_ledger` (0175) holds one row per judged mail, with `verdict = 'alerted'`
  for the ones that raised an alert.

## Goals

1. **A fifth tenant of the side panel, `activity`**, opened from a button in the chat header.
   It shows, top to bottom:
   - **Prossime**: the next scheduled tasks;
   - **Oggi** and **Ieri**: what Aura did on its own;
   - **Autorizzazioni attive**: the grants, each with **Revoca**.
2. **One new read, `GET /api/activity`**, that returns the upcoming tasks and both days' rows,
   already filtered, merged and sorted in the person's time zone.
3. **A row says what happened, in words.**
   - A failed run says what failed (its `last_error`).
   - An expired approval says that the action did not run.
   - A run still going says so.
4. **A row leads to where it happened.**
   - A run opens the conversation its task was created in (`origin_conversation_id`), or the
     task on the Governance board when it has none.
     - The board's task projection deliberately omits `origin_conversation_id`
       (`internal/agui/governance_scheduler_read.go`), so the new endpoint reads it itself, for
       the caller's own tasks only.
     - The memory tidy and the mail alerts are seeded by the system and have no origin
       conversation, so for them the board is the usual destination, not the exception.
   - An approval opens its conversation.
5. **Only the caller's own activity, admins included.** The panel answers "what did Aura do for
   me". An admin's panel shows the admin's own tasks, runs, alerts and approvals. The board's
   wider admin view (`schedulerViewer.sees`) is not reused (builder check, 2026-12-20; my call).

## Non-goals

- **No chat turns in the timeline** (operator, 2026-12-20, option A). What the operator does in
  chat is already in the chat. There is no per-turn summary, and no model call is added.
- **No pending approvals in the panel.** They stay on their cards and behind the bell.
- **No scheduled-task editing in the panel.** Pause, edit, run now and delete stay on the board.
  The panel links to it.
- **No change to Telegram** or to the scheduler's notifications.
- **No system sweeps.** Retention, backups, embed backfill, identity purge and the like never
  appear. The set shown is `identityTaskKinds()` (`internal/cron/store_manage.go`): what a person
  schedules, plus the memory tidy and the mail alerts.
- **No history beyond yesterday.** Older runs stay in the board's per-task history.

## Anti-goals

- **A noisy timeline.** A mail-alert tick runs every few minutes. A row for every tick would bury
  the rest. A tick that raised no alert and did not fail shows nothing. This is Muse's rule:
  silence when there is nothing new.
- **A panel that steals the screen.** It opens only when the operator presses its button, like
  the artifact list. It never opens on its own.
- **A second source of truth.** The panel reads what the runner, the scheduler and the gateway
  already write. It keeps no state and no table of its own.

## Approaches (operator chose A, 2026-12-20)

- **A — a side-panel tenant plus one read endpoint (chosen).** `GET /api/activity` does the
  joins, the system-kind filter, the mail-alert silence rule and the day boundaries on the
  server, in one response. The grants reuse their existing API.
- **B — frontend only, composing today's endpoints.** Dropped.
  - The timeline would need one `/api/governance/scheduler/{id}/runs` call per task, merged in
    the browser.
  - The decided approvals have no endpoint, so the server changes anyway.
  - The system-kind filter and the silence rule would live in the browser.
- **C — an always-visible column, as in Muse.** Dropped. It reverses the 2026-12-16 decision
  ("un solo pannello a destra della chat"), and it narrows the chat even when not needed.

## Ecosystem search (2026-12-20)

The queries were:
- `WebSearch` "open source React activity feed timeline component shadcn AI agent scheduled runs
  history panel";
- `gh search repos "activity feed shadcn"`, which returned nothing.

| Candidate | Licence | Verdict |
|---|---|---|
| shadcn.io activity-feed blocks | paid plans | Left: not open source |
| Creative Tim activity feed | PRO | Left: not open source |
| 21st.dev activity feeds and timelines (Hirael, Cnippet, Kuratli) | MIT for some, not stated for others | Left: presentational snippets for a list with a rail. The panel's list is a few rows with Aura's own primitives, and none of them models runs, alerts and approvals |
| ReUI timeline | custom shadcn | Left: same reason |

What the need actually requires is the join of runs, alerts and approvals for one identity. No
library provides it, because it is Aura's own data. The presentation reuses what the cockpit
already draws: rows like `TaskRunHistory`, the side-panel slot, and the status colours.

## LibreChat / Hermes

Read at LibreChat `b3701195` (2026-12-15) and Hermes `fe8f6d84f0` (2026-12-16).

- **LibreChat**
  - `client/src/components/Automations/Activity.tsx` (618 lines) is a full page,
    `/workspace/automations/activity`. It is a virtualized table of every scheduled run and event
    delivery, newest first.
  - It has filters by result (`all | success | failed | skipped`) and by automation (`?automation=`).
  - `activityRows.ts` maps each run status to one tone (success, error, warning, neutral) and one
    bucket. Each row carries the `conversationId` the run produced.
  - `SidePanel/Schedules/useRunSync.ts` polls the schedule list and re-reads the conversation
    list when a run settles.
  - **Aura takes:**
    - one tone per status, from a single mapping;
    - the row linking to the conversation the run belongs to;
    - re-reading when a run settles, as a refetch.
  - **Aura leaves:**
    - the full page and the filters: two days of rows do not need them;
    - the virtualized table: the board keeps the full history.
- **Hermes**
  - `web/src/pages/CronPage.tsx` (1294 lines) shows one card per job, with `last_run_at`,
    `next_run_at`, an "overdue since" line, the last status when it is not ok, and `last_error`
    inline.
  - There is no timeline across jobs, and no approval history: Hermes denies at once instead of
    parking.
  - **Aura takes:** a failure shows its error text on the row itself, not behind a click.
  - **Aura leaves:** the per-job card, which the Governance board already is.

## Muse (2026-12-19 and 2026-12-20)

Looked at in the operator's Chrome on 2026-12-20, and asked directly.

- **What the screen shows.** The right panel has three tabs:
  1. **Attività**: the scheduled tasks ("2 attività programmate", each with its next time and
     cadence, and "Vedi tutte le attività programmate"), then **Ieri** and **Oggi** with one row
     per action (a title and a one-line result);
  2. **Cronologia delle approvazioni**: what was shared or allowed, with "Sito sempre consentito"
     where it applies;
  3. **Anima/Memoria**.
- **What Muse says about itself** (self-reported, and checked against its UI where visible):
  - The tasks and the timeline are "la superficie di controllo e verifica del lavoro autonomo".
  - The approval history is "l'audit dei permessi".
  - They sit beside the chat so that the person "può vedere cosa sto per fare, cosa ho deciso e
    cosa so, senza cambiare pagina e perdere il filo".
  - On a failure Muse reports the cause and what is needed to unblock it. A partial result is
    never presented as complete.
  - An expired or denied request is declared ("l'azione non avviene"), not retried, and not
    presented as the user's failure.
- **Aura takes:**
  - the three blocks of the Attività tab: upcoming, yesterday, today;
  - the approval history, as rows in the same timeline (**superseded 2026-12-20 after the Task 2
    VM check:** approvals move to their own tab, as Muse does; see "Amendment: an Approvazioni
    tab" below);
  - the wording rules for failure and expiry.
- **Aura leaves:**
  - Anima/Memoria in this panel: memory has its own surface;
  - Muse's per-chat-request rows (operator's option A).

## OpenBot

OpenBot (`CopilotKit/OpenBot` `7fce7ae`, `docs/approvals.md`) shows above the composer what is
allowed in the conversation, with **Turn off**. Aura takes the idea of revoking right where the
grant is seen, in the panel's last section.

**Second reading, 2026-12-20, after the Task 2 VM check.** Read in source at `7fce7ae` and run in
Docker through its workbench (`desktop/workbench`, a fake API, no account).
- **Seen:**
  - "Needs you" rows have a title made of a verb and a destination ("Send the follow-up to
    dana@acme.com"), then urgency · Bot · relative time, and a Review button.
  - Settings → Approvals rules have a title ("Send email on Gmail"), a who/where line, the mode,
    and Remove.
  - Approvals are not in Activity: `/approvals` redirects, and what waits on the person is in
    "Needs you".
- **Read in source:**
  - Titles come from the tool's name and the arguments' names by one generic rule set
    (`shared/tool-name.ts` `actionSummary`, `shared/tool-name-words.ts` `nameInWords`).
  - Arguments are never shown as JSON.
- **Not seen:** the fake API did not load the Bots pages or a conversation's cards.
- **Aura takes:**
  - a title of action plus destination;
  - a grant row with title, scope line and Remove.
- **Aura leaves the word tables.** The MCP server declares a human `title` for each tool and its
  `recipient_fields`, so Aura reads those (no per-MCP code).

## Threat before defence

- **What the panel could leak:** another identity's runs, approvals or alerts.
  - *Who:* a signed-in member reading the endpoint.
  - *What already contains it:*
    - `tool_approvals` and `mail_alert_ledger` have owner-isolation RLS;
    - the endpoint uses `scopedIdentityID(r.Context())`, as `GET /api/approvals` does.
  - *What it adds:*
    - `ListManageableTasks` has no identity filter (the board filters in Go), and
      `agent_job_runs` has neither an `identity_id` column nor RLS (0009).
    - So the new upcoming and run queries take the identity as a parameter and join the runs
      through `scheduler_tasks.identity_id`. That join is the only isolation for runs.
  - The test is a two-identity integration read in which each identity sees only its own tasks,
    runs, alerts and approvals. An admin is included in it.
- **What Revoca could do wrong:** revoke someone else's grant.
  - *What already contains it:* it calls the existing `POST /api/approvals/grants/revoke`, which
    is identity-scoped and idempotent.
  - No new write path.
- **Alerted mail's sender and subject on screen.**
  - This is the person's own mail, already sent to them as an alert.
  - It is shown only in their own cockpit. The run's `summary` keeps its rule of carrying counts
    only (`internal/mailalert/tick.go`): the panel reads the ledger, not the summary.

## Shape

### The panel

```
┌ chat ─────────────────────────┐┌ Attività ──────────────────────── ✕ ┐
│ …                              ││ PROSSIME                            │
│                                ││  Riepilogo mail      domani 08:51   │
│                                ││  Riordino memoria    lun 03:00      │
│                                ││  Vedi tutte le attività →           │
│                                ││ OGGI                                │
│                                ││  ✓ 09:01 Riepilogo mail             │
│                                ││    14 mail lette, 2 urgenti         │
│                                ││  ! 09:40 Avviso mail                │
│                                ││    Fornitore X — conferma ordine    │
│                                ││  ✓ 10:12 Approvata: invio mail      │
│                                ││    a cliente@… · solo questa volta  │
│                                ││  ✗ 03:00 Riordino memoria           │
│                                ││    Garage non risponde              │
│                                ││ IERI                                │
│                                ││  …                                  │
│                                ││ AUTORIZZAZIONI ATTIVE               │
│ [ composer ……… ]               ││  gmail · invio  sempre    [Revoca]  │
└────────────────────────────────┘└─────────────────────────────────────┘
```

- **The tenant.**
  - `{ kind: 'activity' }` in `SidePanelTenant` (`web/src/shell/useSidePanel.ts`), with its id
    in `SIDE_PANEL_IDS` and the `list` sizes (19rem by default).
  - Like every tenant, it replaces the one before.
  - Below `lg` it is the shared right drawer, as the others are.
- **The button.**
  - An icon button in the chat header's controls (`web/src/shell/ChatWorkspaceControls.tsx`),
    beside the existing ones, labelled "Attività" / "Activity".
  - It toggles the tenant.
- **Prossime.**
  - Active and awaiting-approval tasks of `identityTaskKinds()`, ordered by `next_run_at`, at
    most 5. `identityTaskKinds()` is unexported in `internal/cron/store_manage.go`, so the builder
    exports it rather than copying the list.
  - Each shows its name and its next time in words, on the task's own clock (`scheduleWords`).
- **Names (my call).**
  - The server sends each task's `Kind` and `Payload`, as the board's read already does. It does
    not make up a title.
  - The board's `taskName` rule (`payloadTitle`, then `payloadText`, then `kindLabel`, in
    `web/src/governance/SchedulerBoard.tsx`) moves into one shared module that the board and the
    panel both call.
  - The memory tidy and the mail alerts have no user title, so they show their kind label.
  - A task awaiting approval says so.
  - "Vedi tutte le attività" opens the Governance board.
- **Oggi / Ieri.**
  - Rows newest first, from the person's local midnight. The time zone comes from the same place
    quiet hours read it (`internal/cron/quiet_hours.go`, `QuietHours.location`).
  - An empty day says "Niente" in one line.
  - The row kinds are listed below.
  - **Amended 2026-12-20, after the Task 1 VM check.**
    - *What was measured.* A fired one-shot was deleted with its runs on the next tick, so it never reached Oggi.
    - *The operator's choice.* A one-shot's runs keep their own identity, kind and payload, and outlive the task by 48 hours (prd.md §15, 2026-12-20).
    - *The run query.* It reads `agent_job_runs.identity_id` directly instead of joining `scheduler_tasks`. That column is now the isolation for runs.
    - *Kind labels.* The kind labels named above did not exist for `mail_alert` and `memory_tidy`: they are added with this change.
- **Autorizzazioni attive.**
  - The rows of `GET /api/approvals/grants` (`approvalGrantItem`: `tool`, `action`, `subject`,
    `granted_at`), shown as tool · action · subject. Every listed grant is a standing one, so the
    row needs no scope word.
  - The day boundaries for Oggi and Ieri use the same per-identity location the mail alerts and
    the quiet hours use (`chat.pimWatch().locale.Location`, wired in
    `cmd/aura/serve_mail_alert.go` and `cmd/aura/serve_quiet_hours.go`), injected into the agui
    server. When no zone is set, its existing fallback applies unchanged.
  - Each has **Revoca**, which calls the revoke endpoint and refetches.
  - The section is hidden when there are none.
- **Refresh.**
  - The panel refetches when it opens and when the window regains focus.
  - While it is open, it refetches every 60 seconds (React Query `refetchInterval`).
  - Nothing polls while it is closed.

### Row kinds

| Kind | Source | Title | Line | Tone |
|---|---|---|---|---|
| Run | `agent_job_runs` of a task in `identityTaskKinds()` except `mail_alert`, `started_at` in the day | the task's name | `summary`, or `last_error` when it failed | `completed` ok; `failed` and `unknown_recovery` failed; `running` neutral ("In corso") |
| Mail alert | `mail_alert_ledger` with `verdict = 'alerted'`, `judged_at` in the day | "Avviso mail" | sender — subject | attention |
| Mail alert down | `mail_alert_settings.failing_since` and `failing_cause`, while not NULL | "Avviso mail" | "non riesco a leggere la posta dalle HH:MM" (or the model, by cause) | failed |
| Approval | `tool_approvals` with `decided_at` in the day | by final status (below), then `brief` (or `tool_name` when empty) | for an accept, the scope ("solo questa volta", "per questa conversazione", "sempre") | ok, failed, or neutral |

**The rules behind the rows (builder check, 2026-12-20; my calls).**

- **Retries collapse.**
  - Consecutive `failed` runs of one task, with no `completed` between them, are one row: the
    last error, the time of the first failure, and "N tentativi".
  - This covers `scheduleRetry` (`internal/cron/dispatch.go`), which can write several failed
    runs for one logical run.
- **`unknown_recovery`** is shown as failed, with the words "interrotta (riavvio)".
- **Mail alerts: silence unless something happened.**
  - The `mail_alert` task's runs are never rows.
  - A tick does not always fail with `status = 'failed'`: once the outage alarm has been told,
    `Watch.unreachable` (`internal/mailalert/failure.go`) ends the tick `completed`.
  - So an outage is read from the one place that tracks it: `mail_alert_settings.failing_since`
    and `failing_cause`. They give one row while the outage lasts, placed at its start time.
  - An outage that ended before the panel is read leaves no row. Its alarm already reached the
    person, and the next good tick ended it.
- **Mail-alert rows** are placed at `judged_at`.
  - A row whose mail was later marked `feedback = 'not_useful'` stays, with "segnato non utile",
    because the alert did happen.
  - Whether the alert's notification was delivered is not shown (non-goal: notifications do not
    change).
- **Approval words by final status.**

  | `status` | Title word | Line |
  |---|---|---|
  | `accepted`, `done` | Approvata | the scope |
  | `running` | Approvata | the scope, "in corso" |
  | `not_run`, `unknown` after an accept | Approvata | "poi non eseguita" |
  | `declined` | Rifiutata | — |
  | `expired` | Scaduta | "non eseguita" |
  | `cancelled` | Annullata | "la richiesta è stata annullata" |

  - An approval raised inside a scheduled run is its own row, next to the run's row: they are two
    different facts.
- **One module** holds the status-to-tone mapping and the row words, each in Italian and English.

### `GET /api/activity`

```json
{
  "timeZone": "Europe/Rome",
  "upcoming": [
    { "taskId": "…", "name": "…", "kind": "agent_job", "status": "active",
      "nextRunAt": "…", "schedule": { "kind": "cron", "expr": "…", "tz": "…" } }
  ],
  "days": [
    { "day": "2026-12-20", "rows": [
      { "at": "…", "kind": "run", "status": "completed", "title": "…", "line": "…",
        "taskId": "…", "conversationId": "…" },
      { "at": "…", "kind": "mail_alert", "title": "…", "line": "…" },
      { "at": "…", "kind": "approval", "status": "expired", "scope": null,
        "title": "…", "line": "…", "conversationId": "…" }
    ] },
    { "day": "2026-12-19", "rows": [] }
  ]
}
```

- The field names are a proposal. The builder settles them against the existing JSON style of
  `internal/agui`.
- The server sends raw facts (status, scope, summary, error, brief). The cockpit turns them into
  words in the person's language.
- The rows per day are capped, newest first, at a number the builder picks. A capped day says
  how many were left out.

## Amendment: an Approvazioni tab (2026-12-20, after the Task 2 VM check)

### What the check measured

The VM run on `aura:lab-820cc0ead` showed four problems.
- **The title.** It read the record's `brief`, which is `approvaltext.Brief`: one line written for
  the model ("(args: …)"). The arguments in it are already `writeOnly`-masked, because
  `renderCardArgs` masks them.
- **The grant line.** It read "mail__send_message · · mail__send_message".
- **No refresh.** A decided card did not refresh the panel: the card's decide invalidates only
  `[approvals]`, while the panel reads `['activity']`.
- **The words for a never-run card.** A pending card closed by a new message (`not_run` with no
  scope) already reads "Scaduta · non eseguita" in the code. The table above gave it no line.

### What the operator chose

"Fai come Muse", 2026-12-20.

**Two tabs.** The panel has two tabs, **Attività** and **Approvazioni**.
- **Attività** keeps Prossime, Oggi and Ieri, with runs and mail alerts only.
- **Approvazioni** has two sections:
  - **Autorizzazioni attive**, with Revoca, first;
  - then the decided approvals, by day: Oggi, then Ieri.
- **The wire carries the split.** Each day gains `approvals` and `approvalsOmitted`, each capped
  at 50 like `rows`, and `rows` no longer holds approvals.

**The title is the tool's own words.**
- **The tool's title.** It is the `title` the MCP server declares on the tool (`Tool.Title`, else
  `Annotations.Title`). Aura keeps it on `tools.Spec.Title`. A tool with no declared title,
  built-ins included, shows its name.
- **The recipients.** They are the values of the tool's declared `recipient_fields`, read by
  `consent.Recipients`. A field the input schema marks `writeOnly: true` shows `••••`.
- **Recorded once.** Both are recorded on the approval record when the card is parked, so the
  history shows what the card showed, even after the server changes.
- **The grant's title.** A grant records the title of the card that created it.
- **No per-tool words.** Aura keeps no word table and no per-tool mapping. The title stays in the
  server's language.

**The row.**

| Part | Content |
|---|---|
| Title | the title, then "a {recipients}" when there are any |
| Line | the outcome word, then the scope or the status line from the table above ("Approvata · sempre", "Scaduta · non eseguita") |
| On expand | the `brief` (masked arguments), never the raw `execute_args` |

**The grant row.**
- **Title:** the recorded title, else the tool name.
- **Line:** "sempre consentito · dal {date}". The action and the subject are added only when they
  are non-empty and differ from the tool name.
- **Button:** Revoca, as before.

**Refresh.**
- Deciding a card, on any surface of the cockpit, invalidates `['activity']` and the grants key.
- The 60-second interval stays.

### Muse and OpenBot

- **Muse.** It keeps a separate "Cronologia delle approvazioni" tab, with a verb-plus-destination
  title and a scope · time footer.
- **OpenBot.** See its second reading above.
- **Aura keeps the grants in the panel.** Muse keeps standing permissions in its settings. Aura
  keeps them where they are seen, as OpenBot does above the composer: the operator's call.

### After the Task 2b VM check (2026-12-20, operator: "ok")

**A failed run reads as failed.** An accepted card whose tool call then returned an error says so:
- The row keeps its title and the outcome word.
- Its line ends with "non riuscita", and its tone is failed.
- The outcome is read from what Aura already records about that call when one exists, before any
  new column is added.

**"Dettagli" shows the card's own arguments.**
- They are one per line, as the card showed them: `writeOnly` values masked, the same rendering
  as `renderCardArgs`.
- They are not the model's one-line brief.
- A card whose arguments are not recorded falls back to the brief.

### At plan close (2026-12-20, operator)

- **A run with no origin conversation has no link.** Goal 4 asked for the task on the
  Governance board. The final review found three obstacles:
  - members cannot open Governance;
  - the board's selection is local state, with no way to open a task from outside;
  - the section request carries only a section.

  The operator chose no link. The wire drops `taskId`, and an admin reaches the board through
  "Vedi tutte le attività". Goal 4 holds for runs with a conversation and for approvals.
- **A deleted one-shot's retries collapse again.** Its runs keep their task's id, with no
  foreign key, so its failed tries read as one row with "N tentativi". The 48-hour prune
  takes a run whose task no longer exists.

### What this does not prove

The VM has only Gofer-backed and built-in tools. A third-party server that declares no title
shows the tool name, and a server with no `recipient_fields` shows no recipient. Both are proven
by unit tests, not live.

## Plan outline

At most 4 tasks. Each ends in an E2E on the lab VM: `bash scripts/lab_vm_deploy.sh aura`, driven
through the real agent, the cockpit checked with Claude in Chrome, then a stop with the operator.
The push happens once, after the last task.

1. **Runs and upcoming tasks.**
   - The endpoint returns `upcoming` and the run rows (without mail alerts or approvals yet).
   - The `activity` tenant shows Prossime, Oggi and Ieri, and the header button opens it.
   - *E2E:* ask Aura in chat to schedule a short `[aura-misura]` task, press "Esegui ora" on the
     board, and see its row in Oggi with its summary and a link back to the conversation.
2. **Approvals in the timeline, and the grants.**
   - Decided approvals become rows. The grants section has Revoca.
   - *E2E:* approve one `[aura-misura]` card once and one with "sempre", let a third expire, then
     check the three rows and their words, and revoke the grant from the panel.
3. **Mail alerts and the silence rule.**
   - Ledger rows with `alerted` show. Quiet ticks show nothing. An ongoing outage shows as one
     row from `mail_alert_settings`.
   - *E2E:* send one mail from the operator's own address that the alert judges important, see
     its row, and confirm that the quiet ticks of the same hour added none. The outage row is
     covered by an integration test: an outage is not caused on purpose on the VM.

## What the E2E will not prove

- **A busy day's volume.** The VM's lab identity has a handful of runs. The cap and its "altri N"
  line are proven by a unit test, not by a real busy day.
- **Several identities on the VM at once.** Isolation is proven by the two-identity integration
  test, not live.
- **A day boundary.** The E2E runs within one day. Midnight in the person's zone, and a DST
  change, are unit-tested on the time-zone function.

## PRD

After task 1's E2E, prd.md §12 (Workspace, shell and web) gets a dated paragraph recording the
panel and what was measured. §15 (Scheduling) gets a cross-reference for the run read. The PRD
commit precedes the code commit only if the work reveals an architectural gap.

## Left to the builder

- The exact JSON names, the per-day cap, and the sqlc queries: one query per source, merged in
  Go, or a `UNION ALL`, whichever reads more simply.
- The icon for the header button, from the cockpit's existing set.
- Where the run row links when its task has no origin conversation. The board with the task
  selected was the proposal; at plan close the operator chose no link (see the amendment).
- The files: a new `internal/agui/activity_api.go` and a frontend folder for the panel. Each file
  stays under 600 lines, and the existing patterns are followed (React Query hooks as in
  `web/src/approvals/`, i18n keys in both languages).
