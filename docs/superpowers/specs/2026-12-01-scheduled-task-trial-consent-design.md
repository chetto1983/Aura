# Scheduled tasks are born from a trial: consent to what the trial used

Date: 2026-12-01.

**Status.** The operator approved the direction in chat on 2026-12-01 ("si", to the proposal "il task nasce da una prova in chat"), after the measurement in `docs/superpowers/verification/2026-12-01-scheduled-tasks-measured.md`.

**Supersedes** `2026-11-30-scheduled-task-consent-design.md` and its plan `docs/superpowers/plans/2026-11-30-scheduled-task-consent.md`. Neither was implemented (`grep DeliverCard internal cmd` finds nothing). The parts of that design that this one keeps are named where they are used.

**Audience.** Written for the builder who plans and implements it.

**Evidence:**
- **Code recon:** `.superpowers/sdd/2026-12-01-scheduled-task-trial-consent/recon.md`, read-only, with file:line, on master `f79e09a1e`. Every code claim below without its own citation comes from there.
- **Measurement:** the verification file above, tests T1-T8 on the lab VM, and 30 days of history.
- **Reference products:**
  - LibreChat `D:/tmp/LibreChat` at `b59574c6`;
  - Claude Cowork, from its public docs, both read on 2026-12-01.

## Threat before defence

- **What it protects.** A scheduled run reads content nobody vetted: mail, web pages, documents. A run steered by that content can call any tool in the registry.
- **From whom.** Whoever wrote that content.
- **What contains it today:**
  - **The box:** shell commands stay in the identity's box.
  - **Sends:** every send is refused in a run, the operator's own address included (`agentjob_outbound.go:11`, message review needs a claim a job never has).
  - **Destructive tools:** a Destructive-tier call is refused with nobody present, unless an identity-wide "always" grant exists.

  What nothing contains: Normal and Risky mutating tools run with no ask at all (`decide.go:29`, `gated` = Destructive only), for example PIM calendar writes, mail moves and memory writes.

**So the consent does two jobs:**
- it closes the open path: a run may call only what its trial used;
- it opens the one the operator asked for: a send to a recipient the operator saw in the trial.

## Why (measured)

- **The summary to yourself cannot be sent.** A task cannot send the operator their own summary by email (T4); the refusal even says "a message to someone else" (finding 2).
- **Refused runs look green.** A run whose only action was refused shows "completed" (T3, T4, T7b; finding 1).
- **An "always" grant is too wide.** A gated tool runs in a task only under an "always" grant, which also covers every chat. The one real failure in 30 days was that gap (2026-11-29), already closed by `aa804056a`.
- **Creation approval is a machinery of its own.** It runs to about 1,100 lines across 14 files (recon §1.2): a row written at park time, a resume decision, a sweep, a synthetic pause minted after 60 s, hourly reminders, the one-shot lapse.
- **Edits go unchecked.** Editing a task's goal needs no approval (T6).
- **The agent can name its tools.** In T8 the agent named, before scheduling, every tool its runs then used: 5 tasks of 5.

## Goals

1. **The trial.** An `agent_job` is scheduled only after the agent has done the work once, in the same conversation, with the operator present. Cards in the trial are the chat's ordinary cards. A send in the trial is the chat's message-draft card, which the operator sends or declines.
2. **One card.** The schedule call parks one card showing:
   - the goal and the cadence;
   - the tools the trial used;
   - for each send, its recipients.

   The button is **[Pianifica]**. The task row and its consent are created only when it is pressed, in one transaction. Decline creates nothing.
3. **During a run:**
   - **In the consent:** a call runs with no card, whatever its tier.
   - **Outside the consent:** a call is refused at once.
   - **Outbound calls** (a mail, a WhatsApp message, file or reaction, a calendar invite) run only to recipients in the consent.
   - **No consent, no run:** a run whose task has no consent refuses every call.
4. **After a refusal:** the run settles `failed`, naming what was missing. The operator gets the failure notice with **[Aggiungi al task]**, which adds the missing tool or recipient to the consent.
5. **Edits.** A goal edit suspends the consent: the task pauses with reason `consent` until the operator re-approves the same list in the cockpit, or re-schedules it from a new trial. A cadence or notify edit keeps it.
6. **Deletion.** The agent_job half of the creation-approval machinery is deleted. The `kind=message` half stays (recon §1.3).

