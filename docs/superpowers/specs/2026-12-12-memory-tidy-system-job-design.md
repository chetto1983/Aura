# The memory tidy as a hidden system job

Proposed on 2026-12-12 at `a2913029b`. It changes how the tidy of
`2026-12-12-memory-tidy-design.md` starts and reports. The skill's six classes, its fold evidence
and its ban on forgetting stay as they are. Everything below is a reading of the code unless a
measurement is named.

## Intent

The operator wants the weekly memory check on by default, as a system job out of sight. My reading
of why: a person should not have to know the tidy exists, ask for it, or keep it alive, and should
hear from it only when it has something to say.

## Agreed with the operator, 2026-12-12

- On by default, hidden from the board, like the backups.
- Sunday at 03:00, for every identity, on its own memory.
- It starts the model only when the memory changed since the last run.
- It writes only when it changed something or has a question, in a conversation of its own. Never
  on Telegram.
- No "dreams": no free-form reflections, and nothing speculative written to memory.

## The exception to BASELINE OR DROP

The rule drops a learned component that has not beaten its baseline out of sample. The tidy beat
the rules 11 labels to 9 on one run, but I wrote the labels, the defects and the skill
(`verification/2026-12-12-memory-tidy-task3-real-memory.md`). The operator did not take up a second
trial, was told that a default-on job goes against the rule, and asked for this design.

It would ship as a **dated exception for this component only**. The rule does not change. Proposed
condition: one wrong merge, or one fact lost, on a real memory sets the default to off until an
out-of-sample run passes.

## Goals

- Every active identity with a memory gets the weekly tidy, with nothing to set up.
- A week with no new or closed fact costs no model call.
- A clean run leaves nothing for the person to see.
- A change or a question is always visible to the person it belongs to, also when the run failed
  after making the change.
- A deployment can turn it off.

## Non-goals

- A cockpit switch, a board entry, or a setting per person.
- A new report format, a pending-changes store, or any forget.
- Running more often than weekly, or when Aura is idle.

## How it works today, read in the tree

- **System sweeps** are seeded at every `aura serve` start (`cmd/aura/serve_seed_tasks.go`). Two
  already walk every identity's memory. None calls a model.
- **The board** lists only `personKinds` (`internal/cron/store_manage.go`), so any other kind is
  hidden there, and the cockpit and the agent cannot edit or cancel it.
- **An `agent_job` takes its identity from its task row.** The model credential, the memory
  database, the ledger key and the conversation all follow from it
  (`internal/cron/dispatch.go`, `internal/cron/handlers/agentjob.go`).
- **It needs a conversation before it runs.** Without one, a strict profile denied every tool
  (lab VM, 2026-10-31; `internal/cron/task_home.go`). So the conversation cannot simply be created
  at the end, when there turns out to be something to say.
- **A handler can choose what is told** through `Job.Tell`. On the `stdout` route the notice is
  dropped, and the conversation record is the delivery.
- **Facts carry `created_at` and `expired_at`**: when Aura learned a fact, and when it stopped
  believing it (`internal/arcadedb/memory.go`).

## Prior art

- **Hermes** (`0f229601e3`):
  - `agent/curator.py` runs every 7 days, on by default, as a deterministic sweep. Its model pass
    is off by default (`DEFAULT_CONSOLIDATE = False`). Aura takes the weekly default and departs
    on the model pass, which is the exception above.
  - `cron/scheduler.py:546` defines `[SILENT]`, the answer of a run with nothing to deliver. Its
    comments record that a loose match swallowed real reports. Aura takes the marker, and accepts
    it only as the whole answer.
- **LibreChat** (`0587a819`): no consolidation pass. Nothing to take.
- **`dvcrn/openclaw-skills-marketplace`, "dreaming"** (`07cba0607`, sent by the operator):
  - It draws a random topic at night and writes a free-form text. It does not read or repair
    memory.
  - Taken as ideas: a check without a model before the run, and skipping a run that has nothing
    worth saying. The repository declares no licence, so no text or code is copied.

## Approaches

| | What | For | Against |
|---|---|---|---|
| **A. One hidden row per identity (recommended)** | a system kind `memory_tidy`, one task row owned by each identity | credential, memory, ledger, conversation, retry and catch-up already follow from the row's owner | rows must be created at enrolment and removed at purge |
| B. One row that walks the identities | like the embedding sweep | one row to seed | the handler must rebuild per identity what the dispatcher does, and one slow identity delays the others |
| C. An `agent_job` with a "hidden" flag | today's kind, filtered out | no new kind | hidden by convention: every list, pause and cancel path has to remember the flag |

