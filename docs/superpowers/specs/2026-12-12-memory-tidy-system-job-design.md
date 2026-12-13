# The weekly memory tidy, off by default, switched on from Pianificazione

Proposed on 2026-12-12 at `466a33c65`, replacing this file's first version, which had the job on by
default and hidden. It changes how the tidy of `2026-12-12-memory-tidy-design.md` starts and
reports. The skill's six classes, its fold evidence and its ban on forgetting stay as they are.
Everything below is a reading of the code unless a measurement is named.

## Intent

The operator wants the weekly tidy to be something Aura offers, and not something a person has to
ask for in chat. It is off until a person turns it on, and it is turned on where the other
scheduled jobs are: Governance → Pianificazione.

## Agreed with the operator, 2026-12-12

- Off by default, switched on from the cockpit, in Pianificazione.
- Sunday at 03:00, on the memory of the person who turned it on.
- It starts the model only when the memory changed since the last run.
- It writes only when it changed something or has a question, in a conversation of its own. Never
  on Telegram.
- No "dreams": no free-form reflections, and nothing speculative written to memory.

## BASELINE OR DROP

The tidy is not proven out of sample: it beat the rules 11 labels to 9 on one run, and I wrote the
labels, the defects and the skill
(`verification/2026-12-12-memory-tidy-task3-real-memory.md`). So it ships as a choice the person
makes, never as a default. Turning it on by default later needs an out-of-sample run first.

## Goals

- One switch per person, for that person's own memory.
- A week with no new or closed fact costs no model call.
- A clean run leaves nothing in the chat list.
- A change or a question is always visible to the person it belongs to, also when the run failed
  after making the change.

## Non-goals

- Choosing the day, the hour or the cadence.
- Turning it on for someone else, or for the whole deployment.
- Letting the agent turn it on or off.
- A new report format, a pending-changes store, or any forget.

## How it works today, read in the tree

- **The board** lists `personKinds` only (`internal/cron/store_manage.go`). A member sees their own
  tasks and an admin sees everyone's (`internal/agui/governance_scheduler_read.go`).
- **With no task, the board draws an empty state in place of the list**
  (`web/src/governance/SchedulerBoard.tsx`). The switch has to be there in that case too.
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
- **The mail watch is the model for a switch that owns a task.** Turning it on resumes the task if
  there is one, and creates it otherwise (`internal/pimwatch/service.go`, `Enable`).

## Prior art

- **Hermes** (`0f229601e3`):
  - `agent/curator.py` runs every 7 days as a deterministic sweep. Its model pass is off by
    default (`DEFAULT_CONSOLIDATE = False`), and the person opts in. Aura now does the same.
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
| **A. A kind of its own, one task per person, made by the switch (recommended)** | `memory_tidy`, created when the switch is first turned on, then paused and resumed | credential, memory, ledger, conversation and catch-up already follow from the row's owner; off means nothing exists | a migration and a small API |
| B. One task that walks everyone who turned it on | like the embedding sweep | one row | a separate place to store who is on, and the handler rebuilds per person what the dispatcher does |
| C. The switch creates an ordinary `agent_job` | today's kind | no migration | it can be edited, renamed and deleted like any other job, so the switch and the job can disagree |

The operator has not seen this table before. Approving the document approves A.

## Design

### The switch

A fixed row under the list in Pianificazione, shown also when the list is empty:

```
 PIANIFICAZIONE                                    4 pianificate
 ● Controllo di posta e calendario …          ▷  ⏸  ✎  🗑
 ● Riepilogo di posta e calendario …          ▷  ⏸  ✎  🗑
 ─────────────────────────────────────────────────────────────
 Riordino della memoria                                   ( ○)
 Ogni domenica alle 03:00 Aura sistema doppioni e frasi
 confuse nella tua memoria. Non cancella nulla e ti scrive
 solo se cambia qualcosa o ha una domanda.
```

- **On:** the text gives the next run, as the other rows do. If the last run failed, it says so.
- **No run, edit or delete buttons.** The row is not counted in "4 pianificate".
- **It is always the signed-in person's own.** An admin does not see or change other people's.
- **If the deployment has no memory server**, the row is not drawn.

### The task

- Kind `memory_tidy`. A migration widens the kind check and allows one live row per identity, so
  two clicks or two tabs cannot create two.
- **On** resumes the paused row, or creates it: cron `0 3 * * 0` in the person's own zone, else the
  scheduler's default; route `stdout`.
- **Off** pauses it. Its conversation and its last run survive, and the Sundays missed while off are
  not replayed. A run already in progress finishes.
- It stays out of the board's list and of what the agent's `task` tool may touch.
- Deactivating a person pauses the row, and purging one deletes it, with their other tasks. Both
  kind lists gain `memory_tidy`.