## Non-goals

- **"Ask me first" in the middle of a run.** No measurement asks for it (2026-12-01): runs never park, so the 24 h window, server-side continuation, run conversations and the waiting run state of the 11-30 design are not built.
- **A lifetime on the consent.** It is the controller's call; the operator may overturn it. The consent is per task, its sends are bound to recipients, and cancel is one click. An expiry would need renewal notices and a renewal flow that nothing measured asks for.
- **MCP tool-definition pinning.** LibreChat's `binding_mismatch` is not built; the operator installs Aura's MCP mounts.
- **Scheduled messages (`kind=message`).** They keep their draft card and lapse, unchanged.
- **Reminders and system tasks.** They run no model and need no consent.

## Anti-goals (failures even if it "works")

- **A run executes a call outside its consent,** through a grant, a policy, a profile short-circuit or a fallback.
- **A task row exists before the operator pressed [Pianifica].**
- **The consent holds a tool the trial did not run.** The exception is the add button, which is the operator's own act.
- **A send goes to a recipient that is not in the consent.**
- **Two creation mechanisms live side by side** for agent_job after the upgrade.

## LibreChat / Hermes / Cowork

| Question | LibreChat (`b59574c6`) | Hermes (`0e389af6`, read 2026-11-30) | Cowork (docs, 2026-12-01) | Aura takes |
|---|---|---|---|---|
| What is approved at creation | The agent's fixed tool list, whole or tool by tool, with an ask-first subset and a lifetime (`packages/api/src/schedules/README.md`) | Nothing; "created paused" optional (`cron/jobs.py`) | Name, prompt, cadence and an approval mode; no tool list | The tools a **trial** used: measured, not ticked from a registry (Aura's agent has no fixed tool list) |
| A call outside it | Refused (`tool_policy_denied`) | Denied at once (`tools/approval.py` `_unattended_deny`) | Pauses on a prompt; declined after about 48 min or at the next run | Refused at once, with a notice and [Aggiungi al task] |
| How the list grows | Edit the schedule (re-grant) | — | "Allow for all scheduled runs", per task, run by run | [Aggiungi al task] from the failure notice |
| Edits | Any edit but pause/resume ends the grant | — | — | Goal edits suspend it; cadence and notify do not |
| Ask during a run | "Ask me first" pauses the run | Impossible | Default | Not built (non-goal) |

Measured on Aura (T8): the agent named, before scheduling, every tool its runs used. The trial makes that a measurement instead of a promise.

## Design

### The consent

- **A subject** is the gateway's `(tool, action)`: `subjectFor`, `gateway/scope.go:61-71`. `action` is present only for the tools in `multiplexedClassifiers` (`classify.go:32-39`).
- **An outbound subject** also carries a recipient set. It is any tool that delivers to a person, whatever its tier. Today's tools, read on 2026-12-01:

  | Tool | Recipient field(s) |
  |---|---|
  | PIM `send_email` | `to`, `cc` |
  | PIM `create_event`, `update_event` | `attendees`; empty means no outbound |
  | WhatsApp `send_message`, `send_file`, `send_audio_message`, `send_reaction` | `recipient` |

  The builder re-reads the mounted schemas at implementation and keeps this table in one Go map beside `bridge_risk.go`. `respond_to_event` and `delete_event` notify people the arguments do not name, so they are ordinary subjects: allowed only if the trial ran them, with no recipient binding.
- **Canonical recipients.** `messagedrafts` does not canonicalise recipients (`validation.go:230-255`), so the consent defines it:
  - **email:** trimmed and lowercased;
  - **WhatsApp:** a phone number or `<digits>@s.whatsapp.net` reduces to its digits;
  - **other JIDs** (groups `@g.us`, `@lid`): kept verbatim, trimmed.

  A call matches only if every recipient it names, canonicalised, is in the set.
- **Storage.** A new table `aura.scheduler_task_consents`, one row per subject:
  - `task_id` (FK, cascade), `tool`, `action` (default `''`), `recipients text[]` (NULL for a non-send subject);
  - `source` (`trial`, `added` or `cli`) and `granted_at`;
  - PK `(task_id, tool, action)`;
  - owner-isolation RLS like `gateway_approval_grants` (0099).

  A table, not a jsonb column, because [Aggiungi al task] inserts one row, and a recipient added to a send subject updates one row.
