# Approvals in runs without a person

Date: 2026-11-29. Status: approved by the operator ("1 più 2"); rule 2 withdrawn the same day,
before any push (see "Amendment 2026-11-29: rule 2 is withdrawn"). Every text below that still
names rule 2, precaution-tier tools or `Precautionary` is marked withdrawn where it stands.

## Intent

A scheduled job, and a worker with nobody on it, must be able to use the tools its owner already
allows. Today they are refused often enough that the operator calls tasks unusable.

## What was measured

Lab VM ledger (`aura.tool_invocations`, read-only queries), 2026-11-29, UTC:

| Time | Event |
|---|---|
| 09:52:34 | `always` grant recorded for `broker-analysis__run_hooks` |
| 09:53 | a scheduled `agent_job` whose goal names that tool is approved and active |
| 09:54:20 | the job's call is denied, `reason=no_approver`, tier `destructive` |

The model then rebuilt the task without the tool. `gatedNeed` returns `no_approver` before it
reads any grant. The tier comes from `unsafeToRepeatBeyondAura`: the server declares
`destructiveHint: false`, not idempotent, open world. The only other headless refusal of this
kind in the ledger (2026-11-03, `broker-analysis__custom_analysis`) has the same tier origin.

Not shown: a job blocked on a tool that really destroys something.

## Goals

- A person's `always` holds in every run of that identity, with or without a person.
- ~~A tool that is Destructive only by Aura's precaution runs where nobody can be asked.~~ Withdrawn
  (rule 2).

## Non-goals and anti-goals

- No model decides an approval.
- No new table, migration, card or task field.
- A tool that really deletes or sends must not run unattended on a fresh install.
- A chat with a person in it asks exactly when it asks today.

## Approaches

| Approach | Trade-off |
|---|---|
| The task's approval lists the tools it may use | Migration and UI; a tool the model forgets to list is denied again |
| An approved task may use every tool | Nothing is denied; a hostile mail a job reads can delete mail or memory |
| **Chosen: `always` holds unattended** (its second half, "precaution-tier tools run unattended", was withdrawn) | No migration; deletions need one `always` from the operator first |

Read for reference: Hermes Agent at `0e389af6` honours its permanent allowlist in cron
(`tools/approval.py`, `_run_approval_gate`), and does not ask for MCP tools of a server at the
default `trust: full`. Aura keeps asking about real deletions and sends.

## Design

**1. `always` holds without a person.** In `gatedNeed`, an `always` grant is read whether or not
a responder or a person is present. A session grant and an accept of a parked call are still read
only under a responder: a job's ledger key is its origin conversation, so reading session grants
headless would let a "this conversation" answer reach every later job.

**2. Precaution-tier tools run unattended (withdrawn 2026-11-29: kept for the record, not built).** The MCP bridge marks a spec `Precautionary` when the
only reason it is Destructive is the non-idempotent, open-world rule and the server declared
`destructiveHint: false`. Where nobody can be asked (a scheduled job, a background or synchronous
worker), such a call runs, reserved and recorded at its Destructive tier, with no operator id.

Precautionary is never set for: a trusted-recipe tool (PIM, WhatsApp, memory, browser), a tool
with no annotations, a tool with no `destructiveHint`, or `destructiveHint: true`.

**3. The card says so.** The `always` label reads "Always approve {subject}, tasks included"
(Telegram and Italian cockpit: "Approva sempre, anche nei task: {subject}"). The cockpit's
standing-approvals panel says the grants also apply to scheduled tasks.

## Unchanged

- `server_production` refuses every gated call with no approver; `dev` and `local_trusted` do not gate.
- A `deny` policy refuses. An `ask` policy is denied unattended, with or without a grant.
- Person-only verbs (`needs_person`) and the outbound message review. The shell's own
  destructive-command approval was unchanged by the design above; the "always" amendment below
  changes it.

## Consequences

- `always` grants given before this change apply to jobs from the first run after the update.
  The operator revokes in the cockpit or with `aura gateway grants revoke`.
- Withdrawn with rule 2: "a chat can reach a precaution-tier tool without a card by handing it to
  a worker" and "a third-party server that declares `destructiveHint: false` runs unattended".
  A server can still run ungated everywhere by declaring `readOnlyHint: true`.
- ADR 0041's "headless work cannot manufacture a human confirmation" stands: rule 1 reads a
  confirmation the person gave.

## Acceptance