The operator has not seen this table before. Approving the document approves A.

## Design

### The task

- Kind `memory_tidy`, outside `personKinds`. A migration widens the kind check.
- One active row per active identity: cron `0 3 * * 0` in the identity's own zone, else the
  scheduler's default; route `stdout`.
- One idempotent function creates missing rows. It runs at every start and when an identity is
  enrolled, so the next start repairs a failed enrolment step.
- A deactivated identity is skipped when the job fires. A purged identity's row is deleted with
  its other tasks: the purge's kind list gains `memory_tidy`, and the pause and cancel lists do
  not.
- A fire missed because the machine was off runs at the next start, as an `agent_job`'s does.
- `AURA_MEMORY_TIDY_ENABLED`, default `true`. When `false`, no row is created, and an existing one
  does nothing when it fires.

### The run

1. **Is there anything to look at?** One read-only query asks whether any fact has `created_at` or
   `expired_at` after the last completed run ended. If none has, or if the identity has no memory
   database, the run completes with no model call. With no earlier run, it goes on.
2. **The model pass.** The existing `agent_job` path, with a fixed goal that loads
   `memory-tidy-aura`, and an empty consent, so a forget is denied.
3. **Questions are not repeated.** The goal carries the last report that was not silent, framed as
   untrusted text, and asks to leave out the questions already asked there.
4. **Silence.** The goal asks for exactly `[SILENT]` when nothing was changed and there is no new
   question. The handler accepts it only if no memory write succeeded in the run. A silent answer
   after a write is an error, and it is reported.

### What the person sees

- The conversation is created **archived**, titled "Riordino della memoria" or "Memory tidy" by
  the identity's locale. The tool ledger has its key, and the chat list shows nothing.
- It becomes active when a run changed something or asks something new, with the report as its last
  message. The person can answer there and archive it again.
- A clean run writes nothing.
- A failed run that changed nothing stays in the run ledger and the log. A failed run that changed
  something opens the conversation, with its report and the failure.
- No report text goes to the process log, on success or failure, because it holds the person's
  facts.

### The skill

The "Scheduling the tidy" section goes. In its place: the weekly tidy is a system job, so do not
schedule one; asked to tidy in chat, do it now. The SHA frozen for the first acceptance ends with
this change. The six classes are not touched.

## Threat before defence

- **What is at risk:** a memory changed wrongly while nobody is looking.
- **What contains it:** a correction keeps the old fact readable. A forget is denied. A wrong
  merge can be undone only from the hourly backup.
- **What this job makes worse:** it reaches people who never asked for it, on whatever model their
  deployment uses. The answer is that no change is silent, plus the off switch and the condition
  in the exception. No new gate is built.

## Errors

| Case | Behaviour |
|---|---|
| Memory server down | the run fails in the ledger, nothing was changed, next Sunday tries again |
| No model credential for the identity | the same |
| The change check fails | the run fails; it does not go on to the model |
| The conversation was deleted | a new archived one is opened, by the existing path |
| More than 30 changes | 30 are made and the report counts the rest, which wait for the next week in which the memory changes |

## Acceptance, on the lab VM

1. After the operator's update, each active identity has one `memory_tidy` row. The board and the
   agent's task list do not show it.
2. A run on an unchanged memory completes with no model call.
3. A run on a memory with planted defects makes the changes and opens the conversation. The
   planted facts are deleted afterwards.
4. A run on a clean but changed memory is silent, and the conversation stays archived.
5. The same open question is not asked twice in two runs.
6. The off switch leaves the row inert. This is checked in a container, because the VM's
   configuration is not to be changed.
7. The cost of one run is read from the provider's usage, because the earlier scheduled run left no
   row in `aura.cache_metrics`. The operator sees the number before the job is called done.
8. One real Sunday fire, recorded when it happens.

The numbers become a prd.md §8 paragraph, with the exception and its condition.

## What this does not establish

- That the tidy is right on defects nobody planted.
- That a model other than the operator's does it as well. A small local model has not been tried.
- What a run costs. The earlier one took 1 min 43 s and 20 tool calls, and its tokens were not
  recorded.
- That weekly is the right cadence.

## Left to the builder

The handler's name and file, the shape of the change query, and how the enrolment step calls the
seeding function.