- **Migration.** One migration adds the table, the `paused_reason` value `consent` (with `0150`'s two CHECKs redefined), and the upgrade step below. Its number is `ls internal/db/migrations | tail -1` plus one at landing (0165 on 2026-12-01).

### The trial and the card (`task schedule`, kind `agent_job`)

- **The schema.** `task`'s schema gains `tools` for `kind=agent_job`: an array of `{tool, action?}`, required for an agent_job. It stays a flat object property, with no root enum or oneOf (`task.go:148`, DeepSeek 400s on them). The agent names what the task uses, as in T8.
- **The review.** The `task` tool implements `tools.CallReviewer` (`call_review.go:20`) for `schedule` with kind `agent_job`. It replaces `hostReviewApproval` for agent_job, so the parked-call path carries it on every profile (`llm_agent_approval.go:86,128`). `ReviewCall`:
  1. **Validates** the schedule as today (`validateSchedule`, delivery, cadence).
  2. **Checks the trial.** For each declared subject, it looks for a trial record in this conversation within the last 24 h:
     - **A subject that delivers nothing** needs an `end` row in `aura.tool_invocations` for that tool, with `status='ok'`. For a multiplexed tool the action is re-derived from `args_raw`.
     - **An outbound subject** needs one of two records:
       - a `message_drafts` row for that tool in this conversation, resolved by the operator (sent or declined). Its recipients come from the draft's effective args (`Draft.Review()`, `review.go:84-87`);
       - for a tool with no draft card, such as a calendar invite, an `ok` end row whose `args_raw` gives the recipients.
     - **Only chat rows count.** A scheduled run writes its ledger rows into the same origin conversation (`handlers/handler.go:192-196`). The job's end rows therefore carry `meta.scheduled_run_id`, a new key in the job's ledger metadata, and the trial query excludes any row that has it: a call nobody watched is never trial evidence.

     A new sqlc query selects by `conversation_id` and time window. None exists today (recon §4.2).
  3. **Does not park when the trial is missing.** If any declared subject has no record, `ReviewCall` answers not `Needed`. A `CallReviewer` can return only a review or an error (`call_review.go:20-46`), so it cannot answer with a directive. The call then executes, and `actionSchedule` runs the same check and returns the directive, in the pattern of `taskNotifyChoiceRequiredResult` (`task_directives.go:29-52`): it names the untried subjects and says, in substance, run them once now (a send drafts to its real recipient), then schedule again. Nothing is persisted.
  4. **Parks the card when the trial is complete.** It returns `Needed` with:
     - **Question and Presentation:** kind, cadence, first run, goal, and one line per subject, with recipients for outbound subjects, rendered through `approvaltext`;
     - **ExecuteArgs:** the model's arguments plus a top-level `consent` field carrying the measured subjects and recipients. It sits outside `payload`, so `classifyTask`'s keyword scoring of the payload (`scoring.go:80,95`) cannot move the tier, which a `CallReview` may not change. The model-facing schema does not offer `consent`;
     - **Binding:** a digest of `ExecuteArgs`;
     - **StandingAction:** `""`, so no "always" is offered.
- **The accept.** It executes `actionSchedule` with `ExecuteArgs`, which creates the task `active` and its consent rows in one transaction.
  - **`consent` is trusted only on an accepted call.** `actionSchedule` reads the field only when `tools.ApprovedCallFor(ctx)` authorizes exactly these arguments. Otherwise it treats the call as an unreviewed schedule: the directive, or a refusal. A model that writes `consent` itself gains nothing.
  - **The trial is checked once more,** inside `actionSchedule` before the insert. The records are append-only, so this costs one query and closes the gap between card and press.
  - **No row exists before.** A headless caller cannot create an agent_job.
- **The decline** creates nothing.
- **The pause** expires like any approval pause (the generic TTL sweep, `approval_expiry.go`, kept).
- **Not counted as trial evidence:**
  - `tool_search` is the loader, not a capability: it is never a subject and is always allowed in a run;
  - `task` itself is not counted.
- **Not tried in the trial.** A tool the trial could not reach, such as a send that fires only when an alert fires, is either exercised on purpose in the trial (the draft goes to the operator, who declines it) or left out and added later with [Aggiungi al task]. The description of `task` says so.
- **From a scheduled run.** A run that calls `task schedule` for an agent_job is refused (`OperatorRequiredError`), because nobody can approve a trial there.

### A run

- **The consent on the context, always.** `AgentJobHandler.Run` loads the task's consent and puts it on the run's context: a new gateway ctx value carrying task id and subjects, beside `WithResponder` and friends (`gateway/message_draft.go:13-19`).
  - **Every agent_job run carries one.** An empty consent is still a consent: every call is refused, `tool_search` excepted.
  - **A failed load fails the run** before the first model call.
  - **"No consent on ctx"** below therefore never describes an agent_job run.
- **The check in `Decide`.** It runs **before** the profile short-circuit (`decide.go:79-81`), as `decideReviewedMessage` already does, so it holds on every profile:
  1. **A consent on ctx:**
     - **subject not in it:** deny, recorded as a deny fact with `reason: outside_consent` and Refusal=true. The reason the model reads: "`<tool> <action>` is not in this scheduled task's consent: it was not run. Report it; do not retry."
     - **outbound subject in it:** allowed only if every recipient of the call, canonicalised, is in the subject's set. Otherwise deny, `reason: outside_consent`, naming the recipient.
       - **Draft-reviewed targets** (`send_email`, `send_message`): an allowed call **skips** `decideReviewedMessage`'s claim, and is reserved Destructive like a reviewed send (`message_draft.go:39-49`).
       - **The other outbound tools** go through the ordinary reservation.
     - **any other subject in it:** a deny policy still wins (`needDeniedByPolicy`), and a `needsPerson` subject (`mail_watch add_rule/correct`) is still refused. Otherwise the call is allowed with no card, whatever its tier, recorded as `approval_scope: consent`.
  2. **No consent on ctx:** the code path is unchanged (chats, and the tasks that are not agent_job).
- **Tool reviewers.** A tool's own reviewer (`CallReviewer`: `shell_exec`'s destructive patterns, `plugin_pack`) still refuses in a run with `OperatorRequiredError`. The consent answers the gateway's need, never a tool's own (11-30 spec ruling 3, kept).
- **The roster is unchanged.** Tools outside the consent stay visible to `tool_search`, so a refusal names what the run reached for, and [Aggiungi al task] can offer it.
- **`ask_user` in a run.** It keeps today's auto-reject (`agentjob.go:131-155`).
- **The outbound refusal line** (`agentjob_outbound.go:11`) names the recipient and says it is not in the task's consent. It no longer says "someone else", and it never claims a stranger when the recipient was the operator.