Under `single_user_hardened`, with no responder:

1. A Destructive call with an `always` grant is allowed, scope `always`.
2. The same call without a grant is denied `no_approver`.
3. With only a session grant on the origin conversation it is denied.
4. ~~A `Precautionary` call without a grant is allowed and reserved.~~ Withdrawn (rule 2).
5. Under an `ask` policy, 1 is denied.
6. Under `server_production`, 1 is denied.
7. On the lab VM, after the update: a scheduled job that calls `broker-analysis__run_hooks` runs
   it, and a job that calls an ungranted delete is still denied.

## Amendment 2026-11-29: "always" for a destructive shell command

The operator asked for Hermes's "always" on the shell, then chose the narrow form.

| Approach | Trade-off |
|---|---|
| **Chosen: that command text in that directory** | A command the model writes differently asks again, or is refused in a job |
| The pattern family, as Hermes keys it | One answer on a temporary directory allows every `rm -rf` of an absolute path, unattended too |

Aura's five default patterns are all whole-tree or device wipes and have no floor under them.
(Since 2026-11-30 the two `rm` patterns are gone, prd.md §5: `rm` runs in the box with no card,
and the defaults left are device wipes and the fork bomb. The examples below that use `rm` show
the grant's reach on a pattern an operator sets in `AURA_SHELL_DESTRUCTIVE_PATTERNS`.)

- The card of a destructive command offers once and always, under `single_user_hardened` and with
  no `ask` or `deny` policy on `shell_exec`; elsewhere once only.
- The grant's action is the command and directory in words, then 32 hex digits of
  `ShellApprovalDigest`, at most 120 runes. It is listed and revoked with the other grants.
- A call that sets `env` neither offers nor spends an "always": the environment can move the
  target of the same text.
- Nor does a call whose directory is not its own `path.Clean` form (amended 2026-11-29 after the
  peer review, I1). The digest cleans the directory lexically and the box resolves `..` through
  symlinks: with `/workspace/out/x` linked to `/workspace/documents/sub`, a grant for
  `/workspace/out` would have run in `/workspace/documents` for `cwd: /workspace/out/x/..`. This
  is checked when the card is offered and again when the grant is read. What remains: the granted
  directory itself, or a directory above it, swapped for a symlink later. A grant keyed on a path
  covers whatever that path names when the command runs.
- A granted command runs with or without a person. An accept is still read first, so an accepted
  call keeps its tracked-directory check.

- The grant pins the command's text, not what it acts on (operator decision 2026-11-29, after
  the peer review, I2: "senza limite"). It is offered for every destructive command, `$VAR`,
  `$(...)` and globs included, and covers whatever the text points to when it runs: a granted
  `rm -rf /tmp/$(cat /tmp/target)` follows the file, and a granted `./clean.sh` follows the script.
  The card says this on every surface, for once and always alike.

Acceptance: the granted command runs again with no card and with no responder; another command
text, another directory or an appended command is refused.

## Amendment 2026-11-29: rule 2 is withdrawn

Design rule 2, its goal, acceptance 4 and the `Precautionary` field no longer apply. A review
found that `destructiveHint: false` means "additive" in the MCP SDK, so an honest third-party
send or post tool would have run unattended with no grant, against this spec's own anti-goal.
Rule 1 alone covers the measured case, because its grant existed. Acceptance 7 now reads: a job
that calls a granted tool runs it, and one that calls an ungranted tool is refused.

## Amendment 2026-11-29: a worker that asked for a change is not retried

Read from the code: a failed background delegation is run again from the start, up to 3 attempts,
so with an "always" grant one send or deletion could happen three times. The operator chose the
rule scheduled tasks already have.

- A worker that failed after asking for a call that changes state (`Spec.Mutating`, or a name its
  registry does not know) is not retried. A refused call counts, as it does for a task.
  `shell_exec` is mutating whatever it runs.
- The failure is delivered at once, saying it was not retried and must not be delegated again
  without a new operator request. The queue row ends `dead_letter`; the report keeps `failed`,
  because the card prints the reason only for that.
- A retry of a resumed worker starts from its pause; the calls before it are history, not replayed.

Not covered: a reclaimed lease still runs the worker again from the start. That is a process crash
or shutdown (every restart or update), a failed heartbeat, or a pause or report that could not be
written.

Acceptance: a worker that asks for a mutating call and then fails gets no retry and one delivered
failure; one that only read is retried.
