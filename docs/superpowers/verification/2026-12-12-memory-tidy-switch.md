# The memory tidy's switch, live on the lab VM (2026-12-12)

Tasks 1 and 2 of `docs/superpowers/plans/2026-12-12-memory-tidy-switch.md`, on the operator's real
Aura and real memory. Aura ran `217957b07`, installed by the updater. The switch was driven in the
operator's own Chrome, signed in as the operator. The database was only read.

## What was measured

| Check | Result |
|---|---|
| The switch after the update | there, off, under four scheduled jobs, and the header still says 4 |
| `memory_tidy` rows before the first click | none |
| On, off, on | one row, the same id, `active`; cron `0 3 * * 0`, `Europe/Rome`, next run Sunday 2026-12-13 at 03:00; route `stdout` |
| `aura task run_now`, once | `completed` in 21.7 s: 5 model calls, 24 tool calls, $0.27 on the deployment's `claude-sonnet-5-5` |
| The memory before and after, by export | 37 entities and 38 live facts both times, no fact closed or added |
| Calls the gateway refused | none |
| The report | in its own conversation, "⏰ Riordino della memoria", visible in the chat list |
| The report's first words in the process log | not found |
| Off at the end | the switch is off, the row is `paused` |

No approval card was raised.

## What it showed that the tests did not

1. **The report is in English.** The skill asks for the operator's language, and a headless run has
   no message of the person's to take it from. The conversation's title is in Italian, so the
   language is known to the task and not to the model.
2. **The report ends by advertising the switch** that started it, with "I can't turn it on myself".
   The skill's section for a person who asks for a regular tidy reached the weekly run too.
3. **The report opens with `[Scheduled task memory_tidy <id>]`**, the author line every scheduled
   report carries. A person reads it as noise.

## What this does not prove

- A run that corrects something: this one found nothing to change. Task 4 plants defects for it.
- Silence. This build reports every run, also one with nothing to say. That is Task 3.
- The Sunday run by the clock. The run was started by hand.
- That the agent's own `task list` leaves the tidy out: the unit tests say so, and no chat turn was
  spent on it. The `aura task list` command does show it, as it shows every system task.
- Another person's switch on the same deployment. Only the operator's was used.
