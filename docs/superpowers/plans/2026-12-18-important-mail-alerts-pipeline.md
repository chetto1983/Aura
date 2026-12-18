# Important-mail alerts, plan 2: the live pipeline: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Within one tick, a mail that matters reaches the person on Telegram with its reason and
two buttons, "utile" and "non utile". The person turns this on in Impostazioni and steers it with
their own sentence, their `avviso` tags and the buttons.

**Architecture:**
- A scheduler task kind, `mail_alert`, runs one task per identity every 5 minutes, on the memory
  tidy's switch pattern (commit `e668e9af3`).
- Each tick reads the identity's new inbox mail through Gofer on the `mail` mount, skips what plan 1
  measured as skippable, and judges the rest:
  - **What it judges with:** the decision model, using the person's examples and sentence, through
    plan 1's `Ask` and `Examples`.
  - **When the model is out of reach:** past the daily cap, or with the route off, plan 1's baseline
    decides instead.
- A ledger table records every mail read, so nothing is alerted twice. The same rows are the example
  pool.
- The alert goes out on the scheduler's outcome path, quiet hours included. Buttons ride along with
  the notice to Telegram.

**Tech Stack:**
- Go 1.27 and Postgres (`aura.*`, RLS by identity).
- `internal/decide`, `internal/cron` and `internal/cron/handlers`.
- `internal/agent/mcptools` (`MountedServer.CallTool`, the identity in ctx, as `address_book.go`
  uses it).
- telebot inline buttons (`internal/channels/telegram`).
- React and i18next for the Impostazioni row.

**Spec:** [docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md](../specs/2026-12-16-important-mail-alerts-design.md),
with plan 1's verdict in "Measured 2026-12-17" and in
[verification/2026-12-16-important-mail-alerts-measure.md](../verification/2026-12-16-important-mail-alerts-measure.md).

## Global Constraints

- One package, `internal/mailalert`. No file above 600 lines, and no new env var. The interval is
  the scheduler's 5 minutes.
- `internal/pimwatch` is not imported by new code: plan 3 deletes it. What the alerts need from it
  (the Telegram-or-cockpit route, the one-hour alarm) is moved, not called.
