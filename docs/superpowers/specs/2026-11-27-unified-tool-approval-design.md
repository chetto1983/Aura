# One approval mechanism: the host parks the call, shows the card, runs the original

Date: 2026-11-27. Status: approach approved by the operator in chat ("sì", option 1). Written for the builder who
plans and implements it. Evidence:
- `.superpowers/sdd/approval-unify/current-state-map.md`, the map of every approval path today with file:line;
- `.superpowers/sdd/approval-unify/hitl-research.md`, the industrial pattern with sources;
- `docs/superpowers/verification/2026-11-27-task-cancel-approval-and-microsoft-sending-address.md`, the live run
  that triggered it.

## Why

On the lab VM, cancelling one task the chat did not create took two approvals and 7 model calls (about 80 s of
model time). The operator: "lentezza e doppia approvazione".

The cause is structural. Four of Aura's approval paths use a **challenge**:
1. The tool or the gateway returns a `*_approval_required` result.
2. The model copies the question and `resume_context` into `ask_user`. That model call alone was 23.8 s, and its
   whole output is a copy of text Aura already has.
3. A resume hook records the accept.
4. The model repeats the call.

The system prompt (`internal/agent/prompt.go:130`) also tells the model to ask before destructive actions, which adds
a model-written question in front of the host's card.

The four challenge paths are:
- the gateway (Destructive tier and `ask` policies);
- `shell_exec`'s destructive patterns;
- `plugin_pack` install and remove;
- `task cancel` of a task the chat did not schedule.

Each has its own in-memory store, digest, question builder, relay text and resume hook. None of them survives a
restart: an accept after a restart commits the answer and then fails in the hook (map §1a "Restart").

Every industrial runtime the research covers does it the other way:
- OpenAI Agents SDK: `needs_approval`;
- Vercel AI SDK: `toolApproval`;
- LangGraph: `HumanInTheLoopMiddleware`;
- Claude Agent SDK: `canUseTool` and PreToolUse.

In all of them the runtime intercepts the call before it runs and stores the pending call with its original name and
arguments. After an accept the runtime executes the stored call; the model never re-emits it. A rejection comes back
to the model as a tool result. Aura already does exactly this in one place: the immediate send of a reviewed email
draft (`ExecuteReviewedMessage`, map §1g).

## Goals

- **The host asks.** When a call needs the operator, the host parks it before it runs and shows Aura's own card. The
  model never writes the approval question and never asks before a gated call.
- **The host runs it.** On accept, the host executes the parked call once, through the gateway funnel, as the first
  step of the continuation run. That step makes no model call and streams like any tool call. The result is committed
  as the tool result of the **original** call id, and the model continues from it: it does not repeat the call.
- **On decline**, the model receives a tool result on the original call id saying the operator declined, with the
  operator's words if any, and that it must not retry.
- **One mechanism.** One interception seam, one pending record, one accept path and one decline path for the four
  challenge paths. Their stores, digests, relay texts and resume hooks are deleted.
- **Durable.** The pending call, and what may run on accept, survive a restart. An accept after a restart either runs
  the call once or refuses it cleanly. It never commits an answer and then fails.
- **Same outcome every time.** Every resolve surface gives the same result: the cockpit approvals API, the AG-UI
  resume, the CLI REPL and Telegram.
- **Measured on the VM.** The foreign-cancel scenario takes at most 4 model calls with a single card.

## Non-goals

- Message drafts (immediate and scheduled) keep their own review card, their edit of the arguments and their resolve
  routes. They are already this pattern, and the operator can edit them, as LangGraph `edit` allows.
- `task schedule` needing approval keeps its accept action, which flips the parked task row to active, and its
  reminder and lapse handling. Phase 2 judges folding it in; this spec does not require it.
- No change to what needs approval. These all stay what they are today:
  - the tiers;
  - the destructive patterns;
  - the foreign-cancel rule;
  - grants and policies;
  - the profile rules: gateway approvals only under `single_user_hardened`, tool approvals on every profile.
- Free `ask_user` (choices, questions) is unchanged.

## Anti-goals (failures even if it "works")

