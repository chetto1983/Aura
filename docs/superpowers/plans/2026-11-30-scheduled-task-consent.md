# Scheduled tasks run on a consent approved at creation. Implementation plan

> **Superseded on 2026-12-01, never executed.** After the measurement in `docs/superpowers/verification/2026-12-01-scheduled-tasks-measured.md`, the operator chose a trial-based design: `docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md`. Do not execute this plan.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An `agent_job` carries the `(tool, action)` subjects it may use, with an ask-first subset. One card approves the subjects with the goal. Each run is a real chat turn in its own conversation. A call outside the consent is refused. An ask-first call parks with the chat's card for 24 h, with one Telegram push. The creation sweep, the reminders, the lapse and the `agentjob.go` loop are deleted.

**Architecture:**
- **The consent.** A value type in a new package `internal/taskconsent`, stored on the task row.
- **The gateway.** It reads the consent from the run's context on every profile, ahead of the Strict gate.
- **The runner** recognises a run turn by the conversation's link to its task. It loads the task's current consent on every turn, narrows the roster to it, and shares one step budget across the run's turns.
- **The scheduler** opens a conversation per run and starts the turn through the cockpit's detached-run registry. It settles the run when a run turn ends with no open pause.
- **Parking, cards, answers and continuation** are the unified-approval mechanism. Three gaps are filled: a per-pause window, a server-side continuation after any answer, and a Telegram push that renders a parked card.

**Tech Stack:** Go 1.27.4, PostgreSQL + sqlc v1.31.1 + golang-migrate, pgx, React + Vitest cockpit (react-i18next), telebot.

**Spec:** [docs/superpowers/specs/2026-11-30-scheduled-task-consent-design.md](../specs/2026-11-30-scheduled-task-consent-design.md) at `8a5192bc5`, including "Decisions after the builder check" rulings 1-12, which override the earlier lines they contradict.

**Evidence** (read-only recon with file:line, 2026-11-30): `.superpowers/sdd/2026-11-27-unified-tool-approval/task-17-recon.md` and `task-17-recon-2.md`. Line numbers there were read at `3b98351cb`; re-read before editing.

**When this plan runs:** after the unified-approval plan's Tasks 15-16 and its Phase 2 final review. Both plans edit `internal/agent/llm_agent_approval.go`, `internal/gateway/review.go` and `internal/agent/tools/task*.go`. That plan's Task 17 is closed by a commit adding `## Phase 3 ruling (2026-11-30)` to `docs/superpowers/specs/2026-11-27-unified-tool-approval-design.md`. The commit names this spec and plan, and lands before Task 1 here.

## Global Constraints

**Git**
- Stay on `master`, with one atomic commit per task.
- A commit step is `git add -- <paths> && GODEBUG=goindex=0 git commit -m "<msg>" -- <paths>`, run from WSL. Never stage a path outside the task's list. Never amend, never `--no-verify`.
- Push only in Task 13, with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks push origin master`, saving the full log to a file. Green means every CI job on the pushed SHA.

**Migrations**
- Numbers are taken at landing: `ls internal/db/migrations/ | tail -1` + 1, never copied from this plan (0164 on 2026-11-30).
- Task 13 re-checks them against `origin/master` before pushing.

**Code rules**
- No file over 600 lines, tests included (`scripts/check-file-size.sh`). Near the cap: `internal/runner/runner.go` 501, `internal/cron/dispatch.go` 499, `internal/channels/telegram/hitl.go` 480, `internal/agent/tools/task.go` 450. Split on touch into `<name>_<concern>.go`.
- Refactor on touch. Dead code goes in the task that makes it dead. A grep over callers confirms every deletion, never this list alone.
- Model-facing texts are English. Cockpit and Telegram texts keep it/en parity through `approvaltext` keys and react-i18next.
- Env vars follow `AURA_<DOMAIN>_<UNIT>`. Each new one goes in `.env.example`. The only new knob is `AURA_SCHEDULER_RUN_APPROVAL_WINDOW_SEC` (default 86400, `<=0` invalid → default). Deleted: `AURA_SCHEDULER_APPROVAL_REMINDER_SEC`, `AURA_SCHEDULER_APPROVAL_GRACE_SEC`.

**Values from the spec, verbatim**
- The consent lasts **30 days**.
- The run window is **24 h**.
- **One** Telegram push per parked call, **no reminders**, silent (`disable_notification`) in quiet hours.
- Run cards offer **"once" only**.
- `ask_user` is **not** in a run's roster.
- The lapse text is **"not approved in time"**.
- Upgrade, expiry and edit set `paused_reason` **`consent`** or `pending_approval` as the spec says.

**Commands**
- `GO <cmd>` = `wsl -e bash -lc 'export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH; cd /mnt/d/Aura && <cmd>'`.
- Per task, only the task's own tests: `go test -race -count=1 -run '<names>' ./<touched>/`. Then commit and read the pre-commit hook output.
- No repo-wide sweep per task: pre-push and CI run those (CLAUDE.md Gate 2).
- `DBI <pkgs> -run <re>` = the db_integration tier on the **disposable** stack only (`scripts/lib/disposable_stack.sh`, `CI=true`, `-p 1`, torn down after). Never the live `aura` database, never the VM.
- **Web gates.** `npm run lint`, `npm run typecheck` and `npm run format:check` run in WSL from `/mnt/d/Aura/web`, after `export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH"`, since node is `~/.local/bin/node`.
- **vitest.** It runs on Windows as `node node_modules/vitest/vitest.mjs run <files> --maxWorkers=4` once the win32 bindings are junctioned. Otherwise it runs in WSL, or CI's web-unit job is the proof.
- `web/node_modules` is a Linux install. Never `npm install` in `web/` from Windows.

