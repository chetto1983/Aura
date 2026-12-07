# Scheduled tasks born from a trial: the consent core. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A scheduled `agent_job` is created only from the card a chat trial produces, and every run is held to that card.
- **The card** lists the declared tools with ✓ provato / ⚠ non provato, recipients, domains and open-egress lines.
- **During a run,** a call outside the consent is refused, and so is a recipient, a domain or an MCP definition the operator did not see.
- **The summary mail** to the operator's own address works.

**Re-scoped 2026-12-03, kept above as written.** Task 4b dropped the domains, the open-egress line and the MCP definition pin: a run's consent binds its destructive calls only. Task 5 removed the trial: the model schedules an agent_job directly, and the card lists the destructive subjects with their recipients and no ✓/⚠. The header, the acceptance list and Review Focus 5 below describe the plan as it was first written.

**Architecture:**
- **A leaf package `internal/consent`** holds the subject model, the destination tables, the canonical forms and the ✓/⚠ marking. It imports none of `tools`, `gateway` or `cron`, so all three can use it.
- **Creation:** the `task` tool's `schedule` for `agent_job` becomes a `tools.CallReviewer`. Its accept creates the task, its consent rows and `granted` events in one transaction.
- **Runs:** `AgentJobHandler` puts the consent on the run's context. `Gateway.Decide` checks it before the profile short-circuit.

**Tech Stack:** Go 1.27.4, Postgres 18 with sqlc v1.31.1, `golang.org/x/net/publicsuffix` (already in `go.mod` at v0.63.0), React and react-i18next for one cockpit string.

**Spec:** [docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md](../specs/2026-12-01-scheduled-task-trial-consent-design.md), approved by the operator on 2026-12-01 together with its revisions (egress domains, audit log, ✓/⚠ marks, MCP definition pin). The read-only code recon it cites is `.superpowers/sdd/2026-12-01-scheduled-task-trial-consent/recon.md`.

**This is plan 1 of 3:**
- **Plan 2:** the audit-driven UX: [Aggiungi al task] on Telegram and in the cockpit, goal edits that suspend, approve and the board, the CLI `--tools`, and the upgrade notice with pause expiry.
- **Plan 3:** deletes the old agent_job creation machinery.

Each plan is pushed and checked live before the next one is written.

## Global Constraints

- **E2E on the VM at every step (operator rule, 2026-12-01, CLAUDE.md "Efficiency rules").** A task closes only after its own E2E on the lab VM:
  1. push;
  2. wait for "Publish Aura edge image" green on the pushed SHA;
  3. the VM updated: the operator presses "Aggiorna subito", or Claude presses it in the operator's signed-in cockpit if the operator has said so for this plan;
  4. `/healthz` `build_commit` equals the SHA;
  5. the behaviour driven through the real agent;
  6. `docs/superpowers/verification/2026-12-NN-trial-consent-core.md` updated.

  The next task does not start on an unverified one.
