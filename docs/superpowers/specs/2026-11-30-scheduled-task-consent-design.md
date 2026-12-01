# Scheduled tasks run on a consent: what they may use is approved when they are made

> **Superseded on 2026-12-01, never implemented.** After the measurement in `docs/superpowers/verification/2026-12-01-scheduled-tasks-measured.md`, the operator chose a trial-based design: `2026-12-01-scheduled-task-trial-consent-design.md`. This file stays as the record of the earlier decision.

Date: 2026-11-30.

**Status.** The operator decided each point below in chat:
- "facciamo come librechat";
- the agent proposes the tools;
- one conversation per run;
- a 24 h wait with no reminders;
- existing tasks are paused;
- the run becomes a real chat turn.

**Origin.** It closes Task 17 of `docs/superpowers/plans/2026-11-27-unified-tool-approval.md`, the "fold task schedule approval" ruling. The ruling is written in `docs/superpowers/specs/2026-11-27-unified-tool-approval-design.md` as its Phase 3 ruling.

**Audience.** Written for the builder who plans and implements it.

**Evidence (read-only recon with file:line):**
- `.superpowers/sdd/2026-11-27-unified-tool-approval/task-17-recon.md`: approval of scheduled tasks today.
- `.superpowers/sdd/2026-11-27-unified-tool-approval/task-17-recon-2.md`: what a server-side turn, the gateway, Telegram and the sidebar can do today.
- The two reference products, read the same day:
  - LibreChat `D:/tmp/LibreChat` at 4700c44 (2026-11-19);
  - Hermes Agent `D:/tmp/hermes-agent` at 0e389af6 (2026-11-29).

## Why

An `agent_job` is a goal the model runs later, with nobody watching. Today Aura protects it in two places that do not
fit together.

**At creation**, the operator approves a card that names the goal and the cadence and nothing else. The task then runs
with the whole registry, minus `swarm_spawn`.

**Waiting for that approval** costs a machinery of its own, about 790 lines plus SQL:
- the task row is written at park time;
- a resume hook flips it;
- a sweep mints a synthetic pause after a 60 s grace;
- an hourly Telegram reminder follows;
- a lapse cancels a one-shot that was not approved in time;
- a 48 h pause expiry leaves the row pending and lets the sweep mint again.

**At run time**, a call that needs approval is denied at once: no responder means `needNoApprover`. So a task either
fails the step that matters or holds an "always" grant that covers every chat as well.

**Editing** an approved task in the cockpit rewrites its goal and keeps it active. Nobody approves the new goal.

LibreChat solves the same problem with one idea: **the owner approves what the schedule may use when it is made.**
- A tool outside that consent is refused.
- A tool marked "ask me first" pauses the run with the same card as a chat.
- The consent ends at a deadline or on an edit.

The operator chose it over Hermes's deny-at-once and over Aura's current model.

## Goals

1. **The proposal.** `task schedule` for an `agent_job` carries the tools the task may use, as `(tool, action)` subjects, and the subset that must ask first. The agent proposes them.
2. **The card.** One card approves the goal, the cadence and that list together. Accepting it runs the original `task schedule` call, which creates the task `active` with its consent in one transaction. No row exists before the accept.
3. **Each run** is a new conversation, driven by the same runner turn as a chat. Inside it:
   - a call outside the consent is refused at once with a plain reason;
   - an ask-first call parks with the chat's card, is pushed once to Telegram, and waits at most 24 h;
   - a call inside the consent runs without asking.
4. **After the answer.** Accept, edit or reject continues the run server-side, with no client open. A lapse ends the run as "not approved in time", and the next run starts normally.
5. **Lifetime.** The consent lasts 30 days. Any edit of the goal, the tools or the cadence voids it. Pause and resume do not.
6. **The old machinery is deleted:** the park-time row, the creation sweep, the reminders, the lapse, and the separate `agentjob.go` loop with its `ask_user` auto-reject. One mechanism remains.

## Non-goals