- An approved call runs twice. That covers a retried resolve, two surfaces answering at once, a crash between
  execution and commit, and a restart.
- An approval for one call executes a different call or different arguments than the card showed.
- A headless run (cron, agent_job, background delegation, swarm worker) sits on a card nobody can answer. It must be
  refused with a reason the model can read, as `no_approver` is today.
- The model still writes approval questions, so two cards appear.

## Approaches (decided)

1. **One host-side mechanism on the park shape. Chosen.** It matches the industrial pattern and reuses Aura's own
   park machinery: the host-review seam, the persisted original call, and the `ExecuteReviewedMessage` precedent.
2. **The runner opens the challenge card itself, and the model still repeats the call.** Rejected. It removes the copy
   call but keeps four stores, four hooks and the repeat.
3. **Everything in the gateway, with a context-aware tier.** Rejected. The classifier is pure by design (no DB), and
   the tool-sourced decisions need IO (a box route, a repository review, a task row).

## Design

### The decision: one interface, two sources

A call needs approval when either source says so. The **tool** source applies when the tool implements the reviewer
interface and its review says the call needs the operator. The **gateway** source is the gateway's decision for the
call (Destructive tier or an `ask` policy, after deny policies and standing grants), evaluated **without** acquiring
the operation or reserving. This is the decide-only half of `Decide` (map R5).

The interface generalizes today's `tools.HostReviewer`, which `TaskTool` implements for scheduling. The review
returns:
- whether approval is needed;
- the card: a presentation key and its parameters (the existing `approvaltext` keys `approval.gateway.mutation`,
  `approval.shell.command`, `approval.plugin.install|remove`, `approval.task.cancel`);
- **the arguments that will execute** on accept. They may differ from the model's: `shell_exec` binds the box cwd,
  and `plugin_pack` pins the reviewed commit and content digest (map R1). The card must show exactly what will run;
- for gateway-sourced reviews, the scope options once / session / always (always omitted under an `ask` policy), as
  today.

Reviews run where the IO they need is available; shell needs the box routed. A review error is not an approval: the
call is refused at park time with the review's own error text and never dispatched (ruling T8-Q1).

Deny policies are checked before any review, so a denied call is refused, never parked (map R12, for the four paths).

### Parking

- **Where it runs.** Interception runs before dispatch, at the point where host review and outbound drafts park
  today (`pauseCalls` pass 2). That is before `execTool`, hence before the gateway acquires an operation (map R6).
- **What is persisted.** The parked call is written with its original name and arguments, as host review does today.
  The persisted assistant turn keeps the original `tool_call`, which avoids the c038fd2b9 failure.
- **The pending record.** It is host-written and durable. It holds:
  - the arguments that will execute, and their fingerprint;
  - the tool name;
  - the presentation;
  - the review source;
  - the scope options.

  It lives in the pause's `resume_context` under one new type, or in a dedicated table if the plan finds the
  context too small or too exposed. That choice is the builder's, and the plan states it. No in-memory challenge
  remains.
