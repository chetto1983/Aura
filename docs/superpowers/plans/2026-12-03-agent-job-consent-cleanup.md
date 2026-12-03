# Scheduled agent_jobs after the consent: upgrade notice, CLI refusal, old machinery out. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the consent work that plan 1 left open, in four live-checked steps:
- **The upgrade notice.** An operator whose agent_jobs were paused by the upgrade is told once, per task.
- **The CLI.** `aura task schedule --kind agent_job` is refused with a clear message.
- **The old machinery.** The unreachable agent_job park code is deleted with its tests.

**Architecture:**
- **A one-time, data-idempotent upgrade pass** runs at `aura serve` start, after the dispatcher is wired. It sends the notice and records a new `upgrade_notified` consent event, and it closes the creation pauses left open by migration 0166.
- **The CLI** refuses `agent_job` the way it already refuses `message` (`cmd/aura/task.go:101-105`). After that nothing creates a non-message `pending_approval` task, so the approve verb goes with the park machinery.
- **The deletion** follows the read-only inventory of 2026-12-03, summarized under "Decisions".

**Tech Stack:** Go 1.27.4, Postgres 18 with sqlc v1.31.1, React with react-i18next (the board button).

**Spec:** [docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md](../specs/2026-12-01-scheduled-task-trial-consent-design.md), §Upgrade, §CLI, §Deleted, as narrowed by the operator on 2026-12-03 ("io farei 1,3,4"). These are dropped: [Aggiungi al task], goal edits that suspend, approve from the board, pause expiry, the job-context prompt line, and the trial send stopping at a draft. Task 1 records the narrowing in the spec first.

**Plan 1** ([2026-12-01-trial-consent-core.md](2026-12-01-trial-consent-core.md)) is closed. Its verdict is in `docs/superpowers/verification/2026-12-01-trial-consent-core.md`.

## Global Constraints