### Settlement, notice and [Aggiungi al task]

- **Failed when something was refused.** A run in which any call was refused by the gateway settles `failed`. This covers `outside_consent`, `no_approver`, `message_review` and tool-reviewer refusals. Its `last_error` names each refused subject: `outside_consent: calendar__send_email → someone@…`, `no_approver: …`.
  - The model's summary is kept as the run's summary.
  - The refusal is in the drain already (`ToolInvocation.Refused`, `agentjob.go:232`); settlement reads it instead of returning `nil`. This fixes finding 1.
  - It counts toward `AURA_SCHEDULER_PAUSE_AFTER_FAILURES`, so a task that keeps missing the same tool pauses itself (reason `failures`) instead of failing every day.
- **The run records its refused subjects.** A new nullable `agent_job_runs.refused_subjects jsonb` lists `[{tool, action, recipient?, reason}]`, in the same migration.
- **The notice** is the existing failure notice on the task's notify route (`dispatch_tell.go` `failureText`).
  - **On Telegram**, it carries one **[Aggiungi al task]** inline button per `outside_consent` subject, at most 3 and then "…in cockpit". This needs a new callback unique `aura_task_add` with data `<run id>|<index>` (the 64-byte cap, `hitl.go:~455-466`).
  - **The handler** checks that the linked account owns the task, then upserts the consent row: a new subject, or a recipient appended. The source is `added`.
  - **Other refusals** (`no_approver`, tool reviewers) get no button: adding to the consent would not change them.
- **Cockpit.** The scheduler board's run row shows the refused subjects with the same action: `POST /api/governance/scheduler/{id}/consent` with `{run_id, index}`. The board lists the consent, each subject with its source.
- **No automatic rerun.** The next fire uses the widened consent. The board's existing "run now" (`RunTaskNow`) is the way to try at once.

