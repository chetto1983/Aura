# Weekly memory tidy, switched on from Pianificazione: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** a person turns on, from Governance → Pianificazione, a weekly tidy of their own memory
that costs nothing when the memory did not change and speaks only when it has something to say.

**Architecture:** a scheduler kind `memory_tidy`, one task per person, created and paused by a
small API behind a switch. Its handler checks for changed facts, then runs the existing `agent_job`
path with a fixed goal, and reports through `Job.Tell` into a conversation that stays archived
until there is a report.

**Tech Stack:** Go (`internal/cron`, `internal/arcadedb`, `internal/agui`, `cmd/aura`), Postgres and
sqlc, React and Vitest (`web/src/governance`).

**Spec:** `specs/2026-12-12-memory-tidy-system-job-design.md`.

## Global Constraints

- Off until a person turns it on: no `memory_tidy` row exists before that.
- Cron `0 3 * * 0`, in the person's own zone, else the scheduler's default. Route `stdout`.
- The consent is empty. The skill forbids a forget, and since the operator's decision of 2026-12-12
  the gateway does not refuse one (prd.md §5). The skill's six classes are not touched.
- No report text in the process log, on success or failure.
- `memory_tidy` is not in the board's list, and the agent's `task` tool and the cockpit's
  run/edit/pause/cancel routes refuse it.
- Files ≤600 LOC. Strings in English and Italian. The migration number is read from the directory
  at landing.
- The VM's configuration is not changed, and code reaches it only through the updater.

## Review Focus

1. Two clicks, or two tabs, turning it on at once: one live row, and both answers say "on"
   (Task 1).
2. A run that corrected facts and then failed: the person sees the report and the failure (Task 3).
3. A model that answers `[SILENT]` after writing to memory: it is reported, not swallowed (Task 3).
4. A board with no tasks, loading, or in error: with no tasks the switch is still there (Task 2).
5. A person who deleted or archived the tidy's conversation: the next report still reaches them
   (Task 3).

## Decisions taken while writing this plan

- **"On" means the row's status is `active`.** A row paused for any reason, a deactivation
  included, reads as off, and turning it on resumes it.
- **Off uses `Store.PauseTask`**, so the row, its conversation and its runs survive.
- **The zone is fixed when the row is created**, as the mail watch's is. A person who moves keeps
  the old hour. Not handled here.
- **"Changed since" is measured from `completed_at` of the last run with status `completed`**, so
  the tidy's own corrections do not count as news. A skipped run counts as completed.
- **The last report is read from the run ledger** (`ListRunsForTask`, newest 25), skipping the two
  fixed summaries below. No new table or column.
- **Ledger summaries:** `memory unchanged since the last run` and `memory checked, nothing to
  tidy`. Any other summary of a completed run is a report.
- **The tidy is not steered** into a turn running in its conversation. It is read later.
- **Two live checks.** Tasks 1 and 2 ship together, because a switch with no page cannot be judged
  by the operator. Task 3 ships on its own.

## File structure

| File | Responsibility |
|---|---|
| `internal/db/migrations/<next>_memory_tidy.{up,down}.sql` | kind check, one live row per identity |
| `internal/cron/store.go`, `store_manage.go`, `pause.go`, `task_home.go`, `dispatch_record.go` | the kind, the two kind lists, its conversation, its framed report |
| `internal/cron/handlers/memory_tidy.go` | the handler: goal, change check, silence, what is told |
| `internal/cron/handlers/agentjob.go` | `runGoal`, extracted from `Run`, says whether memory was written |
| `internal/arcadedb/memory_changed.go` | has any fact changed since a time, for one identity |
| `cmd/aura/serve_memory_tidy.go` | the service behind the switch, and the handler's wiring |
| `internal/agui/memory_tidy_api.go` | `GET` and `PUT /api/memory-tidy` |
| `web/src/governance/memoryTidyApi.ts`, `MemoryTidyRow.tsx` | the client and the row |
| `internal/skills/embed/memory-tidy-aura/SKILL.md` | the scheduling section |

---

### Task 1: The task behind the switch

**Interfaces, produced:**