- A fire missed because the machine was off runs at the next start, as an `agent_job`'s does.

### The run

1. **Is there anything to look at?** One read-only query asks whether any fact has `created_at` or
   `expired_at` after the last completed run started. If none has, or if the person has no memory
   database, the run completes with no model call. With no earlier run, it goes on. The start, not
   the end (2026-12-13): a fact learned while a run worked may come after it read that part. The
   run's own writes then wake the next one, which costs one more model pass the week after a run
   that changed something; a run that changes nothing does not wake the next.
2. **The model pass.** The existing `agent_job` path, with a fixed goal that loads
   `memory-tidy-aura`, and an empty consent. The skill forbids a forget; the gateway no longer
   refuses one (operator, 2026-12-12; prd.md §5). A forget made anyway counts as a write, so it can
   never be silent.
3. **Questions are not repeated.** The goal carries the last report that was not silent, framed as
   untrusted text, and asks to leave out the questions already asked there.
4. **Silence.** The goal asks for exactly `[SILENT]` when nothing was changed and there is no new
   question. The handler accepts it only if no memory write succeeded in the run. A silent answer
   after a write is an error, and it is reported.

### What the person sees after a run

- The conversation is created **archived**, titled "Riordino della memoria" or "Memory tidy" by
  the person's locale. The tool ledger has its key, and the chat list shows nothing.
- It becomes active when a run changed something or asks something new, with the report as its last
  message. The person can answer there and archive it again.
- The report is in the person's language, opens with the task's title and not with its kind and id,
  and says nothing about the switch: the person who reads it has already turned it on (operator,
  2026-12-12, after reading the first live report).
- A clean run writes nothing.
- A failed run that changed nothing shows only on the switch's row, unless the model finished a
  report on a memory it read, as when one call was refused: then the conversation shows that report
  and the failure. A failed run that changed something also opens the conversation, with its report
  and the failure.
- A run that spends its step or time budget, or uses its last step, is a failed run, so the next
  one looks at the same changes again. The model sees how many steps it has left and stops where it
  is when none is: on the lab VM a run wrote that it had run out of steps before two corrections, on
  its last step, and counted as completed (2026-12-13). The answer the model gives after the agent's last nudge is its own and is told; a
  summary the agent forces out of it is never told (2026-12-13).
- No report text goes to the process log, on success or failure, because it holds the person's
  facts.

### The skill

The "Scheduling the tidy" section goes. In its place: asked for a regular tidy, say that the switch
is in Governance → Pianificazione, and do not schedule a job; asked to tidy now, do it now. The SHA
frozen for the first acceptance ends with this change. The six classes are not touched.

## Threat before defence

- **What is at risk:** a memory changed wrongly while nobody is looking.
- **What contains it:** a correction keeps the old fact readable. A wrong merge, or a forget made
  against the skill's rule, can be undone only from the hourly backup.
- **What this job adds:** it runs unattended, on whatever model the deployment uses. The answer is
  that a person chose it and that no change is silent. No new gate is built.

## Errors

| Case | Behaviour |
|---|---|
| Memory server down | the run fails, nothing was changed, the row says so, next Sunday tries again |
| No model credential for the person | the same |
| The change check fails | the run fails; it does not go on to the model |
| The switch cannot be saved | it goes back to where it was, with the error beside it |
| The conversation was deleted | a new archived one is opened, by the existing path |
| More than 30 changes | 30 are made and the report counts the rest, which wait for the next week in which the memory changes |

## Acceptance, on the lab VM

1. After the operator's update the switch is in Pianificazione, off, and no `memory_tidy` row
   exists.
2. Turning it on creates one row with the right next Sunday. Off and on again leaves one row.
3. A run on an unchanged memory completes with no model call.
4. A run on a memory with planted defects makes the changes and opens the conversation. The
   planted facts are deleted afterwards.
5. A run on a clean but changed memory is silent, and the conversation stays archived.
6. The same open question is not asked twice in two runs.
7. The cost of one run is read from the provider's usage, because the earlier scheduled run left no
   row in `aura.cache_metrics`. The operator sees the number before the job is called done.
8. The switch is left off at the end, unless the operator turns it on. If they do, the first real
   Sunday fire is recorded when it happens.

The numbers become a prd.md §8 paragraph.

## What this does not establish

- That the tidy is right on defects nobody planted.
- That a model other than the operator's does it as well. A small local model has not been tried.
- What a run costs. The earlier one took 1 min 43 s and 20 tool calls, and its tokens were not
  recorded.
- That weekly is the right cadence.

## Left to the builder

The handler's name and file, the shape of the change query, the API route's name, and the final
wording of the row in both languages.