- **E2E on the VM at every step (operator rule, 2026-12-01).** A task closes only after its own E2E on the lab VM:
  1. push;
  2. "Publish Aura edge image" is green on the pushed SHA;
  3. the VM is updated (the operator authorized Claude to press "Aggiorna subito" in the operator's signed-in cockpit);
  4. `/healthz` `build_commit` equals the SHA;
  5. the behaviour is driven for real;
  6. `docs/superpowers/verification/2026-12-NN-agent-job-consent-cleanup.md` is updated.
- **Stop after every task.** After a task's E2E the controller reports and waits for the operator's go.
- **Shell.** `GO '<cmd>'` means `wsl -e bash -lc 'cd /mnt/d/Aura && export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH" GODEBUG=goindex=0 && <cmd>'`. Do not set `GOTOOLCHAIN=local`. Never run Go, Python, node or an `.exe` on the Windows host, and that includes Git Bash's `python3`.
- **Tests per task.** Run only the task's own tests, as `GO 'go test -race -count=1 -run "<names>" ./<pkg>/'`. `db_integration` tests run against the disposable `aura_cov` (`scripts/lib/disposable_stack.sh`), never the live `aura` DB.
- **Commit and push** from WSL with the `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks` prefix, using pathspec commits. Never `--no-verify`, never amend. Push to GitHub only. The GitLab copy is not checked (operator, 2026-12-03).
- **Migrations.** Take the number from `ls internal/db/migrations | tail -1` at landing; 0169 is the head on 2026-12-03. Every migration has its `.down.sql`.
- **sqlc.** Run `GO 'make sqlc'` and commit the generated diff.
- **Files.** None goes above 600 LOC. `cmd/aura/task.go` is 572 lines: Task 2 only removes from it.
- **Language.** Text the model reads (tool answers) is in English. Operator-facing notice text is Italian, and cockpit strings use it/en i18n keys.
- **Deleting.** Each deleted symbol is confirmed by a `git grep` over its callers at the time, not from this plan's list. Every commit body names the tests it deletes or rewrites, and why.
- **On the VM:**
  - writes are tagged `[aura-misura]` and deleted afterwards;
  - Claude approves only its own test cards;
  - database reads run `BEGIN TRANSACTION READ ONLY … ROLLBACK`;
  - `/opt/aura/.env` is never read.
- **Implementer self-test** before each commit:
  - fail closed on any error;
  - boundary inputs;
  - two processes or two boots racing;
  - a restart between the send and the record.

## Review Focus

1. **A task the operator already cancelled or recreated** before the notice ran gets no notice. Only a task still `paused` with reason `consent` is told (Task 1: `TestTheUpgradeNoticeSkipsATaskNoLongerPausedForConsent`).
2. **A second boot sends nothing.** A restart between the send and the record sends at most one duplicate (Task 1: `TestTheUpgradeNoticeIsSentOncePerTask`).
3. **A task with route `none`, or an identity that is the `local` sentinel** (0166 wrote it no event): the pass never loops on it and never fails the boot (Task 1: `TestTheUpgradeNoticeNeverBlocksTheBoot`).
4. **A creation card from before the upgrade, accepted after the cleanup,** creates nothing and answers the model in English (Task 3: `TestAStaleCreationCardCreatesNothing`).
5. **A scheduled message is still reviewed and sent** after both deletions (Tasks 3-4: the existing `cmd/aura/message_review_continuation_integration_test.go` and `serve_scheduled_message_integration_test.go`, run unchanged, plus the live E2E).

## Decisions taken while writing this plan

- **The pass runs at start, not as a sweep.** It is idempotent by its data:
  - a notice is owed while a task has an `upgraded_paused` event, no `upgrade_notified` event, and is still `paused`/`consent`;
  - a stale pause is closed while it is open.

  It runs in its own goroutine with a bounded context, so a failure is logged and never stops `serve`. Send, then record: a crash in between costs one duplicate notice, which is better than a lost one.
- **The notice text** (Italian, one per task), with `<goal>` cut to the existing task-summary length:
  `Il task «<goal>» è fermo dall'aggiornamento di Aura: ora un task programmato fa solo le azioni che approvi sulla sua card. Per riattivarlo chiedi ad Aura in chat di programmarlo di nuovo, poi annulla questo.`
- **The notice rides the dispatcher's own delivery:** `deliverToOrigin` first, then `Notifier.Notify` on the task's route. A failed delivery queues like a run's, with a NULL `run_id` (allowed since 0105). On route `none` with no origin conversation, the event is recorded with nothing sent.
- **Stale creation pauses** are `scheduled_task_approval` pauses of agent_jobs that 0166 cancelled. They close through `Runner.ExpireApprovalPause` (`runner_expire_approval.go:30`) with the English answer:
  `This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again.`
  - **Why not wait for the TTL sweep:** its answer ("approval expired before a decision was made") says nothing about why, and an accept pressed before then would reach the resume decision Task 3 deletes.
  - **After Task 3,** that `ExpireApprovalPause` half stays: an appliance jumping from before 0166 to this plan's last SHA still needs it.
- **The approve verb goes in Task 2, not Task 3.** After the CLI refusal nothing makes a non-message `pending_approval` row: CLI reminders and backups are Safe and never bumped, since the CLI writes schedule kinds `cron`/`at`/`every` only. A message is approved from its draft card, and today's board button on a message answers 409. So `aura task approve`, `POST /api/governance/scheduler/{id}/approve`, `ApproveTask`/`ApproveTaskRow`, `useApproveTask` and the board button are dead. Leaving them dark would break CLAUDE.md, so they go with the refusal.
- **The inventory** (read-only, 2026-12-03). A message parks a `message_draft` pause (`tools/task_message.go:140-185`), never `scheduled_task_approval`, so the whole `scheduled_task_approval` chain is agent_job-only:
  - **Runner (Task 3):**
    - `scheduledTaskDecision`, `scheduledApprovalContext`, `scheduledApprovalAnswer`, `errScheduledTaskRequiresTx`, and the scheduled branch of `operatorResumeClaim` (`runner/scheduled_task_resume.go`; callers at `runner_resume.go:264`, `resume_committer.go:150,319`, `interfaces.go:112`, `tool_approval_resume.go:112`);
    - `ResolveChatTaskApproval` (`queries/chat_task_approval.sql`, the whole file);
    - `MintApprovalPause` (`runner_mint_approval.go`);
    - `tools/task_approval.go` (`ApprovalQuestion`, `ApprovalReminderQuestion` and helpers);
    - the `approvaltext` `derive`/`deriveScheduled*` creation-card text and its `ScheduledKey` rendering, plus the web i18n key.
  - **Scheduler and channels (Task 4):**
    - `internal/cron/deliver_approval.go` (`sweepApprovalReminders`, `approvalMintGrace`, `pushApproval`, `ApprovalReminderStore`, `ApprovalPauseEnsurer`, `ApprovalChannel`);
    - the queries `ListDuePendingApprovalReminders` and `MarkApprovalReminded`;
    - `approvalPauseEnsurer`/`EnsureApprovalPause`/`messageReviewPause` (`cmd/aura/serve_scheduled_approval.go`), keeping `lapsedPauseCloser`, `lapsedMessages`, `approvalPauseExpirer` and `cancelledApprovalAnswer`;
    - `DeliverApproval`, `DeliverApprovalToTelegramAccount`, `sendApproval`, `approvalPromptText` and `shortTelegramTaskID` (keeping `approvalPushMarkup`, which the in-turn relay uses);
    - the column `approval_reminded_at`;
    - `AURA_SCHEDULER_APPROVAL_REMINDER_SEC` and `AURA_SCHEDULER_APPROVAL_GRACE_SEC` (`compose.yaml:218-219`).
  - **Kept:**
    - `deliver_lapsed.go`, which the message lapse still uses;
    - the board's `pending_approval` badge, which a message shows;
    - `ListLapsedApprovals`/`ExpireLapsedApproval`, minus the dropped column.

## File structure

| File | Task | Responsibility |
|---|---|---|
| `docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md` | 1 | dated paragraph recording the operator's narrowing |
| `internal/db/migrations/NNNN_consent_upgrade_notified.{up,down}.sql` | 1 | events `kind` CHECK gains `upgrade_notified` |
| `internal/db/queries/scheduler_task_consents.sql` | 1 | `ListOwedUpgradeNotices`, `InsertUpgradeNotified` |
| `internal/cron/upgrade_notice.go` | 1 | `(*Dispatch).NotifyConsentUpgrade(ctx) (int, error)` |
| `cmd/aura/serve_consent_upgrade.go` | 1 | the start-time pass: notices plus stale-pause closing |
| `cmd/aura/task.go` | 2 | refuse `agent_job`; drop `approve` and the pending branch |
| `internal/agui/governance_write_scheduler.go`, `governance_seam.go` | 2 | drop the approve route |
| `web/src/governance/{SchedulerBoard.tsx,useSchedulerMutations.ts,governanceApi.ts}` | 2 | drop the button and the hook |
| `internal/runner/*`, `internal/agent/tools/task_approval.go`, `internal/approvaltext/*` | 3 | delete the creation-card chain |
| `internal/cron/deliver_approval.go`, `internal/channels/**`, `cmd/aura/serve_scheduled_approval.go`, `serve_dispatch.go`, `compose.yaml` | 4 | delete the reminder sweep and the push |
| `internal/db/migrations/NNNN_drop_approval_reminded_at.{up,down}.sql` | 4 | drop the column |

---

### Task 1: The upgrade notice and the stale creation pauses

**Files:** the Task 1 rows above. **Test:** `internal/cron/upgrade_notice_test.go`, `internal/cron/upgrade_notice_integration_test.go` (`db_integration`), `cmd/aura/serve_consent_upgrade_test.go`.

**Interfaces:**
- Consumes: the `upgraded_paused` events and `paused_reason='consent'` from 0166; `Runner.ExpireApprovalPause(ctx, conversationID, taskID, answer string) (cron.PauseClosed, error)`.
- Produces: the consent event kind `upgrade_notified` (source `upgrade`, actor `aura`); `(*cron.Dispatch).NotifyConsentUpgrade(ctx context.Context) (notified int, err error)`.

- [ ] **Step 1: Spec paragraph first.** Add a dated bold paragraph, "Narrowed 2026-12-03 (operator: "io farei 1,3,4")", after the 2026-12-03 "there is no trial" paragraph. It records:
  - the CLI refuses agent_job instead of taking `--tools`;
  - there is no re-approval, so approve goes;
  - the notice text above replaces "ask Aura in chat to do it once";
  - the dropped items.

  Commit it alone (`docs(spec): …`).
- [ ] **Step 2: Failing tests.**
  - `TestTheUpgradeNoticeIsSentOncePerTask` (`db_integration`): two paused tasks with `upgraded_paused`. The first call sends 2 and records 2 `upgrade_notified`; a second call sends 0.
  - `TestTheUpgradeNoticeSkipsATaskNoLongerPausedForConsent`: tasks that are cancelled, active, or paused for `operator` get nothing.
  - `TestTheUpgradeNoticeNamesTheGoalAndTheWayBack`: the text equals the Italian notice above, with the goal cut.
  - `TestTheUpgradeNoticeNeverBlocksTheBoot`: a delivery error and route `none` are each logged and recorded or retried, and the pass returns.
  - `TestTheStaleCreationPauseIsClosedWithItsReason`: a cancelled agent_job with an open `scheduled_task_approval` pause is closed with the English answer above; a second pass closes nothing.
- [ ] **Step 3: Run them.** `GO 'go test -race -count=1 -run "TestTheUpgradeNotice|TestTheStaleCreationPause" ./internal/cron/ ./cmd/aura/'`. Expected: FAIL (undefined).
- [ ] **Step 4: Implement.**
  - the migration (next number) and its `.down.sql`, which removes the kind after deleting those events;
  - the two queries, then `make sqlc`;
  - `NotifyConsentUpgrade`;
  - the start-time pass in `serve_consent_upgrade.go`, wired in `serve` after the dispatcher and runner exist.
- [ ] **Step 5: Run the task's tests and `internal/cron` in full on `aura_cov`.** Expected: PASS.
- [ ] **Step 6: Commit** (`feat(scheduler): tell the operator once about each task the upgrade paused`).
- [ ] **Step 7: E2E on the VM.**
  - Read-only before: count the tasks with `upgraded_paused` and no `upgrade_notified` that are still paused for `consent`, and count the open `scheduled_task_approval` pauses.
  - Update the VM. Expect one Italian notice per such task on its route (Telegram in the operator's chat), one `upgrade_notified` event each, and no open `scheduled_task_approval` pause.
  - Restart `aura` once; expect no second notice.
  - If the VM has no owed task, seed one `[aura-misura]` agent_job paused for `consent` with an `upgraded_paused` event before the update, and delete it afterwards. This is the one write this task needs; ask the operator first.
  - Write the verification file.

### Task 2: The CLI refuses agent_job, and the approve verb goes

**Files:** the Task 2 rows above, plus their tests (`cmd/aura/task_test.go`, `internal/agui/governance_write_scheduler*_test.go`, `web/src/governance/SchedulerBoard.test.tsx`).

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces: no non-message task is ever `pending_approval`.

- [ ] **Step 1: Failing test.** `TestTaskScheduleRefusesAnAgentJob`: `aura task schedule --kind agent_job --every 60 --args '{"goal":"x"}'` exits `exitUsage`, writes no row, and prints exactly:
  `aura task schedule: kind=agent_job is scheduled from a conversation, where the operator approves its card`
- [ ] **Step 2: Run it.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  - The refusal sits beside the `message` one (`task.go:101-105`).
  - Delete what that leaves dead, grep-confirmed:
    - the `status`/`pending_approval` branch of `taskSchedule` and its "awaiting approval" print;
    - `taskApprove` and the `approve` case and usage text;
    - the `{id}/approve` route, `handleSchedulerApprove`, `ApproveTask` on the seam and the store;
    - the `ApproveTaskRow` query, then `make sqlc`;
    - `approveTask` and `useApproveTask` in the web, and the board's Approve button.
  - Keep `taskList`'s and `taskDoctor`'s `pending_approval` lines: a message shows there.
- [ ] **Step 4: Run tests.** Run the CLI and agui tests for the touched names, then `cmd/aura` and `internal/agui` in full. From `/mnt/d/Aura/web` in WSL, run `./node_modules/.bin/vitest run src/governance`, `npm run typecheck` and the oxlint/prettier checks on the touched files. Expected: PASS.
- [ ] **Step 5: Commit** (`feat(cli): an agent_job is scheduled from a conversation, never from the CLI`). The body names every deleted test.
- [ ] **Step 6: E2E on the VM.**
  - `ssh aura-lab 'docker exec aura aura task schedule --kind agent_job --every 60 --args "{\"goal\":\"[aura-misura]\"}"'` prints the refusal and writes no row (check with a read-only query).
  - `aura task approve x` answers as an unknown verb.
  - The cockpit board shows a `[aura-misura]` message task pending review with no Approve button. Create it through chat, then cancel it.
  - Update the verification file.

### Task 3: The creation-card chain goes (runner, task tool, card text)

**Files:** the Task 3 row above, plus the tests the inventory names:
- `runner_resume_scheduled_approval_test.go`;
- `runner_resume_scheduled_approval_integration_test.go`;
- `runner_mint_approval_test.go`;
- the `approvaltext` presentation tests;
- the `ApprovalQuestion` refs in `tools/*_test.go`.

**Interfaces:**
- Consumes: Task 1's closer (kept).
- Produces: a `scheduled_task_approval` pause is only ever expired, never resolved into a task.

- [ ] **Step 1: Failing test.** `TestAStaleCreationCardCreatesNothing` (runner, `db_integration`): an accept on an open `scheduled_task_approval` pause for a cancelled agent_job leaves the task cancelled, creates no consent row, and answers the model with the Task 1 English text.
- [ ] **Step 2: Run it.** Expected: FAIL or PASS for the wrong reason. Record which in the report.
- [ ] **Step 3: Delete the chain** listed under "Decisions → Runner".
  - The resume path for a `scheduled_task_approval` pause becomes: close it with the Task 1 answer.
  - Keep `ExpireApprovalPause`'s `scheduled_task_approval` half.
  - Delete the tests that pinned the deleted behaviour, named in the commit body.
- [ ] **Step 4: Run tests.** `internal/runner`, `internal/approvaltext` and `internal/agent/tools` in full, plus the `db_integration` runner tier on `aura_cov`, plus the two message integration tests from Review Focus 5. Expected: PASS.
- [ ] **Step 5: Commit** (`refactor(runner): an agent_job creation card no longer exists`).
- [ ] **Step 6: E2E on the VM.**
  - In a fresh cockpit chat, ask for a `[aura-misura]` scheduled message to the operator's own address. The draft card appears; accept it; "run now" delivers it.
  - Ask for a `[aura-misura]` agent_job; its consent card appears and creates the task.
  - Cancel both, and confirm the scheduler logs carry no error.
  - Update the verification file.

### Task 4: The reminder sweep, the Telegram push and `approval_reminded_at` go

**Files:** the Task 4 rows above, plus:
- `deliver_approval_test.go`;
- `store_approval_test.go` `TestListDueApprovalReminders_FiltersAndThrottle`;
- the fakes in `dispatch_fakes_test.go` and `store_fake_test.go`;
- `deliver_recipients_test.go` refs;
- `ensure_approval_pause_test.go`;
- the telegram and channels registry tests that use `DeliverApproval`.

**Interfaces:**
- Consumes: nothing new.
- Produces: no env knob, column or sweep for agent_job approval reminders.

- [ ] **Step 1: Confirm the callers.** `git grep` each symbol below. Any caller outside the list stops the task and goes to the controller. A test that only asserts the code's absence is not written: the proof is the message tests and the live run.
- [ ] **Step 2: Delete** what "Decisions → Scheduler and channels" lists.
  - The migration (next number) drops `approval_reminded_at`; its `.down.sql` restores it as 0051 made it.
  - `ListLapsedApprovals` and `taskFromRow` lose the column, then `make sqlc`.
  - The two env vars leave `compose.yaml` and any `.env.example` line.
- [ ] **Step 3: Run tests.** `internal/cron`, `internal/channels/...` and `cmd/aura` in full, the `db_integration` cron tier on `aura_cov`, the two message integration tests, and `TestDBMigrateCLIWorksBeforeRuntimeRegistrySchema`. Expected: PASS.
- [ ] **Step 4: Commit** (`refactor(scheduler): the agent_job approval reminder and its push go`).
- [ ] **Step 5: E2E on the VM.**
  - After the update, `docker compose config` on the VM no longer shows the two env vars.
  - A read-only query shows the column gone and the migration head at the new number.
  - A `[aura-misura]` scheduled message is still reviewed, sent and cancelled as in Task 3. A message left unreviewed past its run time still lapses with its notice; use a one-shot `at` two minutes ahead, then wait.
  - Write the plan's verdict in the verification file.

## After this plan

- Gofer's send tools enter `consent.outboundFields` before Gofer is re-enabled on the VM. That work belongs to the Gofer session.
- The ledger minors from plan 1 are fixed on touch.