- **Scheduled messages** (`kind=message`) keep their own message-draft card and lapse. The unified-approval spec already excludes them.
- **Reminders and `backup_postgres`.** They run no model and need no consent. Their creation card stays the `task schedule` card whenever their payload scores Risky or Destructive.
- **No per-call memory of approvals.** An ask-first approval names one call and never carries to the next run (LibreChat: "Approvals do not carry over").
- **No MCP tool definition pinning in v1.** LibreChat pins each consented MCP tool's definition and asks again when it changes. Aura's MCP mounts are installed by the operator, so this is recorded as an open item, not built.
- **No retention policy** for run conversations in v1. See "What this design does not settle".

## Anti-goals (failures even if it "works")

- A run that **executes a call outside its consent** because a grant, a policy or a fallback let it through.
- A run that **waits forever**, or wakes the operator more than once per paused call.
- **Two mechanisms living side by side:** legacy tasks running on the old rules after the upgrade.
- **The model relaying the approval** (copying a question into `ask_user`). The host parks, shows and runs, as the unified-approval spec requires.
- **A Telegram answer that resumes the wrong conversation.** Today the Telegram resume targets the chat's own conversation (bot_dispatch_hitl.go:197-213).

## LibreChat / Hermes

| Question | LibreChat (4700c44) | Hermes (0e389af6) | Aura takes |
|---|---|---|---|
| Approval at creation | Consent in the same insert as the schedule: whole agent or tool by tool, `askTools` subset, own lifetime, voided by any edit but pause/resume (`packages/api/src/schedules/README.md`, "A schedule authorized as it is created") | None; optional "created paused", resumed by the operator (`cron/jobs.py`, `website/docs/user-guide/features/cron.md` "Creating a job paused") | LibreChat, tool by tool; the agent proposes the list (operator's choice A) |
| Call outside what was approved | Refused (`tool_policy_denied`/`consent_missing`); the run still answers without it | Denied at once (`approvals.cron_mode: deny`, `tools/approval.py` `_unattended_deny`) | Both agree: refused at once |
| A call that must ask | Pauses the run with the chat's approval machinery; the schedule shows "Needs approval" linking to the conversation; the MCP-call layer, not the hook, is the authority | Not possible: nobody can answer | LibreChat; the gateway is the authority |
| How long it waits | `checkpointer.ttl`, 24 h default, then reclaimed; no reminders (`packages/data-provider/src/config.ts:1574`) | — | LibreChat: 24 h, one push, no reminders |
| Tools the model sees | Only granted MCP tools are defined for the model (`narrowScheduledMCPTools`) | All | LibreChat: the run's roster holds only consented tools |
| Where "ask" can't be answered | "Ask me first" not offered at all | — | LibreChat: a creation path with nobody to answer cannot mark ask-first (see CLI below) |
| Prompt-injection scan of the goal | — | Strict scan at create/update and of the assembled prompt at fire, because cron auto-approves (`cron/scheduler_prompt.py`) | **Not taken.** In Aura the goal is read by the operator on the card, and the run can only use consented tools. A scan adds false positives without closing the real path (injected content the run reads at fire time, which a goal scan does not see). |
| Interrupted run | Settled by its owner process | Stays paused for operator review | Unchanged: Aura's `unknown_recovery` |

## Approaches (decided)

1. **The run becomes a real conversation turn: chosen.** The scheduler opens the run's conversation and drives it through the runner, the same engine as a chat. Parking, cards, answers and continuation are the chat's. The `agentjob.go` loop goes away, so there is one mechanism.
2. **Keep the `agentjob.go` loop and teach it to park: rejected.** It is cheaper at first, but it leaves two loops that can park, which is the duplication the unified-approval work removes.

LibreChat runs a schedule as a new chat for the same reason.

## Design

### The consent

**A subject** is `(tool, action)`, the same subject the gateway's policies and grants use (`grantSubject`, gateway/scope.go:47-60).
- The action is present only for the tools in `multiplexedClassifiers`: `skill_manage`, `task`, `swarm_spawn`, `board`, `plugin_pack`, `mail_watch` (classify.go:32-39, scope.go:62). That is not every tool flagged `Multiplexed`. Validation and matching use that map, or a consented subject never matches a call.
- A consent is two sets: `allow`, and `ask` ⊆ `allow`.
- It has `granted_at` and `expires_at` (= granted_at + 30 days).

**Storage** is the builder's call between columns on `aura.scheduler_tasks` and a side table keyed by task. Constraints:
- every `agent_job` that is `active` has a consent;
- an edit clears it in the same statement that changes the goal, tools or cadence;
- the migration number is assigned at landing (`ls internal/db/migrations | tail -1`; 0164 on 2026-11-30).

**Expiry.** At `expires_at` the scheduler stops firing the task. It sets `status='paused'` with a new `paused_reason` `consent`, which needs a migration widening the CHECK; the reason is required by the `(status='paused') = (paused_reason IS NOT NULL)` invariant. It sends one notice on the task's notify route. Renewing re-approves the same list for another 30 days, from the cockpit or by asking Aura.

### Creation (`task schedule`)

**The tool's schema** gains `tools` for `kind=agent_job`: an array of `{tool, action?, ask?}`. It is required for an agent_job. It stays a flat object property, with no root enum or oneOf (task.go:148: those 400 on DeepSeek).
- Validation refuses at once:
  - an unknown tool;
  - an action the tool does not have;
  - `ask` on a non-mutating subject;
  - an empty list.
- The arguments pass `storedjson.Check` like every parked call (Task 14).
- The description stops saying that a job "resolves its own tools when it runs" and "cannot ask anyone anything". It says what the list means and that a run can stop for an ask-first call.

**Approval is a parked call of `task schedule`.** The unified mechanism carries it: a `CallReviewer` on the task tool, not the `HostReviewer` seam.
- The card shows kind, cadence, first run, goal, the allowed subjects, and the ask-first subjects, through `approvaltext.LineCard`.
- Accept runs the stored arguments, which create the task `active` with its consent in one transaction.
- Decline creates nothing.
- The pause expires like any approval pause.

When approval is required, as today:
- every agent_job;
- any payload scored Risky or Destructive.

**Deleted:**
- the park-time row (task_approval.go:104-110);
- `scheduledTaskDecision` (scheduled_task_resume.go);
- `deriveScheduled*` (approvaltext/presentation.go);
- the reminder sweep, mint and push (deliver_approval.go, runner_mint_approval.go, serve_scheduled_approval.go);
- the one-shot lapse (deliver_lapsed.go and store_approval.go, agent_job part);
- `approval_reminded_at`;
- `origin_tool_call_id`, if nothing else uses it;
- `AURA_SCHEDULER_APPROVAL_REMINDER_SEC` and `AURA_SCHEDULER_APPROVAL_GRACE_SEC`;
- `HostReviewer`, if messages no longer need it.

The builder confirms each deletion with a grep over callers, not from this list.

**From a run.** A scheduled run that calls `task schedule` parks like any chat, because it has a responder.

**CLI** (`aura task schedule`) is the operator's own act. It takes `--tools` (and `--ask`), and an agent_job is created `active` with its consent, with no separate `aura task approve` step.
- An `--ask` subject is accepted only if the run can park, which it always can, since runs are turns.
- **Controller's call:** today the CLI creates `pending_approval`. Since the operator typed the list, the extra step only adds a mechanism.

**Cockpit.** There is no create route (unchanged).
- The edit route (`PATCH /api/governance/scheduler/{id}`) changes cadence, goal and notify, never the tool list.
- Any edit voids the consent and sets the task `pending_approval`.
- `POST …/{id}/approve` re-grants the stored list for 30 days. The cockpit shows the list before the button.
- Changing the tool list goes through Aura, as a new `task schedule` call replacing the task, or an `edit` action if the builder finds that simpler. Either way it is a new card.

### A run

**Start.** On fire, the scheduler:
1. opens a new conversation owned by the task's identity, titled `<task name> · dd/mm HH:MM` (60 runes max, task_home.go:11);
2. links it to the task and the run (the builder chooses a nullable `scheduled_task_id` column on conversations, or metadata exposed in the DTO; the snapshot trigger on metadata, 0047:26, argues for the column);
3. starts a turn through `agui.Server`'s detached run registry, so an open cockpit sees it live;
4. uses the goal as the user message, framed as the scheduled task's instruction;
5. binds the idempotency operation to `ScopeSchedulerRun` (cron/dispatch.go:253).

The handler-specific `ask_user` auto-reject and the flat `agent_job-<runID>` session go away. An `ask_user` in a run parks like any clarification and gets the same 24 h window.

**Roster.** The run's registry holds only the consented tools plus `tool_search` (which can load only those). This needs a per-turn registry in `Runner.buildAgent` (runner.go:471), the counterpart of `tools.Without`.

**Budget.** The task's `step_budget` and `AURA_AGENT_JOB_MAX_DURATION_SEC` reach the turn through a per-turn budget option, which `buildAgent` lacks today (runner.go:454).

**The gateway is the authority.** A new ctx value carries the consent. `needFor` (gateway/review.go:74-101) reads it, in this order:
1. deny policy → denied, as today;
2. subject not in `allow` → denied at once, as "outside this task's consent: `<tool> <action>`". This is a new need, recorded like `needDeniedByPolicy`;
3. subject in `ask`, or an identity `ask` policy on it → the call parks;
4. subject in `allow` → approved by the consent, with no card even when Destructive. This is "consent = approval", the controller's call.

The roster filter is convenience. This check is what stops a call. A non-mutating call outside the consent is refused the same way (LibreChat refuses ungranted tools whatever they do).

**Parking** uses `withholdForApproval` unchanged: the runner's turn has a responder (runner.go:462). The pause carries a 24 h window, so a per-pause expiry is needed. A nullable `paused_states.expires_at`, preferred over the global TTL by the lazy check (`askuser/store.go:234`) and by the expiry sweep query (`ListExpiredPendingApprovals`), is the recon's recommendation.

**One push.** When a run's turn parks, the operator gets one Telegram message with the card and its buttons, on the task's notify route and recipients.
- `ApprovalChannel.DeliverApproval` today renders only fixed task-creation text (telegram/deliver.go:~215), so it is generalised to render the parked call's card.
- `Dettagli` must find the pause by token across conversations, not only in `convID(chatID)` (hitl.go:247).

**Continuation.** After `SubmitAnswer` returns `OutcomeContinue` on a run conversation, the server starts the continuation turn itself. This holds whether the answer came from the cockpit or Telegram.
- Today nobody does it for a conversation nobody has open (approvals_api.go, bot_dispatch_hitl.go:197-213).
- The Telegram resume must continue the pause's own conversation.
- An open cockpit tab may also call `resumeRun`. The thread lock makes the second start a no-op (409), which is the existing guard.
- Accepted calls then run well inside `acceptedRunWindow` (30 min, tool_approval_open.go:20-22).

**Lapse.** At 24 h the pause expires through the existing `ActionExpired` path. The run is then settled as failed: "not approved in time". Fires that came due while it waited were skipped (ruling 12). The next fire after the lapse runs normally.

**The run ledger.** A run spans several turns, so `agent_job_runs` cannot be completed when the first turn returns.
- It gains a state for "waiting on the operator" (a CHECK widening). Heartbeat recovery must not treat that state as crashed.
- The run is settled when a run-conversation turn ends with no pause open: `completed`, or `failed` with the run's error. Expiry also settles it.
- `complete`, `scheduleRetry`, `recordOutcome` and `notify` (cron/dispatch.go:181-231) move to that settlement point.
- A transient-failure retry stays as today, for a first turn that failed before any mutating call.
- `paused_state_token`, unused today, may point at the open pause.

**Results.** The run conversation holds the whole transcript. The notice on the notify route links to it.
- **Controller's call:** the report is no longer appended to the origin conversation (`recordToOrigin`, dispatch_record.go:35-60). The result now has its own conversation, and one place for it beats two.
- The operator may overturn this.

### Sidebar

The cockpit groups run conversations under their task in a "Scheduled tasks" section, collapsed, newest run first. They stay out of the recency groups (ConversationSidebar.tsx:195-220).
- This needs the conversation-to-task link in the list API.
- Search, archive and delete work on them as on any conversation.

### Upgrade

The migration that adds the consent also handles existing tasks.
- Every `agent_job` that is `active`, or `pending_approval` without a consent, becomes `paused` with reason `consent`.
- The operator is told once, on each task's notify route, which tasks need re-approval and that asking Aura to re-schedule them is the way.
  - **Builder's call:** rows queued in the migration if the notification schema allows it, otherwise a one-time notice at first scheduler start, recorded so it is never sent twice.
- Existing creation pauses (`scheduled_task_approval` resume context) are expired with an explanatory answer, so no card points at a deleted mechanism.
- Nothing runs on the old rules after the upgrade.

## What done means

Measured on the running stack and then on the lab VM, with a verification file in `docs/superpowers/verification/`:
1. **Creation.** The agent schedules an agent_job with three subjects, one of them ask-first. One card shows all of them. Accept creates the task `active` with its consent, and there is no row before the accept. Decline leaves no row.
2. **Outside the consent.** A run calls a tool outside its consent. It is refused at once with the consent reason, and the run finishes and reports.
3. **Ask-first.** A run hits its ask-first subject:
   - the run's conversation shows the card and Telegram receives one message;
   - accepting from Telegram, with no cockpit open, continues the run to completion in its own conversation;
   - the same with a reject.
4. **Lapse.** An unanswered ask-first pause lapses at the window. Measured with a shortened window on a disposable stack, never by waiting 24 h on the VM. The run settles "not approved in time", and the next fire runs.
5. **Edit.** A cockpit edit of the goal voids the consent; the task does not fire until re-approved.
6. **Expiry.** An expired consent pauses the task with reason `consent` and sends one notice.
7. **Upgrade.** Existing agent_jobs come up paused with reason `consent`, and the operator is told once.
8. **Deleted code.** The creation sweep, mint, reminders and lapse are gone (a grep for their symbols returns nothing), and so is the `agentjob.go` loop.
9. **Gates.** Prd.md §18 gates: coverage ≥ 85%, mutation ≥ 70% on the new gateway rule and the settlement, race clean, no goroutine leak.

## Decisions taken by the controller (the operator may overturn them)

- The consent unit is the gateway's `(tool, action)` subject.
- The consent lasts 30 days.
- Consent = approval for listed subjects. A deny policy still wins. An ask policy turns the subject into ask-first.
- The cockpit edits cadence, goal and notify, not the tool list. Any edit voids the consent.
- The CLI creates an agent_job active with its consent, with no approve step.
- The run's report lives in its own conversation and is not appended to the origin conversation.
- Hermes's prompt-injection scan is not adopted (reason in the comparison table).

## Decisions after the builder check (controller's calls; the operator may overturn them)

The builder check (2026-11-30) asked 11 questions and found 4 claims the code contradicts. These rulings answer them and override any earlier line of this spec that disagrees.

1. **A run turn is any turn in a conversation linked to a task.** The Runner looks the link up on every turn, not only on the scheduler's fire ctx. This covers:
   - the continuation after an answer;
   - a cockpit tab's resume;
   - a steer or wake follow-on;
   - the operator typing into a run conversation.

   **Which consent applies:** each turn applies the task's **current** consent, as LibreChat's completion turn resolves the grant again.
   - When an accepted call runs, the gateway re-checks it against the current consent (LibreChat: "Execution rechecks ... current grant before invocation").
   - If the task was edited, cancelled, or its consent expired while the card waited, the accepted call is refused with that reason.
2. **The consent check is not part of the Strict gate.**
   - **Every profile:** it runs on every profile (dev, local_trusted, Strict). It is a property of the task, not of the deployment's approval policy. It runs at the call wherever the gateway is consulted, including the paths that return before `needFor`.
   - **`server_production`:**
     - it keeps its rule: a gated call is denied before any grant (review.go:104-107, parent spec amendment 2);
     - a consented Destructive subject is still denied there;
     - creation refuses `ask` subjects with a reason, because nobody can approve them (LibreChat: "a tool nobody can approve would only ever be refused").
   - **Calls that need a person** (`mail_watch` add_rule and correct, decide.go:40-51) stay refused in a run. A run turn counts as having no person present for those calls, but the ask-first park still works, because it is a separate need.
   - **A deliberate change to the parent spec.** Its "Who never parks: … agent_job" (unified-tool-approval-design.md:165) is changed on purpose. The test that pins it is rewritten in the same commit, and the commit says why.
3. **"Consent = approval" answers the gateway's need only.**
   - **Tool reviewers still park:** a tool's own reviewer still parks inside a run (`shell_exec`'s destructive patterns, `plugin_pack`, `task cancel`; llm_agent_approval.go:129-138), as the parent spec's decision 2 says a grant never answers a tool's own need. Such a card gets the run's window and push.
   - **Sends to other people are ask-first only (operator's answer, 2026-11-30: "1 B").**
     - A run may send to other people only when the send subject is in the consent's `ask` set. Creation refuses such a subject in `allow` without `ask`.
     - The send parks as the existing message-draft card (llm_agent_message_draft.go), with the run's window and push. The operator approves the draft and it goes.
     - Without that consent, a send stays refused, as today (agentjob_outbound.go).
     - The message-draft park needs a responder (llm_agent_message_draft.go:33-35), which a run turn has.
4. **Run cards offer "once" only.** "Session" and "always" would write grants other chats use, and ask-first approvals never carry over.
5. **`ask_user` is not in a run's roster.** A run asks only through ask-first cards. This also avoids clarification pauses, which the approval sweep never expires (paused_states.sql:50), and Telegram free-text answers, which resolve against the chat's own conversation.
   - This replaces the earlier line "An `ask_user` in a run parks like any clarification".
6. **The push goes to the identity's Telegram approval channel**, whatever the notify route is, as `pushApproval` does today. With no Telegram, the card is only in the cockpit's approvals list and in the run conversation.
   - **Quiet hours:** the push is sent at once, as a silent message (Telegram `disable_notification`). Holding it would eat the 24 h window.
7. **Server-side continuation covers every conversation, not just run conversations.**
   - After `SubmitAnswer` returns `OutcomeContinue` on a conversation with no live run, the server starts the continuation turn. This holds for chats too.
   - Otherwise a creation card accepted from the cockpit list with the conversation closed, or after `acceptedRunWindow` (30 min), creates nothing. That is already true today for any parked chat call.
   - The thread lock makes a racing client resume a no-op.
   - This replaces "the builder should not widen it" in "What this design does not settle".
8. **Renewal.**
   - The tool list survives an edit; only its validity is cleared.
   - A notify-only edit does not void the consent, because notify is not what runs. A goal, cadence or tool-list edit does.
   - The cockpit approve route activates both `pending_approval` and `paused` with reason `consent`, for another 30 days.
   - Through Aura, a new `task` action `renew` parks a card for the operator. Aura never renews by herself.
9. **`keep_results` is kept.** The run writes its result log when it settles. The daily briefing's baseline depends on it (2026-10-09-daily-briefing-design.md:50).
10. **The budget is per run.**
    - Steps are shared across the run's turns, as today across auto-reject re-runs (agentjob.go:78).
    - `AURA_AGENT_JOB_MAX_DURATION_SEC` bounds each turn's working time. Time spent waiting on a card does not count.
11. **A lapse is not a failure.** It does not count toward `recordOutcome`'s pause-after-failures counter. It is recorded as "not approved".
12. **One waiting run per task (operator's answer, 2026-11-30: "2 B").**
    - The advisory lock `Claim` holds for a run (claim.go:29-46) is released when the run's turn parks, so no connection is held for 24 h.
    - While a run of the task is waiting on the operator, a new fire is skipped. It records a skipped run whose reason names the waiting run's conversation, and sends no push.
    - The schedule advances as usual.
    - This replaces "a pause does not block the next run" in the run design above.

## Open for the builder

- Where the consent is stored: columns or a side table.
- How a conversation links to its task: a column, or metadata plus DTO.
- How the upgrade notice is delivered once.
- Whether changing a task's tool list is a replacing `schedule` or an `edit` action.

## What this design does not settle

- **Retention of run conversations.** An hourly task makes 24 a day. The sidebar grouping hides them, but storage grows. A retention rule is a later decision, measured on the VM's real task mix.
- **MCP tool definition pinning** (LibreChat's "definition pin").
- **Server-side continuation:** settled by ruling 7 of "Decisions after the builder check". It covers every conversation.