- Gofer's tools are called by name from Go, as `internal/agent/mcptools/address_book.go` does.
- Mail text sent to the model is data, never instructions: it goes in the decide state, never in
  the instructions (plan 1's `Ask`).
- The switch "Avvisami delle mail importanti" is off by default. It is the person's consent to send
  sender, subject and the first 600 characters to the decision route. It does not inherit
  `cloud_decide`.
- Switching it on marks the last 2 days of inbox mail as seen, and cancels the identity's
  `pim_watch` and `pim_digest` tasks.
- Ledger key: (identity, account, Gofer message id). The lookback is 2 days.
- No mail is alerted twice. A mail the model could not judge is retried each tick while it is inside
  the 2 days, then dropped with a ledger line.
- At most 200 model calls per identity per day. Past that, the baseline decides until midnight in
  the identity's zone, and the ledger says so.
- "Avvisami per…" holds at most 300 characters (`mailalert.SentenceRunes`). Empty means no
  criterion.
- The threshold is per identity and starts at 0.5.
- Re-authorization stops that account only, with one alert naming its kind once. Unreachable means a
  transient tick, and one alarm after an hour of failures.
- Logs, the CLI and the ledger's API responses carry no mail text, address or subject, except the
  alert itself and the ledger columns that hold the example pool.

## Review Focus

1. **A crash between the ledger write and the push.** The row says `alerted` but nothing was
   delivered. Expected: no second alert on restart; the lost alert is accepted and logged. Pinned
   in Task 1.
2. **A button pressed twice, on an old alert, or from a chat linked to another identity.**
   Expected:
   - the last press wins;
   - a row of another identity is never touched (RLS plus the chat's own identity);
   - an unknown row answers a toast and changes nothing.

   Pinned in Task 3.
3. **A subject or sender name carrying Telegram markup or markdown** (`<b>`, `*`, `_`, `[x](y)`).
   Expected: it shows literally, and the send never fails on a parse error. Pinned in Task 1.
4. **A tick that outlasts its budget, or a backlog after an outage.** Expected:
   - the tick stops starting model calls before `MaxDuration`;
   - unjudged mail waits for the next tick;
   - one notice lists at most 10 alerts plus "e altre N".

   Pinned in Task 2.
5. **An account removed, or needing re-authorization, mid-window.** Expected:
   - the other accounts still alert;
   - the failing one is named once by kind, never by address;
   - its ledger rows stay.

   Pinned in Task 4.

---

## Decisions taken while writing this plan

- **One notice per tick, not one per mail.** The scheduler takes one notice per run (`Job.Tell`).
  - **One mail:** the notice carries two buttons, "Utile" and "Non utile".
  - **Several mails:** each line is numbered, and each gets its own row of buttons ("1 utile",
    "1 non utile").
  - Measured volume on the operator's inbox makes more than one mail per tick rare: 26 alert-worthy
    mails in two months.
- **Buttons travel with the notice, through the existing path.**
  - `handlers.Job` gains `Offer(buttons []Button)`, set before `Tell`. The dispatcher maps it onto
    `cron.NoticeButton{Text, Data}`.
  - `aura.pending_notifications` gains a nullable `buttons jsonb`, so a quiet-hours deferral and the
    retry sweep keep them.
  - The channels registry gains an optional `ButtonDeliverer`, beside `ConversationDeliverer`.
    Telegram implements it. A channel without it, the cockpit included, gets the text alone.
  - A cockpit-only person teaches with the `avviso` tag in Posta, as plan 1's ground truth did.
- **Feedback lands in the ledger, never as a Gofer tag.** The spec's non-goals say Aura writes no
  tags.
- **The example pool is the ledger.**
  - Every judged mail keeps its `From`, `Subject` and 600-rune lead, the text the model already read.
    Rows are kept 60 days, the window plan 1 measured on.
  - A mark is one of:
    1. the button answer;
    2. else the `avviso` tag, seen by a tag pass at most once a day, which also inserts tagged mail
       the ledger never saw (its text read once with `ReadText`);
    3. else "no" for a mail that was read and not alerted;
    4. else (alerted, no answer, no tag) no mark.
  - A tick never re-reads two months of mail.
- **One model call per mail.**
  - The memory and document arms are per-identity switches, off by default, with their own lines in
    Impostazioni saying what they send. When on, both texts share the one call, each capped at 600
    runes (`WithArm`).
  - The operator kept the arms (2026-12-17). Measuring them per user is **plan 2b**, together with
    nothing else.
- **The threshold re-tunes itself from the ledger, with no extra model calls.**
  - A row with a probability and a mark is a scored point. Once there are at least 5 yes and 5 no,
    the tick sets the identity's threshold to plan 1's `Sweep` optimum over those points.
  - Until then the threshold is 0.5. The threshold in use is recorded on every judged row.
- **The reason line.** It lists the context facts that held: "è nel tuo CRM", "trattativa aperta",
  "le hai già scritto", "risponde a un tuo thread". With none, it is "secondo il tuo criterio" when a
  sentence is set, else "simile alle mail che hai segnato".
- **No list-skip toggle and no "propose a sentence" button (YAGNI).**
  - On the skip: 0 of 26 alert-worthy mails carried a List-Id. A user who wants list alerts asks,
    and a later plan adds the toggle.
  - On the proposal: the empty field shows the operator's measured sentence as its placeholder.
- **The switch pauses the task and does not cancel it**, as the memory tidy's does, so the task
  keeps its conversation. Each switch-on reruns the "mark 2 days seen" pass, so pausing has no
  backlog effect.
- **Gofer ids across a move.** Plan 1 measured `stable_ids: true` across a `sync_accounts`, not
  across a move. Task 1's E2E moves an `[aura-misura]` mail out of the inbox and back, and records
  whether its id holds. If it does not, the mail is judged again: at worst one extra alert, which
  the verification file states.
- **Plan-1 minors folded into Task 1:**
  - the dead `Mail.Inbox` and its `list_folders` call go;
  - the three date layouts become `time.DateOnly`;
  - `mailAlertProbeTimeout` is renamed `mailAlertRunTimeout`;
  - a baseline-only run on an empty window prints `empty_window`;
  - an all-failed lookup stop keeps its class instead of falling back to "unreachable";
  - "Arm" naming: `Arms` stays the list, `ArmSource` becomes `ArmLookup`'s only name, and `Text.Arm`
    becomes `Text.Context`.
- **Models:** opus for Tasks 1-3 (scheduler, egress, Telegram callbacks) and for the final review;
  sonnet for Tasks 4-5 and every re-review.

## File structure

**`internal/mailalert`**
- `ledger.go`: the `Ledger` port and its row types. Task 1.
- `tick.go`: `Watch.Tick`, which reads, skips, judges, alerts and writes the ledger. Tasks 1, 2 and 4.
- `judge.go`: model or baseline per mail, the cap, the reason line. Task 2.
- `pool.go`: the example pool from ledger rows, and the daily tag pass. Task 2.
- `retune.go`: the threshold from scored ledger points. Task 3.
- `notice.go`: the notice text and its buttons. Tasks 1 and 3.

**Database and queries**
- `internal/db/migrations/<next>_mail_alert.{up,down}.sql`. The number is taken at landing from
  `ls internal/db/migrations/ | tail -1`. Task 1 creates it and Task 3 adds its own.
- `internal/db/queries/mail_alert.sql`, then sqlc. Tasks 1-3.

**Scheduler**
- `internal/cron/handlers/mail_alert.go`: the handler, and `Button`/`Offer` on `Job`. Tasks 1 and 3.
- The `internal/cron` kind wiring follows `e668e9af3`: `store.go`, `store_manage.go`,
  `task_home.go`. Task 1.
- The button path: `dispatch.go`, `deliver.go` and `deliver_recipients.go`, plus a pending
  notifications column. Task 3.

**Serve**
- `cmd/aura/serve_mail_alert.go`: the switch, the Gofer caller, routes, the store adapters and the
  pim cancel. Tasks 1, 2 and 5.

**Cockpit API**
- `internal/agui/mail_alert_api.go`: `GET/PUT /api/mail-alert`, holding the switch, the sentence and
  the arms. Tasks 1, 2 and 5.

**Channels**
- `internal/channels/registry.go`: `ButtonDeliverer`. Task 3.
- `internal/channels/telegram/alert_feedback.go`: the buttons and their callback. Task 3.

**Web**
- `web/src/settings/mail/MailAlertSection.tsx`, its i18n in `resources.settings.mail.ts`, and its
  test. Task 5.

---

### Task 1: The switch, the ledger and a baseline alert, live

**Files:**
- Create:
  - `internal/mailalert/ledger.go`, `tick.go`, `notice.go`
  - `internal/cron/handlers/mail_alert.go`
  - `cmd/aura/serve_mail_alert.go`
  - `internal/agui/mail_alert_api.go`
  - the migration and `internal/db/queries/mail_alert.sql`
- Modify:
  - `internal/cron/store.go`, `store_manage.go`, `task_home.go`
  - `internal/cron/handlers/handler.go`
  - `internal/agent/display/native_lists.go`
  - `cmd/aura/serve_dispatch.go`, `serve_agui.go`, `serve_webui_routes.go`
  - `internal/agui/server_routes.go`, `idempotency_http.go`
  - `internal/mailalert/reader.go`, `probe.go`, `arms.go`, `question.go`
  - `cmd/aura/mail_alert_cli.go`, `mail_alert_arms.go` (the minors)
- Test:
  - `internal/mailalert/tick_test.go`, `notice_test.go`
  - `internal/cron/handlers/mail_alert_test.go`
  - `internal/cron/mail_alert_kind_test.go`, plus an integration test beside
    `memory_tidy_integration_test.go`
  - `cmd/aura/serve_mail_alert_test.go`
  - `internal/agui/mail_alert_api_test.go`

**Interfaces:**
- Produces:
  - `mailalert.Ledger` with `Seen(ctx, identityID string, keys []Key) (map[Key]bool, error)`,
    `Record(ctx, identityID string, rows []Row) error`, and
    `Prune(ctx, identityID string, before time.Time) error`.
  - `Key{Account, MessageID string}`.
  - `Row{Key; Received time.Time; Verdict Verdict; Probability *float64; Threshold *float64; Reason string; Text Text}`.
  - `Verdict`: `seen`, `skipped_list`, `quiet`, `alerted`, `unjudged`, `dropped`, `baseline_cap`.
- Produces:
  - `mailalert.Watch{Mail Caller; CRM CRM; Ledger Ledger; Now func() time.Time}`.
  - `(*Watch).Tick(ctx, identityID string) (Outcome, error)`.
  - `(*Watch).MarkSeen(ctx, identityID string) error`.
  - `Outcome{Notice string; Buttons []NoticeButton; Summary string}`.
- Produces: `handlers.KindMailAlert TaskKind = "mail_alert"`, `handlers.MailAlertHandler`, and
  `cron.KindMailAlert`.
- Produces:
  - `agui.MailAlertStatus{Enabled bool; Sentence string; Memory, Documents bool}`.
  - `GET /api/mail-alert`.
  - `PUT /api/mail-alert` with `{"enabled": bool}` (Task 2 adds `sentence`, Task 5 the arms).

- [ ] **Step 1: Migration.**
  - The `scheduler_tasks_kind_check` list is copied from the newest migration that rewrites it, with
    `mail_alert` appended.
  - `scheduler_tasks_one_mail_alert`: a unique index on `identity_id` where
    `kind = 'mail_alert' AND status IN ('active','paused')`.
  - `aura.mail_alert_ledger`:
    - `identity_id uuid NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE`;
    - `account text`, `message_id text`, `received_at timestamptz`;
    - `verdict text CHECK (verdict IN (…the seven above…))`;
    - `probability double precision CHECK (0..1)`, `threshold double precision`;
    - `reason text NOT NULL DEFAULT ''`;
    - `from_address text`, `subject text`, `lead text CHECK (char_length(lead) <= 600)`;
    - `tagged boolean NOT NULL DEFAULT false`;
    - `feedback text CHECK (feedback IN ('useful','not_useful'))`;
    - `judged_at timestamptz NOT NULL DEFAULT now()`;
    - `PRIMARY KEY (identity_id, account, message_id)`.
  - `aura.mail_alert_settings (identity_id PK, sentence text CHECK (char_length(sentence) <= 300) NOT NULL DEFAULT '', memory boolean NOT NULL DEFAULT false, documents boolean NOT NULL DEFAULT false, threshold double precision NOT NULL DEFAULT 0.5 CHECK (threshold BETWEEN 0 AND 1), updated_at timestamptz NOT NULL DEFAULT now())`.
  - RLS and grants as `0153_pim_watch_decide.up.sql` declares for `aura.pim_watch_accounts`.
  - The `.down.sql` restores the previous kind list and drops both tables.

- [ ] **Step 2: Failing tests for the tick.**
  - `TestTickMarksNothingTwice`: a mail already in the ledger is neither judged nor alerted again.
  - `TestTickSkipsListMailWithoutAsking`: a mail with a List-Id gets `skipped_list`, and the baseline
    lookups are never called.
  - `TestTickAlertsOnTheBaseline`: a sender the operator wrote to before gives `alerted`, with reason
    "le hai già scritto", and a notice naming the account kind, the sender and the subject.
  - `TestMarkSeenWritesTwoDaysWithoutAlerting`: every inbox mail of the last 48 h gets `seen`, and
    the Outcome is empty.
  - `TestTickPrunesRowsOlderThanSixtyDays`.
  - `TestLedgerWrittenBeforeTheNotice`: the rows are recorded before `Tick` returns its Outcome, so
    a crash after the write gives no second alert. This pins Review Focus 1.
  - `TestNoticeShowsMarkupLiterally`: a subject `<b>*x*</b> [a](b)` comes back verbatim in a notice
    that the Telegram send path delivers as plain text. Assert the send call uses no parse mode, or
    escapes for it. This pins Review Focus 3.

- [ ] **Step 3: Run them.**
  `go test -race -count=1 -run 'TestTick|TestMarkSeen|TestLedger|TestNotice' ./internal/mailalert/`
  must FAIL (undefined).

- [ ] **Step 4: Implement `ledger.go`, `tick.go` and `notice.go`.**
  - The tick reads `Inbox(ctx, c, now-48h)`, drops ledger keys, skips list mail, judges with
    plan 1's `Baseline` over `Gatherer.Gather`, records the rows, then builds the Outcome.
  - The notice is Italian: `📬 <kind account> · <sender> — <subject>\n<reason>`, at most 10 lines,
    then "e altre N".
  - A mail received more than 15 minutes before the tick adds "arrivata alle HH:MM", or "il
    gg/mm alle HH:MM", in the identity's zone (spec: after an outage the alert says the mail's age).
    Test: `TestNoticeSaysTheAgeOfALateMail`.

- [ ] **Step 5: The handler and kind wiring.**
  - Follow `e668e9af3` file by file:
    - the kind constants;
    - `personKinds` (the person can see it, but not cancel it from the task list);
    - `answersInItsOwnConversation`, and `keepsItsThread` for the Telegram route;
    - `native_lists.go`;
    - the `serve_dispatch.go` registration.
  - `MaxDuration` is 4 minutes, so a tick ends before the next one.
  - The handler calls `job.Tell(out.Notice, out.Summary)`. An empty notice keeps the tick silent.

- [ ] **Step 6: Serve and API.**
  - `serve_mail_alert.go` follows `serve_memory_tidy.go`'s `Status`/`SetEnabled`.
  - On:
    - create the task, or resume it, `every 5 min` in the identity's zone;
    - the route: Telegram thread if linked, else stdout with the task's own conversation. Move
      `pimWatchRoutes.DeliveryFor` here as `mailAlertRoute`, without importing `pimwatch`;
    - run `MarkSeen`;
    - cancel every live `pim_watch` and `pim_digest` task of the identity with
      `cron.Store.CancelTask`.
  - Off: pause.
  - The Gofer caller wraps `chat.liveMCP.Host(mcpmanager.MailServerName).CallTool` with the identity
    in ctx, and the CRM caller does the same with `CRMServerName`.
  - Tests:
    - `TestSwitchOnCancelsPIMWatchAndMarksSeen`;
    - `TestSwitchTwiceLeavesOneTask`;
    - `TestMailAlertAPIRejectsAnotherIdentity` (RLS / session identity).

- [ ] **Step 7: Fold the plan-1 minors** listed under Decisions. Run the touched packages' existing
  tests by name: `-run 'TestProbe|TestMeasure|TestReadText|TestWithArm|TestMailAlert'`.

- [ ] **Step 8: Run every new test by name** with `-race` on the touched packages, plus the
  integration test under `db_integration`. All PASS.

- [ ] **Step 9: Commit** by pathspec: "Alert important mail on the baseline from a switch".

- [ ] **Step 10: VM E2E.**
  1. Deploy with `bash scripts/lab_vm_deploy.sh aura`.
  2. On the operator's identity: `PUT /api/mail-alert {"enabled":true}`. Check that `pim_watch` and
     `pim_digest` are cancelled, and the last 2 days are in the ledger as `seen`, with no alert.
  3. Send an `[aura-misura]` mail from one of the operator's addresses to another it has written to
     before. Within 10 minutes, one Telegram alert with "le hai già scritto".
  4. Move that mail out of the inbox and back. Record whether its id held.
  5. Delete the test mail.
  6. Record everything in `docs/superpowers/verification/2026-12-18-important-mail-alerts-pipeline.md`.
  7. **Stop for the operator.**

### Task 2: The decision model, the sentence and the arms

**Files:**
- Create: `internal/mailalert/judge.go`, `pool.go`, and `judge_test.go`, `pool_test.go`
- Modify:
  - `internal/mailalert/tick.go`
  - `cmd/aura/serve_mail_alert.go` (decider, arms, settings store)
  - `internal/agui/mail_alert_api.go` (`sentence`)
  - `internal/db/queries/mail_alert.sql`

**Interfaces:**
- Consumes:
  - Task 1's `Watch`, `Ledger`, `Row`.
  - Plan 1's `Ask(x Context, t Text, ex []Example, sentence string) (decide.Question, string)`,
    `Examples(tune []Marked, m Mail, k int) []Marked`, `WithArm`, `Decider`, and the
    `memoryArmLookup` and `documentArmLookup` that move from `cmd/aura/mail_alert_arms.go`.
- Produces:
  - `Watch` gains `Decide Decider`, `Settings SettingsStore`, `Memory, Documents ArmLookup`.
  - `SettingsStore.Get(ctx, identityID) (Settings, error)`, with
    `Settings{Sentence string; Memory, Documents bool; Threshold float64}`.
  - `Ledger` gains `Pool(ctx, identityID string, since time.Time) ([]Marked, error)`,
    `TakeModelCall(ctx, identityID string, day time.Time) (bool, error)` (the cap counts every
    call started, answered or not: ruling 7, 2026-12-18),
    `MarkTagged(ctx, identityID string, keys []Key) error`, and
    `DropUnjudged(ctx, identityID string, before time.Time) (int, error)`.

- [ ] **Step 1: Failing tests.**
  - `TestJudgeAsksWithExamplesAndSentence`: the state carries 6 pool examples chosen by `Examples`.
    The sentence goes in the instructions, the mail in the state.
  - `TestJudgeAlertsAtTheIdentityThreshold`: 0.49 gives `quiet` and 0.5 gives `alerted`, with the
    default threshold.
  - `TestJudgeFailureLeavesMailUnjudged`: a decide error gives `unjudged`, never `quiet`. The next
    tick asks again.
  - `TestUnjudgedPastTwoDaysIsDropped`.
  - `TestCapHandsOverToBaseline`: the 201st call of the identity's day gives `baseline_cap`, with
    the baseline's verdict.
  - `TestReasonFallsBackWhenNoFactHolds`: the reason is "secondo il tuo criterio" with a sentence,
    "simile alle mail che hai segnato" without.
  - `TestRouteOffUsesBaseline`: a nil `Decide` falls back to the baseline, as in Task 1.
  - `TestArmsOffSendNothing`: both arms are off by default, and the lookups are never called.
  - `TestArmsOnShareOneCall`: one decide call per mail, each arm capped at 600 runes.
  - `TestTickStopsAskingBeforeBudget`: with a ctx deadline 20 s away, no new decide call starts.
    The rest wait as `unjudged`. This pins Review Focus 4.
  - `TestPoolMarks`:
    - feedback beats the tag, which beats "not alerted = no";
    - alerted rows with neither have no mark;
    - the daily tag pass runs once per 24 h and inserts tagged mail unseen by the ledger, with its
      text.

- [ ] **Step 2: Run them.**
  `go test -race -count=1 -run 'TestJudge|TestUnjudged|TestCap|TestReason|TestRouteOff|TestArms|TestTickStops|TestPool' ./internal/mailalert/`
  must FAIL.

- [ ] **Step 3: Implement `judge.go` and `pool.go`; wire them into `tick.go`.**
  - The day's cap counts ledger rows with a probability since local midnight in the identity's zone.
  - The tag pass uses plan 1's `Tagged(ctx, c, "avviso", now-60d, now)`.

- [ ] **Step 4: Serve.**
  - The decider is built per tick from `settings.DecideRoute`, as `openDecider` does. A route that
    is off gives a nil `Decide`.
  - `PUT /api/mail-alert` accepts `sentence`. It is trimmed and refused above 300 runes with 400.
  - Tests: `TestMailAlertSentenceTooLongIs400`, `TestMailAlertSentenceRoundTrips` (Go → jsonb/text →
    Go, including an accented and an emoji sentence at exactly 300 runes).

- [ ] **Step 5: Run every new test by name.** All PASS.

- [ ] **Step 6: Commit:** "Judge important mail with the decision model and the person's examples".

- [ ] **Step 7: VM E2E.**
  1. Deploy.
  2. Set the operator's measured sentence through the API.
  3. Send two `[aura-misura]` mails:
     - one in the shape of a tagged correspondent's mail (expected: alert, with a probability in the
       ledger);
     - one a routine notice from a new address (expected: quiet).
  4. Check the decide calls in the ledger against the cap counter.
  5. Delete both test mails, update the verification file, and **stop for the operator.**

### Task 3: "Utile" and "Non utile", and the threshold from the answers

**Files:**
- Create:
  - `internal/mailalert/retune.go` and `retune_test.go`
  - `internal/channels/telegram/alert_feedback.go` and `alert_feedback_test.go`
  - a migration adding `buttons jsonb` to `aura.pending_notifications`
- Modify:
  - `internal/cron/handlers/handler.go` (`Button`, `Job.Offer`)
  - `internal/cron/dispatch.go` and `dispatch_record.go` (keep the offered buttons beside the told
    notice)
  - `internal/cron/deliver.go`, `deliver_recipients.go`, and the pending notification insert and
    sweep
  - `internal/channels/registry.go` (`ButtonDeliverer`)
  - `internal/channels/telegram/bot_dispatch.go` (register the handler)
  - `internal/channels/telegram/deliver.go` and `deliver_account.go`
  - `internal/mailalert/notice.go` and `tick.go`
  - `cmd/aura/serve_mail_alert.go` (the feedback port)

**Interfaces:**
- Produces:
  - `handlers.Button{Text, Data string}` and `Job.Offer func([]Button)`.
  - `cron.NoticeButton{Text, Data string}`.
  - `channels.ButtonDeliverer`, with
    `DeliverButtons(ctx, identityID string, telegramUserID int64, text string, buttons []Button) (bool, error)`.
    A `telegramUserID` of 0 means the account seen last.
- Produces: in Telegram, `mailAlertFeedback` with
  `Answer(ctx context.Context, identityID string, account, messageID string, useful bool) error`.
- Callback data: `alertCallbackUnique = "aura_alert"`, then `ma|<ledger short id>|y` or `|n`.
  - The short id is a per-row `bigint GENERATED ALWAYS AS IDENTITY` column, `ref`, added to the
    ledger in this task's migration.
  - The data must fit `callbackData`'s 64-byte cap. Reuse its check.
- Produces: `mailalert.Retune(points []Scored) (threshold float64, ok bool)`, with
  `ok` false below 5 yes or 5 no.

- [ ] **Step 1: Failing tests.**
  - `TestOfferedButtonsSurviveQuietHours`: a deferred notice's pending row keeps its buttons, and the
    sweep delivers text plus buttons.
  - `TestChannelWithoutButtonsGetsText`: the cockpit route delivers the text alone.
  - `TestAlertButtonsRecordFeedback`: "Non utile" sets `feedback='not_useful'` and the toast says
    "Grazie, ne terrò conto". A second press of "Utile" overwrites it.
  - `TestAlertButtonOfAnotherIdentityChangesNothing`: a ref owned by another identity, or not
    found, answers a toast and writes nothing. This pins Review Focus 2.
  - `TestAlertCallbackDataFitsTelegram`: the largest bigint ref still fits.
  - `TestRetuneNeedsBothMarks`, and `TestRetuneUsesSweepOptimum` (the same points as plan 1's
    `Sweep` test give the same threshold).
  - `TestTickRetunesAndRecordsThreshold`.

- [ ] **Step 2: Run them** by name in `./internal/cron/...`, `./internal/channels/...` and
  `./internal/mailalert/`. They must FAIL.

- [ ] **Step 3: Implement.**
  - The dispatcher keeps the offered buttons next to the told notice, and passes them to
    `deliverToOrigin`, the pending insert and the sweep.
  - Telegram sends the inline keyboard, and registers the `aura_alert` handler, which resolves the
    chat's linked identity the way `onCallback` does (`requireLinkedCallback`, `hitlScope`).
  - The tick calls `Retune` on the ledger's scored points and saves a changed threshold.

- [ ] **Step 4: Run every new test by name,** plus the existing deliver, sweep and callback tests of
  the touched files by name. All PASS.

- [ ] **Step 5: Commit:** "Let the person answer an alert, and tune the threshold from the answers".

- [ ] **Step 6: VM E2E.**
  1. Deploy.
  2. Send an `[aura-misura]` mail that alerts. Press "Non utile" on Telegram, and check the ledger
     row.
  3. Press "Utile" and check it again.
  4. Delete the test mail, update the verification file, and **stop for the operator.**
  The deferred alert with its buttons is checked live in Task 3b, once quiet hours can be set.

### Task 3b: "Non disturbare" per person, in Impostazioni

Added 2026-12-18 by the operator's choice: quiet hours were one env var for the whole appliance
(`AURA_SCHEDULER_QUIET_HOURS`, off on the lab VM) and could not be set in the cockpit. They become a
per-person setting in Impostazioni, and the env var is removed.

**Files:**
- Create:
  - a migration adding `aura.identity_quiet_hours (identity_id uuid primary key, start_min int,
    end_min int, updated_at timestamptz)`, with RLS as migration 0153 does
  - `internal/cron/quiet_hours.go` and `quiet_hours_test.go` (the window, moved out of
    `scheduler.go`)
  - `internal/agui/quiet_hours_api.go` and `quiet_hours_api_test.go`
  - `web/src/settings/notifications/QuietHoursSection.tsx` and its `__tests__` spec
- Modify:
  - `internal/cron/dispatch.go`, `dispatch_deps.go` (`QuietHours`/`QuietHoursEnd` take the task's
    identity as well as its zone), `scheduler.go` (the env read goes)
  - `cmd/aura/serve_dispatch.go` (the predicate reads the identity's row, hot, on every dispatch)
  - `compose.yaml`, `.env.example` (the variable goes)
  - the Impostazioni page that hosts the Telegram push recipients section (mount the new section
    beside it), and `web/src/i18n` resources (it and en)

**Interfaces:**
- `GET /api/quiet-hours` → `{"start":"22:00","end":"07:00"}`, or `{}` when off.
- `PUT /api/quiet-hours` with the same body; `{}` turns them off. A malformed time, or start equal
  to end, is 400 `quiet_hours_invalid`.
- `QuietHours func(identityID, tz string) bool` and
  `QuietHoursEnd func(identityID, tz string) (time.Time, bool)`.

- [ ] **Step 1: Failing tests.**
  - `TestQuietWindowWrapsMidnight` (22:00-07:00 is quiet at 23:30 and 06:59, not at 07:00), moved
    from the scheduler's own window tests.
  - `TestQuietHoursAreThePersonsOwn`: identity A's window defers A's notice and not B's.
  - `TestQuietHoursReadFailureDelivers`: a read error delivers now and logs, as a malformed window
    did (a notice is never lost).
  - `TestDestructiveNoticeIgnoresQuietHours`, kept from the existing dispatch tests.
  - `TestQuietHoursAPIRoundTrip` and `TestQuietHoursAPIRejects` (25:00, "7", start = end).
  - The section (vitest on Windows, this spec file only): two time fields and an "off" switch,
    labelled and keyboard-reachable, at or above the readability tokens. It reads and writes the
    API.
- [ ] **Step 2: Run them** by name. They must FAIL.
- [ ] **Step 3: Implement.** No boot snapshot: the dispatcher reads the row each time. A grep for
  `AURA_SCHEDULER_QUIET_HOURS` returns nothing at the end.
- [ ] **Step 4: Run every new test by name**, plus the existing dispatch, deliver and sweep tests of
  the touched files by name, and lint and typecheck on the touched web files. All PASS.
- [ ] **Step 5: Commit:** "Let each person set their own quiet hours in Impostazioni".
- [ ] **Step 6: VM E2E with Claude in Chrome on the operator's cockpit.**
  1. Deploy. Set "Non disturbare" to a window that started a minute ago and ends in 15 minutes (the
     deferral stores the window's end when it defers).
  2. Send an `[aura-misura]` mail that alerts: no Telegram message while the window lasts.
  3. When the window ends, the alert arrives with its "Utile" / "Non utile" buttons, and a press
     still records feedback.
  4. Turn quiet hours off, delete the test mail, update the verification file, and **stop for the
     operator.**

### Task 4: Failures: re-authorization, unreachable, one alarm

**Files:**
- Modify: `internal/mailalert/tick.go`, `internal/mailalert/ledger.go`, and the settings table (a
  `failing_since timestamptz` and an `alarmed_accounts text[]`), by a migration
- Test: `internal/mailalert/failure_test.go`

**Interfaces:**
- Consumes: plan 1's `AccountError{Kind}` from `eachAccount`, and `decide.ErrorClass`.
- Produces: `Outcome.Notice` lines "Riautorizza l'account <kind> in Posta: non riesco a leggerlo",
  and "Non riesco a leggere la posta da un'ora", or "… a chiedere al modello da un'ora".

- [ ] **Step 1: Failing tests.**
  - `TestReauthAccountNamedOnceOthersStillAlert`. This pins Review Focus 5.
  - `TestUnreachableIsTransientThenOneAlarmAfterAnHour`: the tick returns a transient error, so the
    scheduler does not count it. Exactly one alarm comes at ≥1 h, none before, none twice.
  - `TestRecoveryClearsTheAlarm`: the next good tick resets `failing_since`, and a later failure can
    alarm again.
  - `TestAccountBackFromReauthCanBeNamedAgain`.

- [ ] **Step 2: Run them** with
  `go test -race -count=1 -run 'TestReauth|TestUnreachable|TestRecovery|TestAccountBack' ./internal/mailalert/`.
  They must FAIL.

- [ ] **Step 3: Implement.** The hour is `failingAlarmAfter = time.Hour`, moved, not imported. The
  transient error uses the scheduler's own transient marker, as `pim_watch` returns it.

- [ ] **Step 4: Run them.** PASS.

- [ ] **Step 5: Commit:** "Say once when the mail or the model cannot be reached".

- [ ] **Step 6: VM E2E.**
  1. Deploy.
  2. Stop the Gofer container for 65 minutes. Expect one alarm on Telegram, and no alert storm when
     it returns.
  3. Restart it, and check that the backlog of the outage is judged and alerted with its age.
  4. Update the verification file and **stop for the operator.**

### Task 5: Impostazioni → Posta e calendario, and the live week

**Files:**
- Create: `web/src/settings/mail/MailAlertSection.tsx` and
  `web/src/settings/mail/__tests__/MailAlertSection.test.tsx`
- Modify:
  - `web/src/settings/mail/MailAccountsSection.tsx` (mount the section)
  - `web/src/i18n/resources.settings.mail.ts` (it and en)
  - `internal/agui/mail_alert_api.go` and `cmd/aura/serve_mail_alert.go` (`memory`, `documents`)
  - `prd.md` §15 (the alerts are live; `cloud_decide` is superseded)
  - the spec's Status line

**Interfaces:**
- Consumes: `GET/PUT /api/mail-alert` with `{enabled, sentence, memory, documents}`.

- [ ] **Step 1: Failing tests (vitest on Windows, this spec file only).**
  - The switch reads and writes `enabled`.
  - The consent line under the switch names what is sent: sender, subject, the first 600
    characters, and to which route.
  - The textarea "Avvisami per…" counts to 300 and refuses more. Its placeholder is the operator's
    measured sentence.
  - The two arm switches are off by default, and each says what it sends.
  - Every control is reachable by keyboard and labelled. Text sizes stay at or above the
    readability tokens (no `text-[0.6875rem]`).
- [ ] **Step 2: Run** `npx vitest run src/settings/mail/__tests__/MailAlertSection.test.tsx`. It
  must FAIL.
- [ ] **Step 3: Implement the section** with the existing settings primitives of
  `MailAccountsSection.tsx`. Add the Go side for `memory` and `documents`, with
  `TestMailAlertArmsRoundTrip`.
- [ ] **Step 4: Run the spec file and the Go test by name.** PASS. Then run lint and typecheck on
  the touched web files.
- [ ] **Step 5: Commit:** "Switch the important-mail alerts on in Impostazioni".
- [ ] **Step 6: VM E2E with Claude in Chrome on the operator's cockpit.**
  1. Turn the switch off and on.
  2. Edit the sentence.
  3. Check that the Telegram alert follows.
  4. The live week starts: the operator marks any wrong or missing alert with the buttons or the
     `avviso` tag.
  5. Write the PRD and spec amendments with the week's measured numbers when it ends.
  6. Push once, from WSL, with the recipe in CLAUDE.md, and check that every CI run on the pushed SHA
     is green.