```go
// internal/cron
const KindMemoryTidy TaskKind = "memory_tidy"

// internal/cron/handlers
const KindMemoryTidy TaskKind = "memory_tidy"
type MemoryTidyHandler struct{ Job AgentJobHandler }
type goalOutcome struct {
	summary     string
	wroteMemory bool // a mutating memory__ tool ended with no error and no refusal
}
func (h AgentJobHandler) runGoal(ctx context.Context, job Job, goal string, kept *resultLog) (goalOutcome, error)

// internal/agui
type MemoryTidyStatus struct {
	Enabled       bool       `json:"enabled"`
	NextRunAt     *time.Time `json:"next_run_at"` // null when off
	TZ            string     `json:"tz,omitempty"`
	LastRunFailed bool       `json:"last_run_failed"`
}
type memoryTidyService interface {
	Status(ctx context.Context, identityID string) (MemoryTidyStatus, error)
	SetEnabled(ctx context.Context, identityID string, on bool) (MemoryTidyStatus, error)
}
func (s *Server) SetMemoryTidy(service memoryTidyService)
```

- [x] **Step 1: The migration.**
  - `ls internal/db/migrations/ | tail -2` gives the number (0171 is the last on 2026-12-12).
  - Up: the 0155 kind list plus `memory_tidy`, and a unique index `scheduler_tasks_one_memory_tidy`
    on `(identity_id)` where `kind = 'memory_tidy' AND status IN ('active', 'paused')`.
  - Down: the index, the kind's runs, its rows, then the old check, as 0150's down does.
  - `grep -rln "backup_objects\|pim_digest" --include=*_test.go internal cmd` lists the tests that
    count kinds or migrations. Update them in this step.
- [x] **Step 2: Failing tests for the kind.**
  - `identity_tasks_test.go`: `memory_tidy` is in `identityTaskKinds()` and
    `pausableIdentityKinds()`, and `IsCancellableKind`, `IsUserManageableKind`,
    `IsAgentStoppableKind` and `IsPausableKind` are all false for it.
  - `store_manage_test.go`: `ListManageableTasks` leaves it out.
  - `task_home_test.go`: with no origin it opens a conversation titled `⏰ Riordino della memoria`
    from the payload `{"text":"Riordino della memoria"}`.
  - `record_origin_test.go`: its record goes through `AppendReportTurn`, and nothing is steered.
  - `memory_tidy_integration_test.go` (`db_integration`): a second `CreateTask` for the same
    identity is a unique violation, also while the first is paused. A cancelled one frees the slot.
- [x] **Step 3: Implement the kind.** The two list functions add `KindMemoryTidy` to `personKinds`.
  `personKinds` itself does not change.
- [x] **Step 4: Failing tests for the handler** (`handlers/memory_tidy_test.go`):
  - the goal sent to the model is `memoryTidyGoal`, whatever the task's payload says;
  - `Tell` gets an empty notice and the report;
  - `Meta()` is the kind, the job's `MaxDuration`, and `ReschedulesOnRecovery: true`;
  - `wroteMemory` is true after `memory__memory_batch` ends with no error, and false when that call
    is refused, ends in error, or is `memory__memory_digest`.
- [x] **Step 5: Implement `runGoal` and `MemoryTidyHandler.Run`.** `AgentJobHandler.Run` keeps its
  behaviour and calls `runGoal`. The goal:

  ```
  Tidy my memory: load the memory-tidy-aura skill first and follow it. This is the weekly run.
  ```
- [x] **Step 6: Failing tests for the service and the routes.**
  - `cmd/aura/serve_memory_tidy_test.go`: on with no row creates one with the cron, the person's
    zone, route `stdout`, and the payload text "Riordino della memoria" or "Memory tidy" by
    `Locale.Language`; on with a paused row resumes it; on twice leaves one row, and a unique
    violation reads as on; off pauses, and off with no row is not an error; `LastRunFailed` is true
    only when the newest run is `failed`.
  - `internal/agui/memory_tidy_api_test.go`: the identity is the principal's, so a body naming
    another one is refused (strict decode); no service answers 503 `memory_tidy_unavailable`; any
    other failure answers 500 `memory_tidy_failed`, with the cause only in the log.
- [x] **Step 7: Implement them.**
  - The service is nil, and the route answers 503, when `memoryTenantWalk` is nil.
  - Mount `/api/memory-tidy` in `serve_webui_routes.go` under `governance.write`, as
    `/api/mail-watch` is. Add `PUT /api/memory-tidy` to `idempotency_http.go`.
  - Register the handler in `buildDispatch`.
- [x] **Step 8: The skill.** Replace "Scheduling the tidy" with:

  ```
  ## Asked for a regular tidy

  The weekly tidy is a switch in the cockpit, Governance → Pianificazione (Scheduler in
  English): Sunday at 03:00, off until the person turns it on. Say where it is. Do not schedule a
  job for it, and you cannot turn it on yourself. Asked to tidy now, do it now.
  ```

  In `memory_tidy_skill_test.go` the markers `notify: stdout`, `tools` empty and `never Telegram`
  go, because the section they pinned is gone. `Do not schedule a job for it` comes in. The
  frontmatter's "and when asked to schedule a regular tidy" stays, so that the skill still loads
  for that question.
