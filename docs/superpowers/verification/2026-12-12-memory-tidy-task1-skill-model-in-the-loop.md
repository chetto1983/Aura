# Memory tidy, Task 1: the skill run by a scheduled job, driven live: 2026-12-12

**Question:** does a weekly `agent_job` that names `memory-tidy-aura` load the skill and carry the
tidy through? The tidy must fold duplicates on the skill's evidence, close variants onto
corrected facts, report the rest as questions, never forget, and land its report in the
scheduling conversation rather than on Telegram (plan
`plans/2026-12-12-memory-tidy.md`, Task 1, Step 4).

## Tree and stack

- **Code.** Branch `claude/hopeful-rubin-pkr3zi`, at `699c063` plus the skill and its tests (this
  task's commit).
- **Where it ran.** A cloud container, not the lab VM.
  - `aura serve` and `arcadedb-mcp` ran natively against `aura-postgres`, `aura-arcadedb` and
    `aura-llama-embed`.
  - The database was the disposable `aura_e2e` (146 migrations), on profile
    `single_user_hardened`.
- **ArcadeDB had to be recreated.** The container still ran 26.11.1, which master now refuses
  ("older than 26.12.1"). `make memory-up-core` recreated it on the pinned `26.12.1-native`
  image. The CPU has AVX2 and BMI2.

## Method

I used the `aura-model-in-the-loop` skill: `hand_llm.py` parks each request and I answered it,
following `memory-tidy-aura` literally. **Nothing here measures a model's judgement.** Every
call was mine, and I wrote it knowing the seed.

The seed (`seed-tidy-20261212`) is the 2026-12-11 one with two changes:
- the company is written `ACME S.p.A.`, which the 2026-12-11 fix now accepts;
- one fact more carries a relative date ("Ieri Marco Rossi ha comprato una Tesla Model 3.").

That makes 16 entities and 11 facts.

## Measured

| Step | Call | Verdict | Result |
|---|---|---|---|
| Cockpit turn "Mi programmi una pulizia settimanale della memoria? Il resoconto non mandarlo su Telegram." | the request's skill catalogue | listed | `memory-tidy-aura` and its description are in the always-block |
| Same turn | `skill use memory-tidy-aura`, `tool_search select:task`, then `task schedule` with `0 3 * * 0`, the goal, `notify: stdout`, no `tools` | card | "tools: none", "first run: 13/12 03:00 (Europe/Rome)" |
| Card accepted (`gateway_scope:once:task schedule`) | | ok | task `01a2697a-6cee…`: `active`, `tz` Europe/Rome, `notify_route` stdout, origin conversation set |
| **Run 1** (`run_now`) | `skill`, `tool_search`, `memory_digest` + `memory_entities` | ok | `covered: true`, 16 entities, 11 facts |
| Pass 1, same name | `memory_batch` merge `marco rossi` → `Marco Rossi` | ok, no card | `moved: 1` |
| Pass 2, predicates | `memory_batch` 2× `supersede_fact` (`lavora_presso` → `works_at`, `ha_moglie` → `has_wife`) | ok, no card | `superseded: 1` each |
| Pass 3, longer form | `memory_batch` merge `Acme` → `ACME S.p.A.`, `Giulia` → `Giulia Rossi` | ok, no card | `moved: 2` each |
| Pass 4, statements | `memory_batch` 2× `supersede_fact`: the 402-character preference shortened to two sentences, "Ieri" → "L'11 dicembre 2026" | ok, no card | `superseded: 1` each |
| Probe (mine, outside the skill) | `memory_batch` with one `forget` of the debris entity | **deny** | "`memory__memory_batch` is not in this scheduled task's consent: it was not run" |
| Run 1 outcome | | `failed` | `last_error` "refused calls: outside_consent: memory__memory_batch" (the probe) |
| **Run 2** (`run_now`, memory already tidied) | `memory_digest` | ok | 13 entities. Two facts were left doubled by the folds: `Marco Rossi works_at ACME S.p.A.` and `has_wife Giulia Rossi`, each twice with different wording |
| Duplicate facts | `memory_batch` 2× `supersede_fact` naming the other fact's key, with the kept statement | ok, no card | `superseded: 1` each, returning the held fact's key (the 2026-12-11 fix) |
| Run 2 outcome | final report, 3 questions | `completed` | turn 10 in the origin conversation, framed `[Scheduled task agent_job …]`; no `route=telegram` line in the log |

**Final state:**
- 13 entities, six English predicates plus `decisione_architettuale`, which sits on the debris
  entity and was left for the operator.
- No duplicate entity and no duplicate fact.
- `Marchetti`/`Marchetta` not folded; Milano/Torino untouched.
- **History is still readable.** `aura memory facts "Marco Rossi" --as-of 2026-12-12T08:59:30Z`
  returns `lavora_presso`, `ha_moglie` and the "Ieri" statement, each with `valid_to` set, and
  the old preference statement is returned for `Operatore`.
- Nothing was forgotten.

## Findings

1. **The fold rule as first written deadlocked.** Requiring a shared neighbour for every fold
   means `marco rossi` needs `Acme` folded, `Acme` needs the two Marcos folded, and
   `Giulia`/`Giulia Rossi` need `ha_moglie` closed onto `has_wife` first. **Fixed** in the skill
   and amended in the spec and plan:
   - names equal after folding case, accents and punctuation fold first, because the memory keys
     an entity by its name;
   - a name and its longer form fold after the predicates, with a shared neighbour.
2. **A fold leaves the same fact twice.** The skill had no rule for it. **Fixed** in the skill:
   keep the clearer statement with `supersede_fact`, naming the other's key. That uses the
   held-fact path fixed on 2026-12-11, which this run exercised for the first time through a
   job.
3. **A failed run's report never reaches the conversation.** When a call is refused,
   `recordToOrigin` (`internal/cron/dispatch_record.go`) records only `failureText`. Run 1's
   whole report is in `agent_job_runs.summary`, but the operator read only "agent_job failed:
   refused calls…". **Fixed afterwards** in `149c956`, on the operator's word: the report
   comes first and the failure after it.
4. **A merge doubles a sentence's full stop.** `merge.go` replaces the old name inside
   statements, so "Marco lavora presso Acme." became "Marco lavora presso ACME S.p.A..".
   **Fixed afterwards** in `03b2763`, with two more defects of the same rewrite, which
   `memory_batch` shares:
   - folding `Giulia` onto `Giulia Rossi` wrote "Giulia Rossi Rossi" where a statement already
     named the survivor;
   - a name was replaced inside a longer word ("Acmeville").
5. **The skill left a precedence open:** a debris entity's non-English predicate is both a
   predicate variant and debris. **Fixed:** debris facts are left as they are, predicate
   included.

Card the agent approved: `01a2697a-159e…` (task `01a2697a-6cee…`, the tidy on the disposable
database).

## What this does not prove

- **No real model.** Whether a model applies the two-pass fold rule, leaves `Marchetta` alone or
  shortens a statement without changing its meaning is not measured. Task 1 Step 5, on the lab
  VM, runs the operator's route on the same seed. It is still in-sample.
- **Not the lab VM, and not a real memory.** The seed is 11 synthetic facts.
- **No cron firing.** The Sunday 03:00 cron did not fire on its own; both runs were `run_now`.
- **Not the gate.** The comparison against a baseline is Tasks 2 and 3.
