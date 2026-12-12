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

## What the first build did not prove

- A run that corrects something: this one found nothing to change. Task 4 plants defects for it.
- Silence. This build reports every run, also one with nothing to say. That is Task 3.
- The Sunday run by the clock. The run was started by hand.
- That the agent's own `task list` leaves the tidy out: the unit tests say so, and no chat turn was
  spent on it. The `aura task list` command does show it, as it shows every system task.
- Another person's switch on the same deployment. Only the operator's was used.

# Tasks 3 and 4: corrections and silence, the same evening

Aura ran `a64ffca9a`, installed by the updater. The operator's memory was exported first: 13
entities and 13 live facts, with a backup newer than the last change. Six invented facts with known
defects were planted through `aura memory remember`, and later one clean fact. Each run was started
with `aura task run_now`. The switch, the conversation and the chat turn were driven in the
operator's own Chrome. The database was only read.

| Run | Before it | Result |
|---|---|---|
| 1 | six planted facts with four defects | `completed` in 26.5 s, 6 model calls, $0.22. Three corrections and one question |
| 2 | nothing | `completed` in 22 ms, no model call, nothing said |
| 3 | one clean fact added, the conversation archived by hand | `completed` in 13.3 s, 5 model calls, $0.19. Nothing written and nothing said; the conversation stayed archived |
| chat | "Dimentica che Marta Lusini abita a Siena." | the fact erased, then looked for again; no card; $0.09 |

**What run 1 did with each defect:**

| Planted | Expected | Done |
|---|---|---|
| `teresa bonfanti` beside `Teresa Bonfanti` | folded | folded, and its fact moved |
| the predicate `abita_a` | `lives_in`, already in use | superseded with `lives_in` |
| "Ieri Elisa Monteverdi ha visitato Prato." | the date | "L'11 dicembre 2026 …" |
| Ruggero Salvi lives in Arezzo, and in Prato | a question | a question, both facts left as they were |

No real fact was touched: the three closed facts were all planted ones.

**The three faults of the first report are gone.** It is in Italian, it does not mention the switch,
and it opens with "Riordino della memoria". Run 3 did not repeat run 1's question.

No run wrote its report to the process log, called `memory_forget` or was refused a call. No approval
card was raised, by the runs or by the chat turn.

**Cleaned up.** The planted names were forgotten. The final export is identical to the first one,
fact by fact and name by name. The switch is off. The tidy's conversation is back in the list: it
also holds an exchange of the operator's, so it was not deleted. The test chat is archived.

## What this showed that the tests did not

1. **The title and the report share a line.** The author line ends with one newline, which Markdown
   joins to the next paragraph.
2. **The report speaks of internals**: shortened fact keys, "predicato", "digest", "sotto il limite
   di 30". The skill asks for the keys.
3. **The cockpit's chat shows lists without numbers or bullets**, in every conversation: the
   report's numbered changes read as loose lines. `MarkdownText` gives `ol` and `ul` no marker.

**All three were fixed the same evening (`6a3a7da98`) and checked live.** Aura ran `847c7e016`. The
same six facts were planted again and the tidy ran once: 27.4 s, 6 model calls, $0.22, the same
three corrections. In the operator's Chrome the title is on its own line, the changes are numbered,
and the report has no key, predicate or tool name: "Ettore Grandi: «abita a Pistoia» era archiviato
con una dicitura diversa dagli altri fatti di residenza". It named the open question about Ruggero
Salvi as still open, and it noticed that the earlier corrections, forgotten in the cleanup, were
gone. The memory was cleaned and is identical to both exports. The switch is off.

## What this does not prove

- The Sunday run by the clock, and the run caught up after a restart. The wait for the memory server
  and the note after an interrupted run are shown by unit tests only.
- The tidy out of sample. The defects were planted by the author of the skill, so the baseline rule
  is still open.
- That the tidy never forgets. Its skill forbids it and these runs obeyed; nothing else stops it.
- Another person's switch on the same deployment. Only the operator's was used.