### Edits and re-approval

- **PATCH** (`governance_write_scheduler.go:183-222`) keeps its fields:
  - **a changed goal** (the payload) sets `status='paused', paused_reason='consent'` in the same statement;
  - **a schedule or notify change** keeps the consent and the status.
- **`POST …/{id}/approve`** on an agent_job paused with reason `consent` re-activates it with its stored consent. The board shows the list before the button. On a task with no consent rows it answers 409 "re-schedule it from a chat trial".
- **Resume never clears a `consent` pause.** `ResumeTaskRow` (`scheduler_tasks.sql:226-229`) re-activates any paused task today. It gains `AND paused_reason IS DISTINCT FROM 'consent'`. The cockpit's `/resume`, the CLI's `task resume` and the model's `task resume` then answer that the task needs re-approval. Only approve re-activates it, with the list shown.
- **No cockpit route edits the list,** other than [Aggiungi al task]. A different list is a new trial in chat: the agent schedules a new task, and the old one is cancelled.

### CLI

`aura task schedule --kind agent_job` requires `--tools tool[:action][=recipient,...]`, repeatable. It creates the task `active` with consent rows whose source is `cli`. The operator typed the list, so there is no trial and no approve step. This is the 11-30 controller's call, kept. `aura task approve` remains only for re-activating a `consent` pause.

### Deleted (each confirmed by a grep over callers at the time, not from this list)

These go for agent_job; `kind=message` keeps its half (recon §1.3):
- **Park and resume:** the park-time row and `hostReviewApproval`'s agent_job branch (`task_approval.go:86-125`), `scheduledTaskDecision` (`runner/scheduled_task_resume.go`) and `ResolveChatTaskApproval`.
- **Card text:** the agent_job part of `approvaltext` `derive*Scheduled*`.
- **Sweeps:** `sweepApprovalReminders`, `approvalMintGrace`, `MintApprovalPause` and `approvalPauseEnsurer`'s non-message branch; the agent_job branches of `deliver_lapsed.go`.
- **The Telegram push:** `DeliverApproval` and `approvalPromptText`, if no message path uses them.
- **Schema:** `approval_reminded_at` (column, selects and sqlc); `AURA_SCHEDULER_APPROVAL_REMINDER_SEC` and `AURA_SCHEDULER_APPROVAL_GRACE_SEC` (compose, `.env.example`, code).
- **The board:** the pending-approval badge for agent_job.
- **Tests:** the tests that pin those behaviours (recon §9.1) are deleted with their code, or rewritten when the behaviour changes. Each such commit says which and why.

### Prompts and descriptions

- **`task`'s description** (`task.go:163,181,183,187`) drops these sentences:
  - "resolves its own tools when it runs";
  - "cannot send a message to anyone other than the operator";
  - "waits for approval … reminded".

  It says instead: do the work once now, so the operator sees it; then schedule with `tools` naming what you used; a run may use only those, and may send only to the recipients the operator saw.
- **The system prompt's** "Delegating is not doing" paragraph (`prompt.go:61`) gains one exception: a scheduled agent_job is first done once, now. Hand-offs and swarm delegation are unchanged.
- **The job's own context** (`agentjob.go:42-45`) adds: "Only the tools this task was approved for will run; a refused call is reported, not retried."
- **English only** (operator rule).

### Upgrade

- **In the migration:**
  - **`active` and `paused` agent_jobs** become `paused` with reason `consent`. They have no consent rows.
  - **`pending_approval` agent_jobs** become `cancelled`.
- **In a one-time step at the first start after the upgrade,** recorded so it never runs twice. SQL cannot do this part: expiring a pause writes an answer through the Runner (`runner_expire_approval.go`).
  - The open creation pauses of the cancelled tasks are expired with an explanatory answer, so no card points at the deleted mechanism.
  - The operator gets one notice per affected task, on its notify route. The notice names the goal and says the only way back is to ask Aura in chat to do it once and schedule it again. No consent is derived from past runs: they ran with nobody watching, which is exactly what is not trial evidence.
- **Nothing runs on the old rules after the upgrade.** An upgraded task has no rows, so approve answers 409 and resume refuses. If one ran anyway, its empty consent would refuse every call.