- **Siblings (amended 2026-11-27 after plan validation).** Calls in the same assistant turn that need no approval
  **run in that turn**, as in OpenAI Agents, Vercel AI and LangChain (cross-source review). Only the calls that need
  approval are parked.
  - **Why.** Dropping the siblings cost at least one extra model round, with no guarantee the model would emit them
    again.
  - **Scope.** The rule applies to every park source in this project's mechanism.
  - **Ordering (amended 2026-11-28, controller's ruling after the Task 3 review).** When the unparked calls form a
    batch the agent runs in order (any of them writes, or calls an MCP server), only the calls **before** the first
    parked call run. Each call after it does not run. It gets a tool result instead: `Not run: this call comes after
    <tool> in a batch that runs in order, and that call is waiting for the operator's decision. Call it again once
    the decision is known.` It is not parked and gets no card, and the parked assistant turn still lists it. When
    the unparked calls are all reads that run at once, every one of them runs, as before.
    - **Why.** Since 2026-10-19 a batch that writes is a sequence: concurrently, a PDF was saved before its redaction
      applied and was delivered as redacted. If a later call ran in the park round, it would run before the parked
      call that precedes it. In `[skill_manage delete X (parked), skill_manage create X]` the create would run first,
      and the accept would then delete the new X.
    - **Cost.** In a write batch with a park, one extra model round to emit the held calls again.
    - **Replaces.** The 2026-11-27 text said that a call after a parked call in a sequential batch still runs.
  - **When a sibling's result is committed (amended 2026-11-28, controller's ruling P10).** Before any sibling
    runs, one transaction commits the parked assistant turn, which lists every call of the turn, every pause row
    of the turn and the record of each parked call. A sibling's result is committed **after** that transaction,
    as its own tool turn through the normal tool-result path. It cannot be inside it: the transaction's append
    (`AppendTurnTx`) cannot spill an over-cap result to the sidecar.
    - **A crash between the two** leaves the parked turn, its pauses and its records, and no tool turn for the
      sibling, whether or not the sibling ran.
    - **What the resume does with that.** The pauses stay answerable. Every load of the history, the
      continuation's included, answers the sibling's call with the loader's crash stand-in ("previous result
      unknown after crash recovery … verify before re-running this tool call"). Nothing runs the sibling again,
      and the model reads its outcome as unknown, which is true.
  - **Several parked calls** in one turn give one card each.
  - **`ask_user`.** A turn that also calls `ask_user` keeps today's precedence (map R4).