- [x] **Step 9: Run and commit.** In WSL:
  `go test -race -count=1 ./internal/cron/ ./internal/cron/handlers/ ./internal/agui/ ./internal/skills/`
  and `-run 'MemoryTidy' ./cmd/aura/`, then the `db_integration` tests of `internal/cron` against a
  disposable database, the migration's round trip included. Commit: "Give each person a weekly
  memory tidy they can switch on".

### Task 2: The row in Pianificazione

**Interfaces:** consumes the JSON of `MemoryTidyStatus`. Produces
`fetchMemoryTidy(): Promise<MemoryTidyStatus | null>` (null on 503),
`setMemoryTidy(enabled: boolean): Promise<MemoryTidyStatus>` and `<MemoryTidyRow />`.

- [x] **Step 1: Failing tests** (`__tests__/MemoryTidyRow.test.tsx`, `SchedulerBoard.test.tsx`):
  - off: the switch is unchecked, and the text is the pitch below;
  - on: checked, with the next run in the row's own zone;
  - on and failed: "L'ultima esecuzione non è riuscita. Aura riprova alla prossima." / "The last
    run failed. Aura tries again at the next one.";
  - a failed save puts the switch back and shows the error beside it;
  - null status: nothing is drawn;
  - the board shows the row under the list **and** under the empty state, and the count in the
    header does not include it.
- [x] **Step 2: Implement.**
  - Follow `mailWatch/AccountWatch.tsx` for the switch, its label and its pending state, and
    `runWords` for the date.
  - The pitch, as approved: "Ogni domenica alle 03:00 Aura sistema doppioni e frasi confuse nella
    tua memoria. Non cancella nulla e ti scrive solo se cambia qualcosa o ha una domanda." /
    "Every Sunday at 03:00 Aura tidies duplicates and muddled sentences in your memory. It deletes
    nothing, and writes to you only if something changed or it has a question."
- [x] **Step 3: Look at it.** With the mocked cockpit in a browser, at the panel's narrow width
  (about 300 px) and on a phone: nothing is cut, with no tasks and with four. The board's last
  change passed every test with the names cut to "R…".
- [x] **Step 4: Run and commit.** From `D:\Aura\web`: vitest on the touched specs, `tsc`, lint,
  format, knip, then `npm run build` on a clean tree. Commit the source with `internal/webui/dist`:
  "Show the memory tidy's switch under the scheduled jobs".
- [x] **Step 5: Push, CI green, then live on the VM** once the operator has applied the update.
  - The switch is there and off, and `aura.scheduler_tasks` has no `memory_tidy` row.
  - On, off, on: one row, next run on the right Sunday at 03:00 in the operator's zone.
  - `aura task run_now` once: the run completes and its report is in its own conversation.
  - Neither the board's list nor the agent's `task list` shows it.
  - Leave it off. Write `verification/<date>-memory-tidy-switch.md`. **Stop and evaluate with the
    operator.**

### Task 3: Silent unless there is something to say

Added by the operator on 2026-12-12, after Task 2's live run:

- [x] **Step 0a: Forgetting is an ordinary write.** Its own commit, tests first: the recipe table, the
  two argument graders deleted, CLAUDE.md, prd.md §5.
- [x] **Step 0b: The report's three defects.** `MemoryTidyHandler` gains `Locale pimwatch.Locale`, and
  the goal names the report's language. The goal and the skill keep the switch out of the weekly
  report. The record's author line is the task's title, without kind and id, and a failure after a
  report is said without `memory_tidy failed: agent_job run:`. Tests pin each; the proof is Task 4's
  report.

**Interfaces, produced:**

```go
// internal/arcadedb. A zero since asks whether the memory holds any fact at all. No database: false.
func (b *TenantBackfill) FactsChangedSince(ctx context.Context, identityID string, since time.Time) (bool, error)

// internal/cron/handlers, two new fields of MemoryTidyHandler
Changes MemoryChanges // FactsChangedSince
History TidyHistory   // LastTidy(ctx, taskID) (TidyRun, error)
type TidyRun struct {
	CompletedAt time.Time // zero when the tidy never completed
	Report      string    // the newest real report, "" when there is none
}

// internal/cron, optional like TaskThreadRestorer
type TaskConversationShelf interface {
	ShelveTaskConversation(ctx context.Context, conversationID, identityID string) error
	ShowTaskConversation(ctx context.Context, conversationID, identityID string) error
}
```