## What done means

Measured on the running stack, then on the lab VM, with a file in `docs/superpowers/verification/`:
1. **Trial and card.** In chat, the agent:
   - does a task once, including a mail to the operator's own address, which the operator approves as a draft;
   - schedules it;
   - gets one card listing the tools and the recipient. [Pianifica] creates the task `active` with that consent, and no row existed before.
   - **Decline** leaves no row.
   - **A schedule call with an untried tool** gets the directive and parks nothing.
2. **The summary mail.** The run sends the summary to the operator's address, with no card, and the mail arrives (T4 inverted).
3. **Outside the consent.** A run reaches for a tool outside its consent:
   - the call is refused;
   - the run reads `failed`, naming it;
   - the notice arrives on Telegram with [Aggiungi al task];
   - pressing it adds the subject, and the next "run now" uses it.
4. **A send to an unlisted recipient** is refused, and the refusal names the recipient.
5. **Edits.** A goal edit in the cockpit pauses the task with reason `consent`. The approve button re-activates it with the same list. A cadence edit does not pause it.
6. **Every profile.** The consent check holds on `dev` as on `single_user_hardened`: a unit test per profile.
7. **Upgrade.** The VM's existing agent_jobs come up paused with reason `consent`, and the operator is told once.
   - **Approve** answers 409 on them, and **resume** refuses them.
   - **The way back:** re-scheduling one from a chat trial brings it back.
8. **Fail closed.** Both are pinned by tests:
   - a run of a task with zero consent rows refuses every call;
   - a schedule call whose only evidence is a row written by a scheduled run (`meta.scheduled_run_id`) gets the directive, not a card.
9. **Deleted code.** A grep for the deleted symbols returns nothing.
10. **Gates** (prd.md §18):
   - coverage ≥ 85% on the matrix;
   - mutation ≥ 70% on the new gateway rule and on settlement;
   - race clean, no goroutine leak.

## Decisions taken by the controller (the operator may overturn them)

- **The trial** is checked from records: tool_invocations and resolved drafts, in the last 24 h of the same conversation. The agent declares the list, and the server keeps only what ran.
- **No lifetime,** and no ask-first.
- **A run with any gateway refusal** settles `failed`, and counts toward the pause-after-failures counter.
- **The consent allows a listed Destructive subject** with no card. A deny policy and a tool's own reviewer still win.
- **Storage:** a side table, not a jsonb column.
- **The CLI** creates an agent_job with its consent and no approve step.
- **A goal edit** suspends the consent; re-approval reuses the stored list.

## Decisions after the builder check (2026-12-01, controller's calls; the operator may overturn them)

The builder check asked 6 questions and found 2 claims the code contradicted. Both claims are corrected above, and the rulings are folded into the design:
1. **Fail closed.** Every agent_job run carries a consent, even an empty one. Resume never clears a `consent` pause.
2. **Recipient binding by delivery, not by draft support.** Every tool that delivers to a person is recipient-bound: the WhatsApp file, audio and reaction sends, and calendar invites. Tools that notify people their arguments do not name (`respond_to_event`, `delete_event`) are ordinary subjects.
3. **Canonical recipients** are defined by the consent, because `messagedrafts` does not define them: email lowercased, a WhatsApp number reduced to digits.
4. **Trial evidence is chat-only.** A scheduled run's ledger rows carry `meta.scheduled_run_id` and never count as evidence.
5. **The directive comes from `actionSchedule`, not from the review.** The consent travels in a top-level `consent` field outside `payload`, so the tier cannot move; it is trusted only on an accepted call; the trial is re-checked before the insert.
6. **Upgraded tasks come back only through a chat trial.** No consent is derived from unattended runs. Pause expiry and the notice run in a one-time startup step, not in SQL.

## Open for the builder

- **The exact sqlc queries** for the trial check (window, multiplexed action from `args_raw`).
- **Rendering:** how the card renders long recipient lists inside `approvaltext` limits.

## What this design does not settle

- **The miss rate.** How often real runs reach for a tool the trial did not use. T8 measured declarations on 5 tasks, not trials on real workloads. The first two weeks of runs on the VM answer it. If [Aggiungi al task] is pressed often, the trial check needs widening.
- **Retention** of the `refused_subjects` history.