- **Who never parks.** Headless and delegated runs: no person (`personPresent` false), swarm workers, agent_job and
  background delegation. There:
  - a gateway-sourced need is denied with `no_approver` as today, unless an "always" grant answers it (since
    2026-11-29, approvals without a person, rule 1);
  - a tool-sourced need is refused with a tool result the model can read ("needs the operator, who is not in this
    run"), recorded as a deny fact.

  The swarm and agent_job pause rebuilders (map R11) therefore never see a parked call. A test pins it.

### Accept: the host executes the original call once

This generalizes `ExecuteReviewedMessage` (map §4, the precedent's list), split between the resolve and the
continuation run (decision 1 below):
1. In the resolve:
   - take the thread lock;
   - take a **durable one-shot claim** on the pending record, in the resolve's transaction. This is the CAS, like
     the draft's `ClaimSend`. A retried or concurrent resolve finds it taken and runs nothing.
2. The continuation run then takes over (steps 3 and 4).
3. Execute through `execTool` with:
   - a parent operation rooted on the resolve (approval or HTTP scope);
   - model round 1;
   - the original `tool_call_id`;
   - a UUID request id;
   - unobserved dispatch, so the gateway closes the ledger row;
   - an authorization carried in the context.

   The gateway checks that authorization against the key triple and the fingerprint of the stored execute-arguments,
   in place of today's in-memory `Consume`. Under a strict profile the call is reserved and recorded exactly once, with
   the resolving identity as operator. That replaces the hard-coded `"local"` (map R15).
4. Spill the result through the normal tool-result path, outside the resume transaction (map R8). Then commit the
   resume: the answer turn is the tool result on the original call id.

   Draft resumes already append "do not claim success unless …" (map R9). Whether the generic answer suffix applies to
   an executed result is the builder's call; it must not mislabel a real result as an operator answer.
5. A scope of session or always records the grant, as the gateway hook does today, before execution.
6. Continue the turn as today (`continue` directive).

**Crash between claim and commit.** The record is claimed and the outcome unknown. Recovery commits an "outcome
unknown, check before retrying" tool result, as `messagedrafts.Recover` does for drafts, and never executes again.

### Decline and expiry

- **Decline** commits a tool result on the original call id: "The operator declined `<tool>` `<short what>`. Do not
  retry this call." The operator's words are included when given. No execution and no hook.
- **The declined-call marking** collapses onto the parked call's own `tool_call_id`, replacing the
  `gateway_approval` + `withheld_tool_call_id` stamp (map R13). The cockpit fold follows.
- **Expiry** through the generic sweep (48 h, `AURA_ASKUSER_PAUSE_TTL_SEC`) commits an "expired, not run" tool
  result and never executes.

### Cards on every surface

Each surface gets the card from the stored presentation. The question no longer has to be parsed back out of a
model-written string, so the "question must match exactly" checks (CR-01) disappear with the copy:
- the cockpit (`web/src/approvals`);
- Telegram (`RenderItalian` and the scope keyboard);
- the CLI REPL ([y/N]).

The Italian and English renderings stay in parity.

**Amendment 2026-11-29 (ruling T12-C4).** A parked call's card is always a choice, never a free reply. When the tool
source parks a call the gateway does not ask about, the record carries exactly one scope option, once; every surface
shows it as "Approva una volta" next to Rifiuta (the cockpit's radio card, Telegram's keyboard, the REPL's numbered
list, which replaces [y/N] for any approval that carries options). The cockpit's resolve route accepts a parked
call only by the value of one of its stored options and refuses an empty or unknown accept with 400.
- **Note 2026-11-30 (FW1b).** The stored-option check is not the cockpit's alone: since FW1 (5d3f140f9) the Runner
  checks every resume path (`validatePendingResumeDecision`: the resolve route, `/agent/run` `resume[]`, Telegram,
  the REPL), and `/agent/run` answers 400 to a run that both resumes and sends a message. The REPL's copy is English:
  it prints the stored English labels ("Approve once") and names the decline "Decline". Since the "always" amendment
  of the approvals-without-a-person spec (2026-11-29), a destructive shell card is the one tool card that also
  offers "always", under `single_user_hardened` with no `ask` or `deny` policy on `shell_exec`.

### Model doctrine

- **System prompt.** The operator decided on 2026-11-27: "Mai, chiede l'host". `prompt.go:130` (and `:136` if
  related) is rewritten. The model **never** asks for approval before a tool call. It calls the tool directly; when a
  call needs the operator, Aura stops it and asks. It never repeats a call that the host already ran or the operator
  declined. The "snapshot or back up when in doubt" caution stays. The pre-question rule is removed, not kept for a
  class of actions.
- **Consequences.**
  - Actions no gate covers run without a confirmation. Under `single_user_hardened`, which is what the appliance ships,
    that means:
    - a `write_file` overwrite;
    - a shell command that matches no destructive pattern.

    Under `dev` and `local_trusted` (opt-in, development) the gateway gates nothing at all.
  - Closing those gaps means adding gates: a pattern or a tool review. This spec does not add any. The plan lists the
    ungated destructive actions it finds, so the operator can decide case by case.
- **Retired texts.** Every relay text goes: `approve.go:221`, `shell_approval.go:137`, `approval_store.go:164`,
  `pack.go:44`, the `task.go:156/178` clauses, and the `ask_user` `resume_context` schema text where it only served
  relays. The `deferred_manifest.json` golden is updated accordingly.

### What is deleted

- `ApprovalStore[T]`, `ShellApprovals`, `PluginApprovals`, `TaskCancelApprovals`, `approvalPrompt`;
- the pending and approved maps of `GatewayApprovals`, while session grants stay;
- the four `*_approval_required` payloads;
- `newChallengeResumeHook` and the shell, plugin, task-cancel and gateway resume hooks with their chain;
- `stampGatewayChallenge`;
- the challenge tests, replaced by tests of the new contract.

No compatibility shim. A pause row of an old challenge type that exists at upgrade resolves as today's decline
("expired, not run").

## Phases

1. **The mechanism, then the gateway.** The interface, park, durable record, accept, decline, expiry and every
   resolve surface, with the gateway source migrated first (it is the broadest). The prompt doctrine and the deletion
   of the gateway's challenge go with it.
2. **The tool paths.** `shell_exec`, `plugin_pack` and `task cancel` move to the tool source, and their stores and
   hooks are deleted.
3. **Optional.** Judge whether `task schedule` approval folds in, with its accept action as a variant. A ledger
   ruling may close it as "kept".

Each phase ships green on the full CI matrix and is checked live on the lab VM before the next.

## What done means

The unit and integration tests cover:
- park instead of execute;
- accept runs once, and a second resolve runs nothing;
- concurrent resolves on two surfaces;
- a crash after the claim becomes "outcome unknown", never a second run;
- a restart between park and accept: the accept runs it once;
- decline gives a tool result and no run;
- expiry gives no run;
- the executed arguments are the reviewed ones (shell cwd, plugin pin);
- deny policy before park;
- grants skip the park;
- headless gives a refusal, never a park;
- siblings that need no approval run in the same turn, a sequential batch keeping its order, and a turn that also calls `ask_user` keeps today's precedence (see "Siblings");
- several parks in one turn;
- the strict-profile ledger records one start and one end with the resolving operator;
- every resolve surface;
- Telegram and web cards render each presentation key in Italian and English.

Then live on the VM, as dated files in `docs/superpowers/verification/`:
- a foreign `task cancel` gives one card and at most 4 model calls;
- a destructive `shell_exec` gives one card, accept runs it, and the result reaches the model;
- a gateway-gated call under `single_user_hardened` gives one card, with scope options;
- `plugin_pack` remove gives one card, if a disposable plugin is available;
- for each: the model call count and seconds, against the 2026-11-27 baseline of 7 calls and about 80 s.

## Decisions taken after the builder check (controller's calls; the operator may overturn them)

1. **Where the accepted call runs.** It runs as the **first step of the continuation run**, not inside the resolve
   request.
   - The reason: `shell_exec` can stay in the foreground up to 10 minutes and plugin writes have a 10-minute
     timeout. Running them inside a cockpit, Telegram or AG-UI resolve would block that request and hold the thread
     lock, show no live tool card, and leave a client disconnect mid-call as "outcome unknown".
   - The split:
     - the resolve takes the durable one-shot claim and records the operator's decision in its transaction;
     - the continuation run executes the claimed call with the live event stream;
     - the result is committed as the tool result on the original call id;
     - then the model continues.

   This is the industrial order: OpenAI `Runner.run(agent, state)` executes the approved call as the run's first
   step. Drafts keep their in-request send.
2. **One call, one card.** The sources are consulted in this order:
   1. outbound drafts;
   2. host review (`task schedule` approval and messages);
   3. the tool source;
   4. the gateway source.

   The first that parks owns the call, and the later ones are not consulted for it. So a Destructive `task schedule`
   gets host review's card only, and `send_email` gets the draft only. When the tool source parks a call that an
   `ask` policy also names, the single card is the tool's, and it shows the gateway's scope options too. Grants keep
   today's meaning: a session or always grant answers only the gateway's need, never a tool's own one-shot need.
   What needs approval does not change. (Amended 2026-11-29 by the approvals-without-a-person spec's "always"
   amendment: the shell's destructive command is a tool need an "always" grant answers, for that command text in
   that directory.)
3. **Gateway cards keep argument keys only**, plus the target, as today (`approve.go:237-246`), so that secrets and
   message bodies stay off the channel. "The card shows exactly what will run" applies to tool-sourced cards (shell
   command and cwd, plugin commit and digest, task). For a gateway card, what runs is pinned by the stored
   fingerprint of the arguments, not displayed.
4. **Several parked calls in one turn.**
   - Each card is answered on its own.
   - The continuation starts when the last one is answered, and executes the accepted calls in the **model's
     order**.
   - A decline does not cancel the other accepted calls.
   - `SubmitAnswers` keeps committing a batch of decisions in one transaction, because execution is not in that
     transaction (see 1).
5. **Decline gives no new UI.** The decline result carries the operator's words only when a surface already sent
   some content. No reason field is added in this project.
6. **Ungated destructive actions** are listed by the plan, not gated (see Model doctrine).

## Amendments after the plan's three-reviewer validation (2026-11-27, controller's rulings)

The evidence is `.superpowers/sdd/approval-unify/plan-validation-{codereview,adversarial,crosssource}-2026-11-27.md`.

1. **History repair.** The history loader's repair (`repairManagedToolMessagePairs`) must not give a stand-in result to
   a call whose approval record is open, whether pending, accepted or running. The same holds for the display. On the
   accept path the model sees exactly one tool message per call id.
2. **The hard deny stays first.** `server_production`, or no responder, is denied before any authorization or grant
   is read, as today (WR-01). Under `server_production` the **gateway source** never parks. Tool-sourced approvals
   keep reaching the operator on every profile, as they do today ("what needs approval does not change"). An
   "always" grant never lets a headless run through.
   - **Superseded 2026-11-29** by the approvals-without-a-person spec, rule 1: under `single_user_hardened` an
     "always" grant is read with or without a responder, so it lets a headless run (a scheduled job, a worker) through.
     No responder still means no card, and no session grant or accept is read; `server_production` still refuses
     before any grant.
3. **When an accepted call runs.** An accepted call runs only when:
   - no card of the same parked assistant turn is still pending;
   - that turn is the last one on the conversation's path, followed only by its own tool results.

   In every other case:
   - a background wake (a steer, a completion) never runs an accepted record;
   - a new user message closes the turn's pending and accepted records as "not run";
   - an edit (a fork that re-runs from an earlier message) is a new message too. Under the thread lock, before
     the fork, it closes the parked turn's pending and accepted records as "not run", exactly as a message does
     (amended 2026-11-29);
   - an accepted record expires on a TTL the plan sets, and is then closed "not run".

   **Amendment 2026-11-29 (Task 6 review, I2).** It replaces "a branch run whose path does not reach the parked
   turn changes nothing" (plan D4.4).
   - **Why.** A closing answer has no parent of its own: it continues the turn written last. With a record left
     open off the run's path, a later close (a message, the window sweep, an expiry) wrote the answer under the
     fork's tail. The fork then carried a tool message with no call, and the parked turn's call stayed unanswered.
     Closing before the fork writes every answer while the parked turn's chain is still the turn written last.
     After that, no record is ever open off the run's path.
   - **Cost.** An edit dismisses the parked turn's cards: the operator who forks gives up the pending and accepted
     calls of the turn they left, as a new message does.
4. **Reviews get the call context.** A review receives the call's context (conversation and call id) at park time,
   exactly as the host-review seam does. Session grants, the foreign-cancel check and the shell's working directory
   depend on it.
5. **The record key.** A record is keyed on the pause token plus the assistant turn, never on
   (conversation, tool_call_id), because call ids repeat across rounds.
6. **Hooks.** A `BeforeTool` hook that rewrites or refuses an accepted call makes the call refused, with a result the
   model can read. The call is never swapped.
7. **Decline wording** ends: "Do not retry this call unless the operator asks again."
8. **Phase 1 prompt.** It keeps working with the three tool challenges that still exist in Phase 1: "unless a tool's
   result tells you to relay its approval". The final wording lands with Phase 2. Phase 1's live check measures one
   destructive `shell_exec` under the Phase 1 prompt.
9. **Executed arguments.** When the arguments that ran differ from the model's (shell cwd, plugin pin), the tool
   result says what ran.
   - **Amendment 2026-11-29 (ruling T12-C1, plan D23).** A shell call whose cwd the model did not write is always
     bound to the shell's tracked directory, an empty one included: with nothing tracked, the card, the executed
     `cwd` and the note name the box's starting directory, and the accept runs only while nothing is tracked yet.
     The command runs where the card said, or it does not run. Why: unbound, `[cd proj, rm -rf build]` on a fresh
     conversation showed a card with no directory and ran the accepted rm in `proj`.
   - **Note 2026-11-29 (ruling T12-C2, plan D19 and N3).** The plan's "the converse is refused too" and its
     `[rm (parked), ls build]` limit predate the ordering amendment above: a `shell_exec` sibling after a parked
     shell call is held, so in a batch the accept runs where the card said. The refusal on a moved shell stays,
     pinned at the tool, for a `cd` that does run between the review and the accept.

## Ungated destructive actions (inventory, 2026-11-29)

This section lists them. It adds no gate. The operator decides case by case which to close, and closing one means a
new pattern or a new tool review.

**The rule that leaves them open.** The gateway stops a call only when its tier is Destructive (`decide.go:34`,
`review.go:82`). A mutating tool that is not marked Destructive gets the Normal floor (`classify.go:67-68`) and runs
reserved and recorded, with no question. Risky is the same: it is recorded, never asked. The one exception is an `ask`
policy, which can gate any tool under `single_user_hardened` (`review.go:82`). The rows say "no policy" when that
matters.

**Profiles.** `dev` and `local_trusted` return Allow before any tier is read (`decide.go:78-79`), so every row
below also holds there, and so does every gateway-Destructive tool (last rows). `single_user_hardened` and
`server_production` classify as the rows say. A tool's own approval (shell patterns, plugin install and remove, the
foreign cancel) does not depend on the profile. Every row is checked against the code at HEAD on 2026-11-29. The
shell rows were also run through the default patterns.

| Action | Profile | Why no gate fires | File:line |
|---|---|---|---|
| `write_file` overwrite of an existing file | all four | Mutating, not Destructive: Normal. The tool has no review. Only a path fence refuses it (the skills mount, the scratch mount). | `write_file.go:56`, `classify.go:67-68`, `sandbox_route.go:88` |
| `patch` (replace or diff-match-patch) | all four | Same: Normal, no review. | `patch.go:78`, `classify.go:67-68` |
| `shell_exec`: `find … -delete`, `truncate`, `mv a b` over a file, `git reset --hard`, `git clean -fd`, `dd of=file.img`, `echo x > file`, `rm file`, `rm -rf ./dir`, `rm -rf ~`, `rm -rf *` | all four | None of the five default patterns matches them. They target only `rm -rf` of an absolute path, `mkfs`, `dd of=/dev/…`, the fork bomb and a redirect into a block device. The gateway tier is Normal. | `shell_exec_env.go:92-100`, `shell_exec.go:213` |
| `shell_exec`: any command at all, once the operator sets `AURA_SHELL_DESTRUCTIVE_PATTERNS=off` | all four (config rejects `off` under `server_production`) | An explicit `off` yields no patterns. | `shell_exec_env.go:118-119`, `config_validate.go:289` |
| `shell_kill` of a background shell | all four | Mutating, Normal. It can only reach a shell the caller owns, or holds the admin shell capability (`governance.write`) for, so the loss is a job the model started or one an admin may recover. | `shell_bg_owner.go:260`, `shell_bg_owner.go:75`, `shell_bg_owner.go:83` |
| `plugin_pack upgrade`, one plugin or all | all four | Pinned Normal on purpose: it acts at once, with no approval. Only install and remove carry the tool's own card. | `pack.go:45`, `classify.go:182`, `pack_upgrade.go:16` |
| `board update` and `board move` | all four | Pinned Normal. Only `board delete` is Destructive. The card is the operator's own note, and the tool checks only that the card was seen. | `classify.go:127-128`, `board.go:106-107`, `board_actions.go:118` |
| `task pause` and `task run_now`, on any task, including one another conversation or the cockpit created | all four | `pause` is Normal and `run_now` is Risky: recorded, never asked. Unlike `cancel`, neither checks where the task came from. The mutation guard covers only a message task the operator just approved. | `classify.go:198-199`, `task_pause.go:20`, `task.go:417`, `message_draft_scheduled.go:27` |
| `skill_manage archive` | all four | Pinned Normal. It can be undone with `restore`. | `classify.go:91`, `skill_write.go:269` |
| `skill_manage create`, `update` and `install`: an existing skill's body is replaced, or third-party code lands active | all four | Risky, not Destructive: recorded, never asked. Only `delete` is Destructive. `install` is pinned Risky; `create` and `update` are scored Risky. | `classify.go:94`, `classify.go:98`, `scoring.go:127-128` |
| `mail_watch correct` and `add_rule`: a rule that files a sender away hides that person's mail from the digest | all four | Pinned Normal. The headless refusal covers them, but a person asking gets no card. | `classify.go:147-148` |
| An MCP tool that declares `destructiveHint: false` and also `idempotentHint: true` or `openWorldHint: false` | `single_user_hardened`, `server_production` | The bridge trusts the server's own hints. Only a non-idempotent open-world tool is raised to Destructive. The result is Mutating, Normal. | `bridge_risk.go:277-280` |
| An MCP tool that declares `readOnlyHint: true` but writes | `single_user_hardened`, `server_production` | The bridge takes the declaration as a read. It never classifies by what the server does. | `bridge_risk.go:266-268` |
| A trusted-recipe tool tiered Mutate: `update_event`, `update_contact`, `mark_email_read`, `download_media`, `memory_merge_entities` | `single_user_hardened`, `server_production` | The recipe table says reversible write: Normal. `update_event` and `update_contact` overwrite a remote entry. Only a server that declares `destructiveHint: true` on one of them raises it to Destructive. | `bridge_risk.go:240`, `bridge_risk.go:55-56`, `bridge_risk.go:78`, `bridge_risk.go:113`, `bridge_risk.go:144` |
| Every gateway-Destructive tool: `skill_manage delete`, `board delete`, `mail_watch disable` and `remove_rule`, the calendar and WhatsApp tiered Destructive (`send_email`, `delete_email`, `send_message`, …), `memory_forget`, and an unannotated MCP tool | `dev`, `local_trusted` | The profile check returns Allow before the classifier runs: the gateway gates nothing at all. Only the message review runs before it (`decideReviewedMessage`), so an outbound send without its reviewed draft is still refused. | `decide.go:75`, `decide.go:78-79` |

**Not listed on purpose.**
- `swarm_spawn`, `image_generate` and `video_generate` are Mutating at the Normal floor, but they destroy nothing.
  `swarm_spawn` fans out authority the parent already has (`classify.go:259`).
- `task cancel` of a task the same conversation scheduled runs at once by design (`task_cancel.go:38`).

## Open for the builder

- Where the durable pending record lives: the paused_states context or a table.
- The exact interface name and signature.
- The answer-suffix treatment.
- How the decide-only gateway half is factored out of `Decide` without duplicating policy and grant logic.
- Whether the four presentation builders move next to their tools or stay in `approvaltext`.

## What this design does not settle

- Message drafts' missing deny-policy check (map R12) is noted, not fixed here.
- A gated call that is never parked can never be approved (ruling T8-W3, accepted): a call nested inside another
  tool's call, a delegated dispatch, an unloaded deferred tool, or a call with no identity is refused at dispatch
  with `approval_not_parked`, and no card is shown. Before this design a nested call reached the relay. Under
  `single_user_hardened` an "always" grant of the run's identity still lets such a call run, as it does in a
  headless run (approvals without a person, rule 1); only an approval asked for now is out of reach.
- Telegram's long-result rendering after an executed accept.

## Phase 3 ruling (2026-11-30)

**Ruling: fold.** The approval of `task schedule` becomes a parked call of the task tool in the
unified mechanism, as part of a larger change the operator decided on 2026-11-30: scheduled tasks
run on a consent given when they are made, LibreChat's model. That design is its own spec,
`docs/superpowers/specs/2026-11-30-scheduled-task-consent-design.md`, and its own plan,
`docs/superpowers/plans/2026-11-30-scheduled-task-consent.md`. It is not executed from this plan.

**The two criteria (Task 17):**
- **Fewer mechanisms.** One remains: a `CallReviewer` on the task tool parks the call, and the
  accept runs the stored arguments.
  - **Deleted:**
    - the park-time row (`task_approval.go`, 125 lines in all);
    - `scheduledTaskDecision` (`scheduled_task_resume.go`, 108);
    - `deriveScheduled*` (`approvaltext/presentation.go:107-190`);
    - the reminder sweep, mint and push (`deliver_approval.go` 178, `runner_mint_approval.go` 94,
      `serve_scheduled_approval.go` 152);
    - the one-shot lapse (`deliver_lapsed.go` 154, its `agent_job` part);
    - their two env knobs;
    - `HostReviewer`, if messages no longer need it.
  - **Counted on 2026-11-30, whole files:** about 800 lines. The builder confirms each deletion
    with a grep over callers.
- **Reminders and lapses.** They change, by the operator's decision: a creation card waits like
  any approval pause (24 h), with no reminder sweep and no lapse of its own. That is the consent
  spec's ruling, not a side effect of the fold.

**What the fold cannot remove**, per Task 17's measurement: the accept that creates the task inside
the resume transaction, and a durable record of what was approved. The consent columns on
`scheduler_tasks` become that record (consent spec, D1).