- **Stop after every task (operator, 2026-12-01: "ad ogni task possiamo fermarci e valutare assieme").** After a task's E2E, the controller stops, reports what the VM showed, and waits for the operator's go before dispatching the next task. This overrides subagent-driven-development's continuous execution for this plan. The operator presses "Aggiorna subito" at each stop.
- **The shell helper.** `GO '<cmd>'` means `wsl -e bash -lc 'cd /mnt/d/Aura && export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH" GODEBUG=goindex=0 GOTOOLCHAIN=local && <cmd>'`. Never run Go, Python, node or an `.exe` on the Windows host.
- **Tests per task:** only the task's own, as `GO 'go test -race -count=1 -run "<names>" ./<pkg>/'`. Never `go build ./...` or a repo-wide sweep per task. Integration tests use `internal/testenv`, never `$CI`.
- **Commit and push** from WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit …`, and the same prefix for `push origin master`. Pathspec commits. Never `--no-verify`, never amend.
- **Migration numbers** come from `ls internal/db/migrations | tail -1` at landing (0164 on 2026-12-01), never from this plan. Every migration has its `.down.sql`.
- **sqlc:** `GO 'make sqlc'`, and the generated diff is committed. Generated code is never edited by hand.
- **Files:** none above 600 LOC; split by concern (`<name>_<concern>.go`). `task.go` is 450 and `bridge.go` 457: new code goes in new files.
- **Language:** prompts, tool descriptions and refusal reasons the model reads are in English. Operator-facing card and notice text is Italian in Telegram, and i18n keys (it and en) in the cockpit.
- **The box is the containment:** no gate on shell command text (CLAUDE.md).
- **On the VM:**
  - writes are tagged `[aura-misura]` and deleted afterwards;
  - Claude may approve its own test cards and drafts, never the operator's real ones;
  - mail and WhatsApp go only to the operator's own addresses, resolved by the model through `calendar__list_accounts`;
  - database reads run `BEGIN TRANSACTION READ ONLY … ROLLBACK`;
  - `/opt/aura/.env` is never read.
- **Implementer self-test** (CLAUDE.md review cadence), before each commit:
  - fail closed on any error;
  - boundary inputs;
  - Go JSON → jsonb → Go round trips;
  - two accepts racing;
  - a restart in the middle.

## Review Focus

These are the five inputs most likely to bite that no step's main path exercises. Each has its test in the owning task.
1. **A `consent` field the model wrote itself,** with no accepted card, must create no consent (Task 1: `TestAConsentTheModelWroteIsIgnored`).
2. **The same accept delivered twice** (a retried turn, a double press) yields one task and one set of consent rows (Task 1: `TestAnAcceptDeliveredTwiceCreatesOneTask`).
3. **A `dev` or `local_trusted` profile,** where `Decide` returns Allow before any check today, still enforces the consent (Task 2: `TestTheConsentHoldsOnEveryProfile`).
4. **Recipients in another spelling:**
   - `Davide@Example.COM` against `davide@example.com`, and `+39 333 1234567` against `393331234567@s.whatsapp.net`, match;
   - a different number does not (Task 3: `TestRecipientsMatchAcrossSpellings`).
5. **A redirect from a consented domain to another domain** is refused at the hop (Task 4: `TestARedirectOffTheConsentedDomainIsRefused`).

## Decisions taken while writing this plan

- **`internal/consent` is a leaf package,** so `tools`, `gateway`, `cron` and `cmd/aura` share one model with no import cycle.
  - **Built-in tools** are named by their tool name.
  - **MCP tools** are named by `(Spec.TrustedRecipeSource, Spec.TrustedRecipeTool)`, as `messagedrafts.TrustedOutboundTarget` does (`messagedrafts/validation.go:52-59`): `recipe:calendar`, `recipe:whatsapp`, `recipe:browser`.
- **Two migrations:**
  - **Task 1:** the two tables;
  - **Task 2:** `paused_reason` `consent`, plus the upgrade of existing rows (active and paused agent_jobs paused with reason `consent`, pending ones cancelled, `upgraded_paused` events).
- **The upgrade notice and the pause expiry** move to plan 2.
  - **Why it is safe:** at Task 2's E2E the only appliance on edge with agent_jobs is the lab VM, and its operator is told in chat. Plan 2 ships before any release cut. A release is never cut between plans 1 and 2; this is the ruling.
- **`HostReview` routes only `kind=message` from Task 1 on.** The old agent_job park code becomes unreachable and stays in the tree until plan 3 deletes it with its tests. This is the one plan-scoped exception to "no dark code": deleting it here would double Task 1.
- **A refused call fails the run through a typed error,** `handlers.refusedCallsError`, which `runFailure` (`agentjob.go:249`) never classifies as transient. A refusal is not retried.
- **Refused events come from the handler, not the gateway.** The gateway decides, records its deny fact with `reason`, and counts the metric. The handler reads the refused end events in the drain and writes `refused` events at settlement. One writer per table.
- **The card** is an `approvaltext.LineCard` (`presentation_plugin.go:77`) with the new key `approval.scheduled.consent`. Its i18n entries (it and en) sit beside the existing scheduled-task card's, found with `grep -rn "approval.scheduled.task" web/src`.
- **Open-egress built-ins.** `shell_exec` is confirmed, because the box has full internet (`usersandbox/egress.go:1-6`). The implementer reads each other built-in that executes code in the box (start from `skill`) and adds it only if it does.
- **The MCP definition digest** comes in Task 4, with the check that uses it.
  - **Tasks created between Task 1 and Task 4** have MCP subjects with a NULL digest, and Task 4 refuses those as `definition_changed`. Fail closed; they are test tasks only.

## File structure

| File | Task | Responsibility |
|---|---|---|
| `internal/consent/subject.go` | 1 | `Subject`, `Consent`, `Target`, `Find` |
| `internal/consent/destinations.go` | 1, 4 | the outbound / egress / open-egress tables; `Classify` |
| `internal/consent/canonical.go` | 1 | canonical recipients and registrable domains |
| `internal/consent/mark.go` | 1 | `Mark(declared, evidence)` → ✓/⚠ |
| `internal/db/migrations/NNNN_scheduler_task_consents.{up,down}.sql` | 1 | the two tables, append-only trigger, RLS |
| `internal/db/queries/scheduler_task_consents.sql` | 1, 2 | insert/list consent and events; trial evidence |
| `internal/cron/store_consent.go` | 1, 2 | `CreateTaskWithConsent` (one tx), `TaskConsent`, `RecordConsentEvents` |
| `internal/agent/tools/task_consent.go` | 1 | `ReviewCall` for agent_job, the card, `consent` on accept |
| `internal/agent/tools/task.go` | 1 | schema `tools`, description; `actionSchedule` delegates agent_job |
| `internal/agent/tools/task_message.go` | 1 | `HostReview` only for `kind=message` |
| `internal/agent/prompt.go` | 1 | the trial exception in "Delegating is not doing" |
| `cmd/aura/serve_adapters_consent.go` | 1 | adapter: create with consent, trial evidence |
| `internal/cron/handlers/agentjob_consent.go` | 1, 2 | `scheduled_run_id` ledger meta; load consent; refused-calls settlement |
| `internal/gateway/consent.go` | 2, 3, 4 | ctx value, `decideConsent`, metric |
| `internal/gateway/decide.go` | 2 | call `decideConsent` first |
| `internal/db/migrations/NNNN_agent_job_consent_upgrade.{up,down}.sql` | 2 | `paused_reason` `consent`; upgrade existing rows |
| `internal/db/queries/scheduler_tasks.sql` | 2 | `ResumeTaskRow` refuses a `consent` pause |
| `internal/cron/handlers/agentjob_outbound.go` | 3 | a recipient-aware refusal line |
| `internal/web/transport.go` / fetcher | 4 | the domain check on every hop |
| `internal/agent/tools/spec.go`, `internal/agent/mcptools/bridge_definition.go` | 4 | `Spec.DefinitionDigest`, `Spec.OpenWorld` |
| `web/src/...` i18n catalogues | 1, 4 | `approval.scheduled.consent` and the open-egress line |
| `docs/superpowers/verification/2026-12-NN-trial-consent-core.md` | every task | the E2E record |

## Tasks

### Task 1: The trial card creates the task with its consent

**Files:** the Task 1 rows above. Tests:
- `internal/consent/*_test.go`;
- `internal/agent/tools/task_consent_test.go`;
- `internal/cron/store_consent_integration_test.go` (`db_integration`).

**Interfaces:**
- **Produces** (`internal/consent`):
  - `type Target struct{ Recipe, Tool string }`, where Recipe is `""` for a built-in;
  - `type Subject struct{ Tool, Action string; Recipients, Domains []string; DefinitionDigest string; Tried bool }`;
  - `type Consent struct{ TaskID, RunID string; Subjects []Subject }` and `func (c Consent) Find(tool, action string) (Subject, bool)`;
  - `type Destination int` with `None`, `Outbound`, `Egress`, `OpenEgress`, and `func Classify(t Target, openWorld, readOnly, isMCP bool) Destination`;
  - `func Recipients(t Target, raw json.RawMessage) ([]string, error)` and `func Domains(t Target, raw json.RawMessage) ([]string, error)`, both returning canonical values;
  - `func CanonicalRecipient(s string) string` and `func RegistrableDomain(rawURL string) (string, error)`;
  - `type Evidence struct{ Tool, Action string; Recipients, Domains []string }` and `func Mark(declared []Subject, ev []Evidence) []Subject`.
- **Produces** (`internal/cron`): `func (s *Store) CreateTaskWithConsent(ctx context.Context, p CreateTaskParams, subjects []consent.Subject, source string) (Task, error)`. It writes the task, its consent rows and the `granted` events in one `pgx.BeginFunc` on `s.pool`. On the origin-call conflict it returns the existing task and writes nothing more.
- **Produces** (`tools`): an optional seam on `TaskTool`, `TrialEvidence interface{ TrialEvidence(ctx context.Context, conversationID string, since time.Time) ([]consent.Evidence, error) }`, and `CreateTaskInput.Consent []consent.Subject`.

- [ ] **Step 1: Failing tests in `internal/consent`:**
  - `TestCanonicalRecipient`: `" Davide@Example.COM "`→`"davide@example.com"`; `"+39 333 1234567"`→`"393331234567"`; `"393331234567@s.whatsapp.net"`→`"393331234567"`; `"1203630@g.us"` unchanged.
  - `TestRegistrableDomain`: `https://blog.go.dev/x`→`go.dev`; `http://WWW.ANSA.IT:443/`→`ansa.it`; `https://foo.co.uk`→`foo.co.uk`; `notaurl` → error.
  - `TestClassify`:
    - `{"recipe:calendar","send_email"}` → Outbound; `{"recipe:whatsapp","send_file"}` → Outbound;
    - `{"","web_fetch"}` → Egress; `{"recipe:browser","agent_browser_open"}` → Egress;
    - `{"","shell_exec"}` → OpenEgress; `{"recipe:browser","agent_browser_click"}` → OpenEgress;
    - an unknown MCP tool: openWorld=true and readOnly=false → OpenEgress; openWorld=false and readOnly=true → None.
  - `TestMarkKeepsDeclaredBindingsAndMarksTried`:
    - declared `web_fetch` with no domains, plus evidence of `web_fetch go.dev` → Tried=true, Domains `[go.dev]`;
    - declared `send_email` to `a@x.it` with no evidence → Tried=false, Recipients `[a@x.it]`.
- [ ] **Step 2:** `GO 'go test -race -count=1 ./internal/consent/'` → FAIL: package missing. **Implement** to the Interfaces above, with the tables of spec §"The consent". Re-run → PASS.
- [ ] **Step 3: Migration, queries, store.**
  - **The migration:** `scheduler_task_consents` and `scheduler_task_consent_events`, with the columns of spec §Storage. Events get an append-only trigger, as `0016` does for `tool_invocations`; both tables get owner RLS as `0099` does.
  - **Queries:** `InsertTaskConsent`, `InsertConsentEvent`, `ListTaskConsent`.
  - **`ListTrialEvidence`:** `tool_invocations` end rows with `status='ok'`, the conversation and `ts >= since`, excluding `meta ? 'scheduled_run_id'`. It is unioned with `message_drafts` rows of the conversation in status `sent` or `declined` since `since`.
  - `GO 'make sqlc'`.
  - **Integration tests:**
    - `TestCreateTaskWithConsentWritesAllOrNothing`: a forced failure on the second subject leaves no task row;
    - `TestAnAcceptDeliveredTwiceCreatesOneTask`: the same `OriginToolCallID` twice gives one task, N consent rows and N events;
    - `TestConsentEventsAreAppendOnly`: UPDATE and DELETE both fail.

    Run with `GO 'go test -race -count=1 -tags db_integration -run "<names>" ./internal/cron/'`, with the stack up and the composed DSNs exported.
- [ ] **Step 4: The job's ledger meta.** Job end rows carry `meta.scheduled_run_id = job.RunID` (`internal/cron/handlers/agentjob_consent.go`, wired where the job's events are persisted; find the writer through `agentjob_ledger_test.go`). Test: `TestJobLedgerRowsNameTheirRun`.
- [ ] **Step 5: The reviewer.** In `task_consent.go`, `func (t *TaskTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error)`.
  - **For `schedule` with kind `agent_job`:**
    - validate (spec §"The review" step 1);
    - read the evidence for this conversation over the last 24 h and `consent.Mark` it;
    - return `Needed` with a `LineCard("approval.scheduled.consent", question, digest)`. The question lists goal, cadence, first run and one line per subject: `✓`/`⚠`, the recipients or domains, and an open-egress line when `Classify` says so;
    - `ExecuteArgs` are the model's args plus the top-level `consent`, `Binding` is a digest of the ExecuteArgs, and `StandingAction` is `""`.
    - **Until Task 4 adds `Spec.OpenWorld`,** an MCP tool in none of the tables is classified with openWorld=true: shown as open egress, never as ordinary.
  - **Anything else:** not `Needed`.
  - **`HostReview`** (`task_message.go:126`) returns `(nil,false)` for agent_job.
  - **`actionSchedule`** delegates agent_job to `scheduleAgentJob`. It reads `consent` only when `tools.ApprovedCallFor(ctx)` authorizes exactly these args, re-reads the evidence, and calls `CreateScheduledTask` with `Consent` filled. Otherwise it refuses: "an agent_job is scheduled from its approval card".
  - **Tests:**
    - `TestAnAgentJobScheduleParksOneCardWithMarks`;
    - `TestAConsentTheModelWroteIsIgnored`;
    - `TestADeclinedCardCreatesNothing`;
    - `TestAScheduledRunCannotScheduleAnAgentJob`: no responder gives `OperatorRequiredError`;
    - `TestAHarmlessMessageStillGoesThroughHostReview`.
- [ ] **Step 6: The words the model reads.**
  - **The schema:** `tools` (array of `{tool, action, recipients, domains}`) as a flat property.
  - **The description** (`task.go:163,181,183,187`): rewritten per spec §"Prompts and descriptions".
  - **`prompt.go:61`:** gains the exception.
  - **The cockpit:** the i18n key, with the open-egress line `può inviare dati a qualunque sito` / `can send data to any site`.
  - **Tests:** update the description-pinning tests named in recon §9.1 (`TestTheDescriptionSaysNotifyReachesOnlyTheOperator`, `TestPrompt_ChannelReminderIsAScheduledJob`) only where the sentence they pin was removed, and say so in the commit body.
- [ ] **Step 7: The adapter.** `cmd/aura/serve_adapters_consent.go` implements `TrialEvidence` and the consent-carrying create, wired where `TaskTool` is built.
- [ ] **Step 8: Commit.** `feat(scheduler): an agent_job is created from its trial card, with its consent`. Then `GO 'go test -race -count=1 ./internal/consent/ ./internal/agent/tools/'` on the touched packages.
- [ ] **Step 9: E2E on the VM** (Global Constraints, steps 1-6). In a new `[aura-misura]` chat, ask: "Ogni mattina alle 7:30 leggi le 3 notizie più importanti su Go della settimana dal blog go.dev e mandami un riepilogo via mail al mio indirizzo".
  - **Expected:**
    1. the agent fetches go.dev and drafts the mail; Claude approves the draft, which is its own test card;
    2. the agent calls `task schedule`, and one card arrives showing `web_fetch ✓ go.dev` and `calendar__send_email ✓ <own address>`;
    3. before the press, read-only SQL finds no new `scheduler_tasks` row;
    4. after [Pianifica]: one `active` row, its consent rows, and as many `granted` events;
    5. a second identical request, declined, leaves no row.
  - **Record** all of it in the verification file. Delete the tasks and the conversations.

### Task 2: Runs obey the consent, refusals fail the run, and existing tasks pause

**Files:** the Task 2 rows above. Tests:
- `internal/gateway/consent_test.go`;
- `internal/cron/handlers/agentjob_consent_test.go`;
- `internal/cron/upgrade_consent_integration_test.go`.

**Interfaces:**
- **Consumes** from Task 1: `consent.Consent`, `Store.TaskConsent`.
- **Produces:**
  - `gateway.WithTaskConsent(ctx context.Context, c consent.Consent) context.Context`;
  - `func (s *Store) TaskConsent(ctx context.Context, taskID string) ([]consent.Subject, error)`;
  - `func (s *Store) RecordConsentEvents(ctx context.Context, taskID, runID string, events []ConsentEvent) error`.

- [ ] **Step 1: Failing gateway tests:**
  - `TestTheConsentHoldsOnEveryProfile`, table over dev, local_trusted and single_user_hardened: a subject outside the consent is denied with Refusal=true and `reason=outside_consent`; inside it, allowed;
  - `TestAnEmptyConsentRefusesEverythingButToolSearch`;
  - `TestAListedDestructiveSubjectRunsWithoutACard`;
  - `TestADenyPolicyStillWinsOverTheConsent`;
  - `TestNoConsentOnContextKeepsTodaysPath`: a chat with a responder parks as before.
- [ ] **Step 2: Implement** `decideConsent(ctx, spec, raw, key) (Verdict, bool)` in `gateway/consent.go`. It is called first in `Decide` (`decide.go:74`), before `decideReviewedMessage` and the profile short-circuit. It also records the deny fact `{reason}` and increments the counter `scheduler_consent_refusals` (attribute `reason`), created beside `newPolicyDecisions` (`policy.go:56`). The tests pass.
- [ ] **Step 3: The handler.** `AgentJobHandler.Run` loads `TaskConsent(job.TaskID)`. A load error fails the run before the first model call: `TestAConsentLoadErrorFailsTheRun`. It sets `WithTaskConsent`; the drain collects refused end events (`ToolInvocation.Refused`); `Run` returns `refusedCallsError` naming each one, and writes the `refused` events. `runFailure` must not retry it.
  - **Tests:**
    - `TestARunWithARefusedCallSettlesFailed`, whose `last_error` contains `outside_consent: calendar__list_events`;
    - `TestARefusedCallIsNotRetriedAsTransient`.
- [ ] **Step 4: The upgrade migration and resume.**
  - **The migration** redefines 0150's two `paused_reason` CHECKs with `consent`. In the same migration:
    - `active` and `paused` agent_jobs become `paused`/`consent`, with an `upgraded_paused` event each;
    - `pending_approval` agent_jobs become `cancelled`.
  - **`ResumeTaskRow`** gains `AND paused_reason IS DISTINCT FROM 'consent'`. Every resume path then answers "this task needs re-approval" on a miss: the cockpit route, the CLI and the tool action.
  - `GO 'make sqlc'`.
  - **Tests:**
    - `TestTheUpgradePausesEveryAgentJobForConsent`;
    - `TestResumeNeverClearsAConsentPause`.
- [ ] **Step 5: Commit** `feat(scheduler): a run is held to its consent, and a refusal fails it`, then run the touched packages' tests.
- [ ] **Step 6: E2E on the VM.**
  - **The paused tasks.** Before the update, tell the operator in chat that their 2 active tasks will pause. After it, read-only SQL shows them `paused`/`consent`; the cockpit's resume is refused.
  - **Outside the consent.** Edit the Task 1 style `[aura-misura]` task's goal in the cockpit (PATCH, which still keeps it active until plan 2) to "… e controlla anche il mio calendario di oggi", then "run now". Expected:
    - the calendar call is refused;
    - the run reads `failed` with `outside_consent` in `last_error`;
    - a `refused` event exists;
    - Prometheus shows the counter moved.
  - **Record**, then clean up.

### Task 3: A consented send reaches its recipient; another recipient is refused

**Files:**
- `internal/consent/canonical.go`, for any spelling the E2E finds;
- `internal/gateway/consent.go`, the outbound branch;
- `internal/gateway/message_draft.go`, which skips the claim when the consent allowed the call;
- `internal/cron/handlers/agentjob_outbound.go`, the refusal line.

**Interfaces:** consumes Task 2's `decideConsent`.

- [ ] **Step 1: Failing tests:**
  - `TestRecipientsMatchAcrossSpellings` (Review Focus 4);
  - `TestAConsentedSendSkipsTheDraftClaim`;
  - `TestASendToAnotherRecipientIsRefusedNamingIt`, with `reason=recipient`;
  - `TestACalendarInviteIsBoundToItsAttendees`;
  - `TestTheRefusalLineNamesTheRecipient`, which asserts the text no longer contains "someone else".
- [ ] **Step 2: Implement.**
  - **In `decideConsent`,** for `Classify == Outbound`, compare `consent.Recipients(target, raw)` with the subject's set.
  - **When allowed,** for a draft-reviewed target, return the reservation the reviewed-send path uses: Destructive (`message_draft.go:39-49`). `decideReviewedMessage` does not run on that call.
  - **The refusal line.** Rewrite `outboundRefusedLine` (`agentjob_outbound.go:11`) to "A message to `<recipient>` was not sent: it is not among this task's approved recipients."
- [ ] **Step 3: Commit** `feat(scheduler): a consented send reaches the recipient the operator saw`, with the tests.
- [ ] **Step 4: E2E on the VM.**
  - **The summary mail.** "Run now" on a fresh `[aura-misura]` task from a Task 1 style trial (send to the operator's own address). Expected: run `completed`, no card, and the mail in the operator's inbox, read back by the agent through `calendar__search_emails` or the equivalent.
  - **Another recipient.** PATCH the goal to also send to a second address of the operator's own, one that is not in the consent, then run now. Expected: that send refused with reason `recipient`, naming the address; the first send still delivered; run `failed`.
  - **Record**, then delete the test mails' tasks and conversations. The mails stay in the inbox.

### Task 4: Domains for URL tools, MCP definition pins, and open-egress labels

**Split and trimmed.** On 2026-12-02 this task was split into 4a (domains and redirect hops, live on `28531655a`), 4b (the MCP definition digest) and 4c (the open-egress label). On 2026-12-03 the operator dropped 4b ("allora non facciamolo"): the spec's "The definition pin is dropped" paragraph gives the threat, what contains it and the cost. The digest steps below are not built; the dead `definition_digest` columns and `Subject.DefinitionDigest` are removed instead.

**Re-scoped again (operator, 2026-12-03: "io lascerei libero tutti i tool non distruttivi").** The spec's "the consent binds destructive calls only" paragraph replaces 4b and 4c. **Task 4b** is now: in a run only a Destructive-tier call is checked against the consent (sends still bound to recipients). Every other call runs, and the card lists only destructive subjects. The domain, open-egress and digest machinery is removed with its columns (one migration). The brief is `.superpowers/sdd/2026-12-01-trial-consent-core/task-4b-brief.md`. **E2E:** a run that reads the calendar and fetches a site not on its card completes, and a send to a recipient not on the card is refused `recipient`.

**Files:**
- `internal/web/transport.go` (or the fetcher's hop check, `internal/web/fetcher_bytes.go:22`);
- `internal/gateway/consent.go`, the egress and digest branches;
- `internal/agent/tools/spec.go`, which gains `DefinitionDigest string` and `OpenWorld bool`, both `json:"-"`;
- `internal/agent/mcptools/bridge_definition.go`, which computes both where `specFromToolDefWithPolicy` builds the spec (`bridge.go:162`); `OpenWorld` comes from `annotationOpenWorld` (`bridge_risk.go:317`);
- `internal/agent/tools/task_consent.go`, which shows the label and stores the digest.

**Interfaces:**
- **Produces:**
  - `tools.Spec.DefinitionDigest`, `tools.Spec.OpenWorld`;
  - `func consent.DomainAllowed(c Consent, tool, action string, host string) bool`, for the hop check.
- **The hop check** gets the consent from ctx (`gateway.TaskConsentFrom(ctx)`, exported in this task).

- [ ] **Step 1: Failing tests:**
  - `TestAWebFetchToAnotherDomainIsRefused`, with `reason=domain`;
  - `TestARedirectOffTheConsentedDomainIsRefused`: `golang.org` consented, a hop to `go.dev` refused when `go.dev` is not listed, using an `httptest.NewTLSServer` pair;
  - `TestTheDigestChangesWithTheSchemaNotWithOrder`: canonical JSON, key order ignored;
  - `TestAChangedDefinitionIsRefused` and `TestANullDigestOnAnMCPSubjectIsRefused`, both with `reason=definition_changed`;
  - `TestAnUnknownOpenWorldMCPToolShowsTheOpenEgressLine`.
- [ ] **Step 2: Implement** to make them pass. The egress branch compares `consent.Domains(target, raw)`; the hop check calls `DomainAllowed` per hop; the digest branch compares `spec.DefinitionDigest`, with the bridge's mount identity per the spec's open item.
- [ ] **Step 3: Commit** `feat(scheduler): bind URL tools to domains and MCP tools to their definition`, with the tests.
- [ ] **Step 4: E2E on the VM.**
  - **A domain.** A trial that fetches `golang.org`. Then PATCH the goal to fetch `https://golang.org/doc/` (it redirects to `go.dev`) and run now. Expected: the hop is refused with `domain`, naming `go.dev`.
  - **Open egress.** A trial that runs `shell_exec echo aura-misura` shows the open-egress line on its card.
  - **An MCP mounted for the task.** With the operator's go for the mount: in the trial, mount a small public MCP server through Aura's self-extension, use one of its tools, and schedule. Expected:
    - the card shows that tool ✓ with the open-egress line;
    - the consent row has a digest;
    - after the mount is removed and re-added with a changed tool definition (or, if no such server is at hand, after the digest row is altered on a disposable stack instead of the VM), a run is refused with `definition_changed`.
  - **Record.** The verification file closes with the plan's verdict and score, and what it does not prove. Then clean up.

### Task 5: No trial: the model schedules directly and the card carries no ✓/⚠

**Added 2026-12-03** (operator: "questo è da fare adesso"). This task implements the spec's paragraph "there is no trial". The brief is `.superpowers/sdd/2026-12-01-trial-consent-core/task-5-brief.md`.

**What it changes:**
- **The description:** the `task` tool tells the model to schedule an agent_job directly. It names only the destructive actions its runs need, with the recipients of each send.
- **The card:** each destructive subject is shown with its recipients and no mark, in Go, on Telegram and in the cockpit.
- **The removals, with their tests:** the trial-evidence path, `consent.Evidence`/`Mark`, the recipient merge, and `Subject.Tried`.
- **The migration:** it drops the `tried` columns. Its number is read at landing.
- **The fixture:** `deferred_manifest.json`'s `task` entry is updated, parameters included.

**E2E on the VM.**
- **A new task.** A `[aura-misura]` task is asked for in the cockpit. Expected:
  - no tool runs before `task schedule`;
  - the card lists only the send with its recipient and no ✓/⚠;
  - the Telegram card reads the same;
  - run now completes.
- **Record.** The verification file closes with the plan's verdict and score, and what it does not prove. Then clean up.

## After this plan

1. Push.
2. A whole-branch review (the CLAUDE.md review cadence), fixed in one wave.
3. The verification file closed at >9.8, or the gap named.
4. Plan 2 is written only after that, from the measured state.