**Execution rules** (operator's rule, 2026-11-30)
- **Implementer model.** Tasks 2, 4, 6 and 9 get the strongest implementer model.
- **Adversarial self-test before commit.** Every implementer attacks its own code with these cases before committing:
  - fail closed on any error;
  - boundary inputs;
  - Go JSON → jsonb → Go round trips;
  - two answers or two resumes racing;
  - a restart in the middle.
- **Reviews.** One review per task. A fix round opens only for a Critical or Important finding, or for spec ❌.
- **Minors.** A Minor goes to the ledger and is fixed in the next task's commit that touches the same files, or in one sweep in Task 13. It never gets its own review round.
- **Final review.** One whole-branch review before Task 13's push.

**Test and coverage rules**
- Realistic fixtures, `goleak` where the package has it, no skip-as-green (`internal/testenv`).
- Coverage stays ≥85% on the full matrix. `internal/taskconsent` joins `scripts/coverage_package_policy.json` as `{"mode": "target"}`.
- A new package is untracked until its first commit: run `git add -N <dir>` before its gates.
- The production deadcode gate (`scripts/deadcode_production_allowlist.txt`) fails closed both ways. A symbol wired in a later task gets an entry, spelled exactly as the gate prints it, with the reason `wired in Task <N> (scheduled-task consent)`. Task N removes the entry.

## Review Focus

1. **A card accepted after its task was edited, cancelled or its consent expired.** The accepted call is refused with that reason, and nothing runs (spec ruling 1). Tests in Tasks 4 and 10.
2. **The operator types into a run conversation.** The turn still runs on the task's consent: the roster is narrowed and an outside call is refused (ruling 1). Test in Task 4.
3. **The same card answered from Telegram and the cockpit at once, or a cockpit tab resuming while the server continues.** The accepted call runs exactly once (ruling 7). Test in Task 6.
4. **The task is cancelled while a run waits.** The run's pause is closed, the run settles, and no push or continuation follows. Test in Task 9.
5. **A consented tool is gone at run time** (MCP server unmounted, pack removed). The run starts, the missing subject is named once in the run's report, and the other subjects work. Test in Task 4.
6. **Aura restarts while a run waits.** The waiting state, the pause and its window survive, and the lapse still settles the run. Test in Task 9.

---

## Decisions taken while writing this plan

**D1. Where the consent is stored: columns on `aura.scheduler_tasks`.**
- The columns: `consent jsonb NULL` (`{"allow":[{"tool","action"}],"ask":[...]}`), `consent_granted_at timestamptz NULL`, `consent_expires_at timestamptz NULL`, `consent_notified_at timestamptz NULL`.
- An edit clears validity in the same `UPDATE` that changes the goal or cadence (`consent_granted_at` and `consent_expires_at` set to NULL, the list kept: spec ruling 8). A side table would need a second statement for no gain.
- `CHECK`: when `kind='agent_job' AND status='active'`, then `consent IS NOT NULL AND consent_expires_at IS NOT NULL`.

**D2. How a conversation links to its run: columns on `aura.conversations`.**
- `scheduled_task_id uuid NULL REFERENCES aura.scheduler_tasks(id) ON DELETE SET NULL` and `scheduled_run_id uuid NULL`.
- Columns, not metadata: the 0047 trigger guards snapshot-relevant metadata, and the DTO drops metadata.
- Partial index on `(identity_id, scheduled_task_id) WHERE scheduled_task_id IS NOT NULL`.

**D3. The run ledger.**
- `aura.agent_job_runs.status` CHECK gains `awaiting_operator`.
- New columns: `conversation_id uuid NULL`, `steps_used int NOT NULL DEFAULT 0`.
- Heartbeat recovery ignores `awaiting_operator`.
- A partial unique index allows one `awaiting_operator` run per `task_id` (spec ruling 12). The skip-while-waiting rule reads it.

**D4. The window.**
- `aura.paused_states.expires_at timestamptz NULL`.
- `askuser.InsertParams.ExpiresAt *time.Time`.
- The lazy check in `GetByToken` and `ListExpiredPendingApprovals` use `COALESCE(expires_at, created_at + global TTL)`.
- A run turn's park sets `expires_at = now + AURA_SCHEDULER_RUN_APPROVAL_WINDOW_SEC`.

**D5. One push seam.**
- `channels.ApprovalChannel` gains `DeliverCard(ctx context.Context, identityID, token string, card approvaltext.Presentation, silent bool) (delivered bool, err error)`.
- Task 11 deletes `DeliverApproval`, its fixed text and `pushApproval` once creation no longer uses them.

**D6. Starting a run.**
- `cron.RunStarter` is implemented in `cmd/aura` over `agui.Server`'s detached-run registry, so an open cockpit sees the run live:
  ```go
  type RunStarter interface {
      StartRun(ctx context.Context, start RunStart) error
  }
  type RunStart struct{ TaskID, RunID, IdentityID, Title, Goal string }
  ```
- `StartRun` creates the linked conversation (D2) and starts its first turn with the goal as the user message.

**D7. Settling a run.**
- The runner calls `runner.RunTurnObserver` after every turn of a linked conversation, and cron implements it:
  ```go
  type RunTurnObserver interface {
      RunTurnEnded(ctx context.Context, end RunTurnEnd)
  }
  type RunTurnEnd struct{ ConvID, TaskID, RunID string; PauseOpen bool; Steps int; Err error }
  ```
- With `PauseOpen`, the run goes `awaiting_operator`. Otherwise it is completed or failed, and `complete` → `recordOutcome` → `notify` (with the conversation link) → `keep_results` run there.
- `recordToOrigin` is deleted for agent_job.

**D8. Changing a task's tool list:** `task schedule` with an optional `task_id` replaces that task's definition (goal, cadence, tools) when its card is accepted. One card, one transaction. Renewal is a new `task` action `renew`, which parks a card showing the stored list.

**D9. The creation card:** a `CallReviewer` on `TaskTool` for `schedule` and `renew`, presentation key `approval.task.schedule` through `approvaltext.LineCard` (presentation_plugin.go:77). Its it/en text names kind, cadence, first run, goal (160 runes), allowed subjects and ask-first subjects. Messages keep `HostReviewer` (spec non-goal).

**D10. The upgrade and expiry notice:** one scheduler step sends one notice per task with `paused_reason='consent' AND consent_notified_at IS NULL` on the task's notify route, then stamps `consent_notified_at`. The same step serves the upgrade and every later expiry.

## File structure

| File | Responsibility |
|---|---|
| `internal/taskconsent/consent.go` (new) | `Subject`, `Consent`, `Lifetime`, `Validate`, `Allows`, `Asks`, JSON shape |
| `internal/gateway/consent.go` (new) | ctx carrier, and the consent need ahead of the Strict gate |
| `internal/runner/run_turn.go` (new) | run-turn lookup, roster narrowing, shared budget, observer call |
| `internal/runner/continuation.go` (new) | server-side continuation after an answer |
| `internal/askuser/store*.go`, `queries/paused_states.sql` | the per-pause window |
| `internal/channels/deliver.go`, `telegram/deliver_card.go` (new) | `DeliverCard` |
| `internal/cron/run_start.go`, `run_settle.go`, `run_wait.go` (new) | run start, settlement, waiting, lapse, skip |
| `internal/cron/consent_lifecycle.go` (new) | expiry, notice, voiding on edit |
| `internal/agent/tools/task_consent.go`, `task_review.go` (new) | the schedule `tools` field, validation, `CallReviewer`, `renew` |
| `cmd/aura/serve_runs.go` (new) | `RunStarter` and `RunTurnObserver` wiring |
| `web/src/conversations/ScheduledRunsGroup.tsx` (new), scheduler views | sidebar group, consent list on the task card |

## Tasks

### Task 1: The consent type and the schema

**Files:**
- Create:
  - `internal/taskconsent/consent.go` and `consent_test.go`;
  - migration `NNNN_scheduled_task_consent.{up,down}.sql`: D1, D2, D3, D4 columns, `paused_reason` CHECK widened with `consent`, the D1 CHECK added `NOT VALID` (validated in Task 11, after the upgrade).
- Modify: `internal/db/queries/*.sql` for the new columns, plus the `sqlc generate` output.

**Interfaces:**
- Produces:
  ```go
  type Subject struct{ Tool, Action string }
  type Consent struct{ Allow, Ask []Subject; GrantedAt, ExpiresAt time.Time }
  const Lifetime = 30 * 24 * time.Hour
  func (c Consent) Allows(s Subject) bool
  func (c Consent) Asks(s Subject) bool
  func (c Consent) Active(now time.Time) bool
  func Validate(c Consent, known func(Subject) (mutating bool, exists bool)) error
  ```
- `Validate` refuses:
  - an empty `Allow`;
  - an `Ask` not ⊆ `Allow`;
  - an unknown subject;
  - an action on a tool outside `gateway`'s `multiplexedClassifiers`;
  - a missing action on a tool inside it;
  - `Ask` on a non-mutating subject.

  Each refusal is a model-readable English error naming the subject.

- [ ] **Step 1:** Tests in `consent_test.go`:
  - `TestValidateRefusesEachMalformedConsent` (one row per refusal above);
  - `TestAllowsAndAsksMatchExactSubjects` (action compared exactly, empty action only for non-multiplexed tools);
  - `TestActiveEndsAtExpiry` (`Lifetime` = 720 h).

  Migration up/down round trip in the existing migration test.
- [ ] **Step 2:** Run `GO 'go test -race -count=1 ./internal/taskconsent/'`. Expected: FAIL (package missing).
- [ ] **Step 3:** Implement. `git add -N internal/taskconsent`. Add the coverage policy entry.
- [ ] **Step 4:** Run the tests and `DBI ./internal/db/... -run TestMigrations`. Expected: PASS.
- [ ] **Step 5:** Commit "Add the scheduled-task consent and its schema".

### Task 2: The gateway enforces the consent

**Files:**
- Create: `internal/gateway/consent.go` and `consent_test.go`.
- Modify:
  - `internal/gateway/review.go` (`needFor`, `Review`): the consent need ahead of the Strict-only branches;
  - `decide.go` (`Decide` on every profile when a consent is present);
  - the outbound early-return paths (`message_draft.go:29-41`, `review.go:157-159`).

**Interfaces:**
- Produces:
  ```go
  func WithTaskConsent(ctx context.Context, c taskconsent.Consent) context.Context
  func TaskConsentFrom(ctx context.Context) (taskconsent.Consent, bool)
  ```
- The order with a consent on ctx (spec Design + rulings 2-4):
  1. deny policy → denied;
  2. subject not in `Allow` → denied as `outside this task's consent: <tool> <action>`, recorded like `needDeniedByPolicy`;
  3. `server_production` and a gated or ask subject → denied (review.go:104-107 unchanged);
  4. needsPerson subjects (`mail_watch` add_rule/correct) → refused, because a run has no person for them;
  5. subject in `Ask`, or an identity `ask` policy → `Review.Needed`, Options = once only, on every profile;
  6. subject in `Allow` → allowed with no card, Destructive included.
- With no consent on ctx, behaviour is byte-identical to today.

- [ ] **Step 1:** Tests:
  - `TestOutsideConsentIsRefusedOnEveryProfile` (dev, local_trusted, single_user_hardened, server_production);
  - `TestConsentedDestructiveRunsWithoutACard`;
  - `TestAskFirstReviewsOnceOnlyOnNonProductionProfiles`;
  - `TestServerProductionDeniesAskFirstAndConsentedGated`;
  - `TestDenyPolicyBeatsConsent`;
  - `TestAskPolicyMakesAConsentedSubjectAskFirst`;
  - `TestNeedsPersonActionsRefusedInARun`;
  - `TestOutboundSendOutsideAskIsRefused`;
  - `TestNoConsentKeepsTodaysDecisions` (table over the existing decide cases).
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them and the package's existing tests with `-race`. Expected: PASS.
- [ ] **Step 5:** Commit "Refuse a scheduled run's call outside its consent".

### Task 3: The park sources inside a run

**Files:**
- Modify:
  - `internal/agent/llm_agent_approval.go`: with a consent on ctx, the gateway source offers once only;
  - `internal/agent/llm_agent_message_draft.go`: a send to others parks as a draft only when its subject is in `Ask`, and is otherwise refused with the consent text;
  - test files beside them.

**Interfaces:**
- Consumes: `gateway.TaskConsentFrom` (Task 2).
- Tool reviewers (`shell_exec` patterns, `plugin_pack`, `task cancel`) still park inside a run (ruling 3).

- [ ] **Step 1:** Tests:
  - `TestRunDraftParksOnlyForAnAskFirstSend`;
  - `TestRunSendWithoutConsentIsRefusedNotDrafted`;
  - `TestToolReviewerStillParksInARun`;
  - `TestRunGatewayCardOffersOnceOnly`.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them and the `internal/agent` approval tests. Expected: PASS.
- [ ] **Step 5:** Commit "Park a scheduled run's calls only as its consent says".

### Task 4: The runner recognises a run turn

**Files:**
- Create: `internal/runner/run_turn.go` and `run_turn_test.go`.
- Modify:
  - `internal/runner/runner.go` (`turnLocked`, `buildAgent`: per-turn registry and budget). `runner.go` is at 501 lines, so move the build into `run_turn.go` or a new `runner_build.go`;
  - `internal/agent/tools/registry.go`: add `Only`.

**Interfaces:**
- Produces:
  ```go
  type RunConsentSource interface { // implemented by cron's store (Task 8 wiring)
      RunFor(ctx context.Context, convID string) (RunTurn, bool, error)
  }
  type RunTurn struct {
      TaskID, RunID string
      Consent taskconsent.Consent
      StepsLeft int
      Live bool // false when the task is cancelled, edited (consent not Active) or gone
  }
  func Only(r Registry, keep func(name string) bool) Registry
  func (r *Runner) SetRunConsentSource(s RunConsentSource)
  func (r *Runner) SetRunTurnObserver(o RunTurnObserver)
  ```
- **Every turn of a linked conversation** is a run turn:
  - the task's current consent goes on ctx (`gateway.WithTaskConsent`);
  - the roster is narrowed to consented tools plus `tool_search`, without `ask_user`;
  - the step budget is `StepsLeft`;
  - the turn's working wall clock is bounded by `AURA_AGENT_JOB_MAX_DURATION_SEC`. Time spent waiting on a card is not counted, because a parked turn has ended (ruling 10).
- **A run turn whose `RunTurn.Live` is false** runs no model. It writes one assistant line naming why, then calls the observer with `Err` set.
- **A consented subject missing from the registry** is named once in the turn's system context, and the turn proceeds.

- [ ] **Step 1:** Tests:
  - `TestOperatorMessageInARunConversationStillRunsOnTheConsent` (Review Focus 2);
  - `TestRunRosterHasOnlyConsentedToolsAndNoAskUser`;
  - `TestStepBudgetIsSharedAcrossRunTurns`;
  - `TestAcceptedCallRefusedAfterTheTaskWasEdited` (Review Focus 1);
  - `TestMissingConsentedToolIsNamedAndTheRunProceeds` (Review Focus 5);
  - `TestUnlinkedConversationIsUnchanged`.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them and `DBI ./internal/runner/ -run 'TestOperatorMessageInARun|TestAcceptedCallRefusedAfter'`. Expected: PASS.
- [ ] **Step 5:** Commit "Run every turn of a scheduled run's conversation on its task's consent".

### Task 5: The per-pause window

**Files:**
- Modify:
  - `internal/askuser/store.go`, `store_fencing.go`;
  - `internal/db/queries/paused_states.sql` (`InsertPausedState`, `ListExpiredPendingApprovals`);
  - `internal/runner/tool_approval_park.go`: a run turn's park sets `ExpiresAt`;
  - `internal/config`: the env knob;
  - `.env.example`.

**Interfaces:**
- Produces: D4. `config.Scheduler.RunApprovalWindowSec int` (default 86400).

- [ ] **Step 1:** Tests:
  - `TestRunPauseExpiresAtItsOwnWindow`;
  - `TestChatPauseKeepsTheGlobalTTL`;
  - `TestLazyCheckHonoursExpiresAt`;
  - `TestWindowEnvDefaultsAndRejectsNonPositive`.
- [ ] **Step 2:** Run `DBI ./internal/askuser/ ./internal/runner/ -run '...'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them. Expected: PASS.
- [ ] **Step 5:** Commit "Give a scheduled run's pause its own window".

### Task 6: The server continues after any answer

**Files:**
- Create: `internal/runner/continuation.go` and its tests.
- Modify:
  - `internal/agui/approvals_api.go` (resolve);
  - `internal/channels/telegram/bot_dispatch_hitl.go` (resume the pause's own conversation);
  - `hitl.go` (`questionFor` finds the pause by token across the identity's conversations; split the file if it passes 600 lines).

**Interfaces:**
- Produces: `func (s *Server) ContinueAfterAnswer(ctx context.Context, identityID, convID string) error`. It starts the continuation through the detached-run registry when `TurnLive` is false. A busy thread lock is a no-op.
- Telegram and the cockpit resolve both call it on `OutcomeContinue`, for every conversation (ruling 7).

- [ ] **Step 1:** Tests:
  - `TestAnswerWithNoClientContinuesServerSide`;
  - `TestRacingResumeRunsTheAcceptedCallOnce` (Review Focus 3);
  - `TestTelegramAnswerResumesThePausesOwnConversation`;
  - `TestDettagliFindsAPauseInAnotherConversation`.
- [ ] **Step 2:** Run them and `DBI ./internal/agui/ -run TestRacingResume`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them. Expected: PASS.
- [ ] **Step 5:** Commit "Continue a parked turn on the server once it is answered".

### Task 7: One Telegram push for a parked run card

**Files:**
- Create: `internal/channels/telegram/deliver_card.go` and its test.
- Modify:
  - `internal/channels/deliver.go` and `registry.go` (`DeliverCard`, D5);
  - the runner park path: a run turn's park calls the push seam once per pause token. The seam is an interface the runner holds, wired in Task 8.

**Interfaces:**
- Produces: D5. `runner.CardPusher` interface: `Push(ctx context.Context, identityID, token string, card approvaltext.Presentation)`. Quiet hours decide `silent`.

- [ ] **Step 1:** Tests:
  - `TestRunParkPushesOneCardWithButtons`;
  - `TestQuietHoursPushIsSilent`;
  - `TestNoTelegramMeansNoPushAndNoError`;
  - `TestRepeatedParkOfTheSameTokenPushesOnce`.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them. Expected: PASS.
- [ ] **Step 5:** Commit "Push a scheduled run's parked card to Telegram once".

### Task 8: A run starts as a conversation and settles when it ends

**Files:**
- Create:
  - `internal/cron/run_start.go`, `run_settle.go` and their tests;
  - `cmd/aura/serve_runs.go` (D6/D7 wiring: `RunStarter` over `agui.Server`, `RunConsentSource` and `RunTurnObserver` over the cron store, `CardPusher` over the channel registry).
- Modify: `internal/cron/dispatch.go`, where the agent_job path calls `StartRun` and returns. It is at 499 lines, so the moved delivery goes to `run_settle.go`.
- Delete: `internal/cron/handlers/agentjob.go` and its auto-reject, `agentjob_outbound.go`, the flat `agent_job-<runID>` session, and `recordToOrigin`'s agent_job branch. Keep `keep_results` by moving `agentjob_results.go`'s writer into `run_settle.go`.

**Interfaces:**
- Consumes: D6, D7, Task 4's `RunConsentSource`, Task 7's `CardPusher`.
- The title is `<task name> · dd/mm HH:MM` (≤60 runes, task_home.go:11).
- Settlement runs `complete` → `recordOutcome` → `notify` (the body links the run conversation) → `keep_results`.
- A transient first-turn failure before any mutating call keeps `scheduleRetry`.

- [ ] **Step 1:** Tests:
  - `TestFireOpensALinkedConversationAndRunsTheGoal`;
  - `TestRunSettlesCompletedWithALinkInTheNotice`;
  - `TestKeepResultsIsWrittenAtSettlement`;
  - `TestReportIsNotAppendedToTheOriginConversation`;
  - `TestTransientFirstTurnFailureRetries`.
- [ ] **Step 2:** Run them and `DBI ./internal/cron/ -run TestFireOpensALinked`. Expected: FAIL.
- [ ] **Step 3:** Implement. Delete what Files lists. Update `scripts/deadcode_production_allowlist.txt` with what the gate prints.
- [ ] **Step 4:** Run them, then the deadcode gate. Expected: PASS, no unlisted finding.
- [ ] **Step 5:** Commit "Run a scheduled agent_job as a chat turn in its own conversation".

### Task 9: Waiting, lapse and one waiting run per task

**Files:**
- Create: `internal/cron/run_wait.go` and its tests.
- Modify:
  - `internal/cron/claim.go`: release at park;
  - the fire path: skip while a run awaits;
  - the expiry path (`runner.ExpirePendingApprovals` → observer): a lapsed run pause settles the run;
  - `task cancel`: closes a waiting run's pause.

**Interfaces:**
- **Lapse:** a lapsed run pause settles `failed` with `last_error = "not approved in time"`, sends one notice, and does not count in `recordOutcome` (ruling 11).
- **Skip:** a fire while a run is `awaiting_operator` records a skipped run whose summary names the waiting run's conversation. It sends no push, and the schedule advances (ruling 12).

- [ ] **Step 1:** Tests:
  - `TestParkedRunReleasesTheClaimAndAwaits`;
  - `TestFireWhileWaitingIsSkippedAndNamed`;
  - `TestLapseSettlesNotApprovedInTimeAndIsNotAFailure` (window shortened through the env knob);
  - `TestCancelWhileWaitingClosesThePauseAndSettles` (Review Focus 4);
  - `TestWaitingRunSurvivesARestartAndStillLapses` (Review Focus 6, db_integration).
- [ ] **Step 2:** Run `DBI ./internal/cron/ ./internal/runner/ -run '...'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them. Expected: PASS.
- [ ] **Step 5:** Commit "Let one scheduled run wait on the operator and lapse cleanly".

### Task 10: Creation, renewal and the CLI

**Files:**
- Create: `internal/agent/tools/task_consent.go` (the `tools` field, validation through `taskconsent.Validate`, the `server_production` refusal of `ask`, sends allowed only in `ask`) and `task_review.go` (the D9 `CallReviewer` for `schedule`, `renew` and replace-by-`task_id`), plus tests.
- Modify:
  - `internal/agent/tools/task.go`: schema `tools` array of `{tool, action, ask}`, flat with no root enum; the `renew` action; the description rewritten (spec "Creation");
  - `internal/approvaltext` (key `approval.task.schedule`, it/en);
  - `cmd/aura/task.go` (`--tools`, `--ask`, created `active` with consent);
  - `internal/agui/governance_write_scheduler.go`:
    - goal or cadence edit voids validity → `pending_approval`; notify-only does not;
    - approve activates `pending_approval` and `paused`/`consent` for 30 days.

**Interfaces:**
- Consumes: `taskconsent` (Task 1).
- On accept, the stored arguments create or replace the task `active` with `consent`, `consent_granted_at = now` and `consent_expires_at = now + Lifetime`, in one transaction. No row exists before the accept.

- [ ] **Step 1:** Tests:
  - `TestScheduleCardShowsGoalCadenceAndBothSubjectLists`;
  - `TestAcceptCreatesTheTaskActiveWithItsConsent`;
  - `TestDeclineCreatesNothing`;
  - `TestNoRowExistsBeforeTheAccept`;
  - `TestScheduleRefusesAnEmptyOrUnknownToolList`;
  - `TestSendOutsideAskIsRefusedAtCreation`;
  - `TestServerProductionRefusesAskAtCreation`;
  - `TestRenewParksACardWithTheStoredList`;
  - `TestReplaceByTaskIDSwapsTheDefinitionOnAccept`;
  - `TestCLIScheduleCreatesActiveWithConsent`;
  - `TestCockpitGoalEditVoidsNotifyEditDoesNot`;
  - `TestCockpitApproveRenewsAPausedConsentTask`.
- [ ] **Step 2:** Run them and `DBI ./internal/agent/tools/ ./internal/agui/ -run '...'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them. Expected: PASS.
- [ ] **Step 5:** Commit "Approve a scheduled task's goal and tools on one card".

### Task 11: Delete the creation machinery, upgrade existing tasks, expiry notice

**Files:**
- Create:
  - `internal/cron/consent_lifecycle.go` (the D10 notice step; expiry pauses with `consent`);
  - migration `NNNN_scheduled_task_consent_upgrade.{up,down}.sql`:
    - `agent_job` rows `active`, or `pending_approval` without consent → `paused`/`consent`;
    - existing `scheduled_task_approval` pauses expired with an explanatory answer;
    - `VALIDATE CONSTRAINT` of the D1 CHECK;
    - drop `approval_reminded_at`, and `origin_tool_call_id` if the grep shows no other reader.
- Delete:
  - `task_approval.go`'s park-time row;
  - `scheduled_task_resume.go`'s `scheduledTaskDecision`;
  - `deriveScheduled*`;
  - `deliver_approval.go`;
  - `runner_mint_approval.go`;
  - `serve_scheduled_approval.go`;
  - `runner_expire_approval.go` and `deliver_lapsed.go` / `store_approval.go` (agent_job parts; the message parts stay);
  - `DeliverApproval` and `pushApproval`;
  - the two env vars and their config;
  - the tests that pin them.

  Confirm each deletion by grep.

**Interfaces:**
- Consumes: D10.
- Expiry: a task whose `consent_expires_at` passed stops firing and goes `paused`/`consent`, and the notice step tells the operator once.

- [ ] **Step 1:** Tests:
  - `TestUpgradePausesEveryAgentJobWithoutConsent`;
  - `TestUpgradeNoticeIsSentOnceAcrossRestarts`;
  - `TestExpiredConsentPausesAndNotifiesOnce`;
  - `TestOldCreationPausesAreExpiredWithAReason`;
  - `TestNoCreationSweepSymbolRemains` (grep-style test over the package list, or the deadcode gate's output).
- [ ] **Step 2:** Run `DBI ./internal/cron/ ./internal/db/... -run '...'`. Expected: FAIL.
- [ ] **Step 3:** Implement and delete. Update the deadcode allowlist and `.env.example`.
- [ ] **Step 4:** Run them, the deadcode gate, and `make tagged-tier-compile`. Expected: PASS.
- [ ] **Step 5:** Commit "Retire the scheduled-task creation sweep and move existing tasks to consent".

### Task 12: The cockpit

**Files:**
- Create: `web/src/conversations/ScheduledRunsGroup.tsx` and its test.
- Modify:
  - `ConversationSidebar.tsx`: a "Scheduled tasks" section, collapsed, runs grouped under their task, newest first, out of the recency groups;
  - `internal/agui/conversations_api.go` and DTO: expose `scheduled_task_id`;
  - the scheduler task card: the consent list, ask-first marked, expiry date, and approve showing the list;
  - it/en locale files.

**Interfaces:**
- Consumes: D2.

- [ ] **Step 1:** Vitest:
  - `groups run conversations under their task and keeps them out of recency`;
  - `scheduler card lists allowed and ask-first subjects and the expiry`;
  - `approve shows the list before confirming`.

  Go: `TestConversationListExposesTheTaskLink`.
- [ ] **Step 2:** Run `npx vitest run <files>` and the Go test. Expected: FAIL.
- [ ] **Step 3:** Implement, following the cockpit palette and i18n patterns.
- [ ] **Step 4:** Run them, `npm run lint` and `npm run typecheck`. Expected: PASS.
- [ ] **Step 5:** Commit "Show scheduled runs under their task and the consent on the task card".

### Task 13: Close: full matrix, PRD, lab VM, push

**Files:**
- Modify:
  - `scripts/critical_mutation_gate.py`: add scopes for `internal/gateway/consent.go` and `internal/cron/run_settle.go` + `run_wait.go`, minimum 70%;
  - `prd.md`: a dated paragraph in the scheduler/approval section recording what the run measured and what it does not prove;
  - `docs/superpowers/verification/2026-MM-DD-scheduled-task-consent.md`.

- [ ] **Step 1:** Full local matrix: `make quality`, `bash scripts/coverage_docker.sh` (≥85% aggregate, package policy green), the web gates. Record the numbers.
- [ ] **Step 2:** Fetch `origin/master`. Compare migration numbers and renumber any collision. Push with the Global Constraints recipe, keeping the full log. Watch every CI job on the SHA, including mutation.
- [ ] **Step 3:** Update the lab VM through its updater. Do the spec's "What done means" items 1-7 live with the real agent, with an `[aura-misura]` task deleted afterwards. The lapse is measured on the disposable stack with a shortened window, never by waiting 24 h on the VM.
  - The operator confirms the cockpit and Telegram cards.
  - Write the verification file: what was measured, what it does not prove.
- [ ] **Step 4:** Write the PRD paragraph from the measurements.
- [ ] **Step 5:** Commit "Record the scheduled-task consent measurements" with the PRD, the verification file and the mutation-gate change. Push. Check CI.
