# Approvals in runs without a person

Date: 2026-11-29. Status: approved by the operator ("1 più 2").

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
- A tool that is Destructive only by Aura's precaution runs where nobody can be asked.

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
| **Chosen: `always` holds unattended, and precaution-tier tools run unattended** | No migration; deletions need one `always` from the operator first |

Read for reference: Hermes Agent at `0e389af6` honours its permanent allowlist in cron
(`tools/approval.py`, `_run_approval_gate`), and does not ask for MCP tools of a server at the
default `trust: full`. Aura keeps asking about real deletions and sends.

## Design

**1. `always` holds without a person.** In `gatedNeed`, an `always` grant is read whether or not
a responder or a person is present. A session grant and an accept of a parked call are still read
only under a responder: a job's ledger key is its origin conversation, so reading session grants
headless would let a "this conversation" answer reach every later job.

**2. Precaution-tier tools run unattended.** The MCP bridge marks a spec `Precautionary` when the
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
- Person-only verbs (`needs_person`), the outbound message review, and the shell's own
  destructive-command approval.

## Consequences

- `always` grants given before this change apply to jobs from the first run after the update.
  The operator revokes in the cockpit or with `aura gateway grants revoke`.
- A chat can reach a precaution-tier tool without a card by handing it to a worker.
- A third-party server that declares `destructiveHint: false` runs unattended. The same server
  can already run ungated everywhere by declaring `readOnlyHint: true`.
- ADR 0041's "headless work cannot manufacture a human confirmation" stands: rule 1 reads a
  confirmation the person gave, and rule 2 removes the requirement for one tier origin.

## Acceptance

Under `single_user_hardened`, with no responder:

1. A Destructive call with an `always` grant is allowed, scope `always`.
2. The same call without a grant is denied `no_approver`.
3. With only a session grant on the origin conversation it is denied.
4. A `Precautionary` call without a grant is allowed and reserved.
5. Under an `ask` policy, 1 and 4 are denied.
6. Under `server_production`, 1 and 4 are denied.
7. On the lab VM, after the update: a scheduled job that calls `broker-analysis__run_hooks` runs
   it, and a job that calls an ungranted delete is still denied.