- [x] **Step 1: Failing tests for the change check.** `arcadedb_integration`, on a disposable
  tenant: no database is false; an empty one is false; a fact created after `since` is true; one
  only closed after `since` (`expired_at`) is true; nothing after `since` is false; a merge alone
  is false. The comparison uses `>` on the bound RFC3339 value, which ArcadeDB coerces for range
  operators (`memory_fact_selector.go`, `rfc3339Instant`). A daemon-free test covers the statement
  and the not-configured error.
- [x] **Step 2: Implement it** with `sweepTenant`.
- [x] **Step 3: Failing tests for the handler:**

  | Given | Then |
  |---|---|
  | nothing changed | no model call; summary `memory unchanged since the last run`; `Tell("", "")` |
  | the check fails | no model call, and a failure that suppresses its notification |
  | answer `[SILENT]`, nothing written | summary `memory checked, nothing to tidy`; `Tell("", "")` |
  | answer `[SILENT]`, memory written | an error "the tidy changed the memory and reported nothing", not suppressed |
  | a report that only quotes `[SILENT]` | reported as it is |
  | failed, nothing written | the error suppresses its notification, so nothing is told |
  | failed, memory written | the error is not suppressed, and `Tell("", report)` |
  | a previous report exists | the goal carries it through `agent.FrameUntrustedPromptContent` |

  A suppressed failure keeps `RetryableBeforeEffects` when the job's own error had it.
- [x] **Step 4: Implement it.** The goal gains:

  ```
  If you changed nothing and have no new question, answer exactly [SILENT] and nothing else.
  ```

  and, when there is a previous report:

  ```
  Your previous report follows. Do not repeat a question it already asks.
  ```
- [x] **Step 5: Failing tests for the conversation:**
  - `task_home_test.go`: a conversation opened for `memory_tidy` is shelved, and one for
    `agent_job` is not. If the shelving fails, the run goes on and logs a warning.
  - `record_origin_test.go`: a `memory_tidy` record shows the conversation before it is appended,
    and an empty record does not show it.
  - A failed run with a report prints only the failure on the `stdout` route.
  - `cmd/aura` integration: shelve and show change `archived` and `active` through
    `UpdateStatusForIdentity`, and refuse another identity's conversation.
- [x] **Step 6: Implement it** in `task_home.go`, `dispatch_record.go` and `conversationRecorder`.
  `serve_dispatch.go` has 510 lines: move `conversationRecorder` to `serve_task_conversations.go`
  in this commit.
- [x] **Step 7: Run and commit.** The touched packages with `-race`, the two integration tiers on
  disposable databases. Commit: "Keep the memory tidy silent unless it has something to say".
- [x] **Step 8: Push, CI green, the operator's update.** All on `a64ffca9a`, 2026-12-12. Task 4 is this task's live check.

### Task 4: Acceptance on the lab VM

- [x] **Step 1:** Export the operator's memory first, and check that the last hourly backup is
  newer than the last fact.
- [x] **Step 2: Drive the spec's points 3 to 7.** Turn the switch on, start each run with
  `aura task run_now`, and read the result from the ledger, the conversation and the memory:

  | Run | Before it | Expected |
  |---|---|---|
  | 1 | planted defects, marked `misura-tidy-<date>`, one of them an open question | changes made, conversation active, report with the question |
  | 2 | nothing | no model call |
  | 3 | one clean planted fact added | silent or a report without the old question; the conversation is not touched if silent |

  Read the provider's usage before run 1 and after it: that is the cost of one run.

  The task's conversation is active since Task 2's run, so it is archived by hand before run 3: that
  is the state run 3 must leave. That no run forgot anything is read from the tool ledger, not from
  the report. The four paid runs end here: one was Task 2's, and the last is a chat turn that asks
  Aura to forget one `[aura-misura]` fact and must raise no card.
- [x] **Step 3: Clean up.** Forget the planted entities with `aura memory forget … --apply`, compare
  with the export, delete the conversation, turn the switch off. The conversation stayed: it holds
  an exchange of the operator's.
- [x] **Step 4: Record.** Finish the verification file, with every card the agent accepted and what
  the runs do not prove. Write the prd.md §8 paragraph. Update the memory note. Push, and check CI
  green on the last SHA with code.
- [x] **Step 5: Stop.** The operator had the three report faults fixed and left the switch off. Show the operator the cost of one run. They decide whether to turn it on;
  if they do, the first Sunday is added to the verification file when it happens.

## What a run costs to prove

About four model runs on the operator's own route: one in Task 2 and up to three in Task 4, of
which one should make no call. The earlier run took 20 tool calls; its price was not recorded.
