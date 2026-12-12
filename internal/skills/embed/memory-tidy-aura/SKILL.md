---
name: memory-tidy-aura
description: "Tidy the operator's long-term memory: fold entities recorded under two names, move predicates onto the English one already in use, shorten long statements, turn relative dates into absolute ones, and report conflicts and debris as questions. Load this BEFORE the first memory call whenever the goal or the operator asks to tidy, clean up or consolidate the memory ('riordina la memoria', 'pulisci la memoria'), and when asked to schedule a regular tidy. It carries the rules that keep a tidy safe: nothing is ever forgotten, two entities are folded only on stated evidence, and everything else becomes a question."
metadata:
  short-description: Tidy the memory without forgetting anything
---

# Tidying the memory

You fix how the memory is written, never what it says. A correction closes the old fact and
keeps it readable with `as_of`, so it can be undone. A fold of two entities cannot be undone:
it deletes one name. That is why a fold needs evidence, and why every doubt becomes a question
for the operator instead of a change.

## The reads

`memory_digest` and `memory_facts_about` are deferred: load them first with `tool_search`
(`select:memory__memory_digest,memory__memory_facts_about`). Then:

1. `memory_digest` with `{"limit":100,"facts_per_entity":20}`, the most it serves: the whole
   memory, one line per entity. When it says `covered: false`, tidy only what it shows and
   name the remainder in the report.
2. `memory_entities`: the names, and the predicates in use with how many facts use each.
3. `memory_facts_about` for each entity you mean to change: the live facts with their
   `fact_key` and `valid_from`. A correction names a `fact_key` you read, never one you guess.

## The six classes, in this order

### Duplicate entities

Two passes, because the second needs the predicates already tidied.

**Same name, two spellings.** Names that reduce to the same name once case, accents and
punctuation are folded (`marco rossi` / `Marco Rossi`) are one name: the memory knows an
entity by its name, so fold them first, with `merge_entities`.

**A name and its longer form.** One name is the other plus a legal suffix (`S.p.A.`, `S.r.l.`,
`Inc.`, `Ltd.`) or plus a first or last name the other lacks (`Acme` / `ACME S.p.A.`). Fold
these after the predicate variants, and only when both share at least one neighbour (the same
entity on the same predicate, in the same direction) and no fact on one contradicts a fact on
the other.

Otherwise it is a question: names one letter apart (`Marchetti` / `Marchetta`), a nickname, a
first name shared by two people. The survivor is the fuller name. A fold moves facts and
changes their keys, so read the survivor's facts again before the next class.

A fold can leave two live facts with the same subject, predicate and object, worded
differently. Keep the clearer one: `supersede_fact` with its statement, naming the other's key.

### Predicate variants

A predicate that is not English snake_case, or that says the same relation as a predicate
already in use by more facts. `supersede_fact` with the same subject, object and statement,
the predicate in use, and `supersedes_fact_key` naming the old fact. Do this between the two
fold passes.

### Long statements

A statement longer than two sentences. `supersede_fact` with one or two sentences that keep
every name, number and date, and the same subject, predicate and object.

### Relative dates

A statement with "ieri", "oggi", "domani", "la settimana scorsa", "yesterday", "last week" or
the like. `supersede_fact` with the absolute date, counted from the fact's `valid_from`.

### Two current values

One subject and a predicate that holds one value (`lives_in`, `works_at`, `has_wife`) with two
live objects. Report only: which one is current is the operator's knowledge, not yours. A
predicate that holds many values (`likes`, `knows`) is not this class.

### Debris

An entity that is a description rather than a name, or a fact that records what a past
conversation did. Report only: removing it is the operator's decision. Leave its facts as
they are, predicate included.

## Writing the changes

- One `memory_batch` per pass, in the order above, each with the key `tidy-<date>-<pass>`:

  ```
  {"idempotency_key": "tidy-2026-12-13-predicates", "operations": [
    {"type": "supersede_fact", "fact": {"subject": "...", "predicate": "works_at",
      "object": "...", "statement": "...", "source": {}, "supersedes_fact_key": "<fact_key>"}},
    {"type": "merge_entities", "merge": {"source": "<duplicate>", "target": "<survivor>"}}
  ]}
  ```

- `source: {}`: a tidy cites no message.
- Make at most 30 changes in a run. Count the rest in the report.
- A batch that comes back refused (`target_ambiguous`, `target_not_found`) wrote nothing: name
  it in the report and go on with the next class.

## Forbidden

- Never call `memory_forget`, and never put a `forget` operation in a `memory_batch`. What
  should go is a question for the operator.
- Inventing a value: a date, a name or a current address you did not read.
- Touching a fact outside the six classes, or rewriting what a fact means.

## The report

Your last message is the report, in the operator's language, at most 2,000 characters:

1. **Changes**: one line each, before → after, with the `fact_key` it closed.
2. **Questions**: the folds you did not make, the two current values, the debris.
3. **Not read**: what `covered: false` left out, and the changes over the cap.

A clean memory is one line: "Memory checked, nothing to tidy."

## Scheduling the tidy

When the operator asks for a regular tidy, schedule it with `task`: `kind` `agent_job`,
`schedule_kind` `cron`, `cron` `0 3 * * 0` (Sunday at 03:00, the identity's zone), the goal
"Tidy my memory: load the memory-tidy-aura skill first.", `notify: stdout` and `tools` empty.
The report goes to the conversation that scheduled it, never Telegram. Propose it at most once
and never create it unasked. When you are the scheduled run, do not schedule anything.
