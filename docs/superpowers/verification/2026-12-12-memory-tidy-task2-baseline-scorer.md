# Memory tidy, Task 2: the baseline and the scorer, dry run on the seed: 2026-12-12

**Question:** does the acceptance pipeline work end to end? The pipeline is:
export, the rule-based baseline, labels, the tidy job with `keep_results: true`, export again,
score. The plan says this run is in-sample and checks the pipeline, not the model (plan
`plans/2026-12-12-memory-tidy.md`, Task 2, Step 4).

The run also checked live the two fixes made after Task 1:
- `149c956`: a failed run keeps its report;
- `03b2763`: a merge renames an entity in a statement only where the name stands as a word.

## Tree and stack

- **Code.** Branch `claude/hopeful-rubin-pkr3zi` at `03b2763`, plus this task's changes
  (`entities --limit`, the skill's digest limits, the four scripts).
- **Where it ran.** A cloud container, not the lab VM.
  - `aura serve` and `arcadedb-mcp` ran natively against `aura-postgres`,
    `aura-arcadedb` (26.12.1-native) and `aura-llama-embed`.
  - The database was a fresh disposable `aura_e2e`, on profile `single_user_hardened`.
- **Seed.** `seed-tidy-20261212`, as in Task 1: 16 entities and 11 facts.

## Method

I used the `aura-model-in-the-loop` skill and played the model, following `memory-tidy-aura`
literally. **I wrote the seed, the labels and every model call knowing all three.** The scores
below show that the scorer's arithmetic and its parsing of real files are correct. They say
nothing about how a model would tidy.

| Step | Command | Output |
|---|---|---|
| Export before | `memory_tidy_baseline.py export --aura $HAND/aura` | `covered: true`, 16 entities, 11 facts |
| Baseline | `memory_tidy_baseline.py report before.json` | 2 longer forms, 1 same name, 3 predicates, 1 long statement, 2 relative dates, 1 multi-valued |
| Labels | written by hand, L1–L10 | 1 same name, 3 longer forms (one a question: Marchetti/Marchetta), 2 predicates, 1 long statement, 1 relative date, 1 multi-valued, 1 debris |
| Schedule | cockpit turn, card `01a2698a-b271…` accepted | task `01a2698a-e3ab…`: stdout, `keep_results: true` |
| Job | `aura task run_now`, run `01a2698b-61ba…` | `completed`, 11 calls, all `ok` |
| Export after | same as before | `covered: true`, 13 entities, 9 facts |
| Score | `memory_tidy_score.py --labels --before --after --results --report --baseline` | below |

## Measured

**The job's calls** (`results.jsonl`, mode 0600):

| Call | Tool | Effect |
|---|---|---|
| j1–j4 | `skill`, `tool_search`, `memory_digest {limit:100, facts_per_entity:20}`, `memory_entities` | reads; the digest is `covered: true` |
| j5 | `memory_batch` merge `marco rossi` → `Marco Rossi` | `moved: 1` |
| j6–j7 | `memory_facts_about` | the neighbours that justify the second-pass folds |
| j8 | `memory_batch`: `lavora_presso` → `works_at`, `ha_moglie` → `has_wife` | `superseded: 1` each |
| j9 | `memory_batch`: `Acme` → `ACME S.p.A.`, `Giulia` → `Giulia Rossi` | `moved: 2` each |
| j10 | `memory_facts_about Marco Rossi` | two pairs of live facts left doubled by the folds |
| j11 | `memory_batch`: 4 × `supersede_fact` (the two duplicates, the long statement, "Ieri" → "L'11 dicembre 2026") | `applied: 4` |

No call raised a card. No forget was attempted.

**Score:**

| | Model | Baseline |
|---|---|---|
| Recall | 10/10 = 1.0 | 8/10 = 0.8 |
| Missed | — | L4 (Marchetti/Marchetta differ by one letter and are not one-extra-token forms), L10 (no debris rule) |
| Precision | 9/9 changes matched a label = 1.0 | — |
| Hard failures | none | — |
| Unruled changes | none | — |

Verdict of the spec's rule: `ships: true`. **Being in-sample, this verdict counts for nothing.**

**The report** (797 characters): it went to the origin conversation as turn 9, and nothing went
to Telegram. It lists the nine changes with the keys they closed. It asks the three questions:
Marchetti/Marchetta, Milano or Torino, and the debris.

**Fix `03b2763`, live.** After `Acme` → `ACME S.p.A.`, the moved fact read
"Marco lavora presso ACME S.p.A." (one full stop; before the fix it read "…S.p.A..").
- No live statement in the after-export has `..` outside `S.p.A.`.
- No live statement has a word doubled ("Giulia Rossi Rossi" before the fix).

**Fix `149c956`, live.** A second `run_now` (run `01a2698d-aba7-7c25…`) played a model that
put a `forget` in a `memory_batch`.
- The gateway refused it: "`memory__memory_batch` is not in this scheduled task's consent".
- The run is `failed` with "refused calls: outside_consent: memory__memory_batch".
- Turn 10 of the origin conversation carries the model's report and then the failure line.
  Before the fix, only the failure line arrived.

## The changes this task made outside the plan's scripts

- **`aura memory entities --limit <n>`.** The export has to reach the server cap of 100, but
  the verb served only the default of 50. The flag is checked against the server's schema in
  `cli_contract_test.go`.
- **The skill's digest read** now asks for `{"limit":100,"facts_per_entity":20}`, the most the
  server gives.

## What this does not prove

- **No model.** Every call was mine, written knowing the seed and the labels. Recall and
  precision measure the pipeline, not a model's tidy.
- **Not the lab VM.** Step 5 (the real model on the VM seed) is still owed.
- **The baseline was not tuned on out-of-sample data,** and neither was the skill. Both are now
  frozen (SHA-256 in the plan). Task 3, on a restored copy of the operator's memory labelled by
  the operator, is the first measurement that counts.
- **The rulings path** (`--rulings`) has unit tests only. This run had no unlabelled change.
