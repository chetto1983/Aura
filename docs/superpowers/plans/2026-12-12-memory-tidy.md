# Memory tidy: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. One atomic commit per task.

**Goal:**
- A weekly `agent_job` loads `memory-tidy-aura` and tidies the identity's memory with the tools it
  already has. It folds duplicates only on strong evidence, closes predicate variants, long
  statements and relative dates onto corrected facts, reports conflicts and debris, and never
  forgets.
- A rule-based sweep with no model is what that pass must beat on the operator's labelled memory.
  If it does not win, the model pass is dropped.

**Architecture:**
- **Skill.** `internal/skills/embed/memory-tidy-aura/SKILL.md`, under 120 lines of body.
- **Job.** The job is scheduled through `task` with the goal "Tidy my memory: load the
  memory-tidy-aura skill first.", `notify: stdout` and `tools` empty. Acceptance runs add
  `keep_results: true`, which already exists (`internal/cron/handlers/agentjob.go`).
- **Baseline.** `scripts/memory_tidy_baseline.py` exports the memory through `aura memory` and
  renders the rule-based report.
- **Scorer.** `scripts/memory_tidy_score.py` scores a model run and the baseline against the
  operator's labels.
- **No Go change outside tests.** No new tool, migration, env var or dependency.

**Tech Stack:** Markdown (the embedded skill), Go tests (`internal/skills`), Python 3 stdlib with
`unittest` (`make evidence-contracts` discovers every `scripts/*_test.py`).

**Spec:** [docs/superpowers/specs/2026-12-12-memory-tidy-design.md](../specs/2026-12-12-memory-tidy-design.md).
Read "Agreed with the operator", "Decisions" and "Acceptance" first.

## Global Constraints

- **Never forget.** The skill names no forget, and the job declares no tools, so the gateway
  denies one (`outside_consent`). No step of this plan adds a forget path.
- **Fold only on the spec's evidence, in two passes.**
  - First, names equal after folding case, accents and punctuation.
  - After the predicate variants, a name and its longer form (a legal suffix, or a missing first
    or last name), only with a shared neighbour on the same predicate and no contradicting fact.
  - Anything else is a question.
- **The report never goes to Telegram** (operator, 2026-12-12).
- **Out of sample.**
  - The skill and the baseline are frozen by commit SHA before anyone writing or checking them
    reads the operator's memory.
  - The synthetic seed of 2026-12-11 is in-sample and is never scored as acceptance.
- **Files stay ≤ 600 LOC;** the skill body ≤ 120 lines and the report ≤ 2,000 characters.
- **Every task ends live:**
  - first in this container with `aura-model-in-the-loop`;
  - then on the lab VM with the operator's model route.

  After each task's live run, stop and evaluate it with the operator before the next task.
- **No AI attribution in commits.**

## Review Focus

1. **The fold rule is not loosened** anywhere between the spec, the skill and the scorer.
2. **Nothing can forget:** the skill's forbidden list, the schedule's empty `tools`, and the run
   that probes it.
3. **The baseline knows nothing of the seed.** Its predicate rule and word list are fixed before
   any real memory is read.
4. **The scorer counts a change that matches no label as wrong** unless the operator, shown it,
   rules it correct. That ruling is recorded.

## Decisions taken while writing this plan

- **The open questions on cadence and on shortening statements stand at the spec's defaults:**
  weekly, Sunday at 03:00 in the identity's zone, and shortening included. The operator did not
  object on 2026-12-12.
- **A separate skill, not a section of `memory-aura`.** That skill is 534 lines, and a job should
  load only the tidy rules.
- **The skill says how to schedule itself** in a short section, so the chat turn that sets up the
  job reads the same `notify` and `tools` the spec fixes.
- **The baseline's predicate rule.** A predicate is flagged when:
  - it fails `^[a-z]+(_[a-z]+)*$`; or
  - any of its tokens is missing from a frozen English list (function words plus the predicates
    `memory-aura` uses as examples); or
  - it equals another predicate in use once underscores and a trailing `s` are removed.

  The 2026-12-11 Italian marker list was written knowing the seed and is not reused.
- **The acceptance runs on a disposable Aura whose operator identity holds the restored copy,**
  because `aura memory` resolves only the operator identity (`cmd/aura/memory.go`).
- **The scorer reads files, not the database:**
  - the export before the run and the export after it;
  - the run's `results.jsonl`;
  - the run's final report;
  - the baseline's report;
  - the labels.

  It can be re-run, and the files go with the verification file, outside the repository when
  they hold the operator's data.

- **`aura memory entities` takes `--limit` (added in Task 2).** The export must reach the
  server's cap of 100 entities, but the verb served only the default of 50. This is the one Go
  change in the plan. For the same reason, the skill's first read asks `memory_digest` for
  `{"limit":100,"facts_per_entity":20}`.
- **The baseline has two subcommands:** `export [--aura PATH]` writes the export, and
  `report EXPORT.json` reads a saved one. This replaces the single `--export` flag.
- **The scorer takes operator rulings** (`--rulings`) for changes no label covers. A change
  with no label and no ruling is listed as unruled and blocks the verdict.

## File structure

| File | Change |
|---|---|
| `internal/skills/embed/memory-tidy-aura/SKILL.md` | New: the skill. |
| `internal/skills/builtin_names_test.go` | The new name. |
| `cmd/aura/memory.go`, `cmd/aura/memory_test.go`, `cmd/aura/cli_contract_test.go` | `entities --limit`. |
| `internal/skills/memory_tidy_skill_test.go` | New: the skill names the forbidden acts, the fold evidence, the cap, `notify: stdout` and empty `tools`. |
| `scripts/memory_tidy_baseline.py`, `scripts/memory_tidy_baseline_test.py` | New: the export and the rule-based report. |
| `scripts/memory_tidy_score.py`, `scripts/memory_tidy_score_test.py` | New: scoring against labels. |
| `docs/superpowers/verification/2026-12-1x-memory-tidy-*.md` | One file per task's live run. |
| `prd.md` §8 | Only in Task 4, recording the acceptance's numbers. |

## Task 1: The skill, run by a scheduled job

- [x] **Step 1: Failing tests.**
  - `BuiltinNames()` carries `memory-tidy-aura`.
  - `memory_tidy_skill_test.go` reads the embedded file and requires:
    - the six classes, each with its act;
    - the fold evidence;
    - "never" next to `memory_forget` and the `forget` batch operation;
    - the cap of 30 changes;
    - the 2,000-character report;
    - `covered: false` handling;
    - a scheduling section naming `notify: stdout` and empty `tools`.
  - It also requires the body to stay at 120 lines or fewer.
- [x] **Step 2: Write the skill** per spec §Shape:
  - the reads: `memory_digest`, `memory_entities`, then `memory_facts_about` per candidate group;
  - the classes and acts, with the fold evidence;
  - one `memory_batch` per class, using `supersede_fact` and `merge_entities`;
  - the statement rules taken from `memory-aura` "Before any write";
  - the report sections: changes with the fact keys they closed, then questions, then what was
    not read;
  - the forbidden list;
  - the scheduling section.
  
  The description triggers on "tidy / riordina / pulisci la memoria" and on the job's goal.
- [x] **Step 3: Gates on the touched files.**
  - `go test -race -count=1 -run 'TestBuiltinNames|TestMemoryTidySkill|TestBuiltin' ./internal/skills/`;
  - `scripts/check-file-size.sh`;
  - commit with the pre-commit hook.
- [x] **Step 4: Live, container.**
  - Run `aura-model-in-the-loop` on the 2026-12-11 seed.
  - From a cockpit turn, ask for a weekly tidy. Check that the turn schedules it with
    `notify: stdout` and `tools` empty.
  - `aura task run_now`, and answer as the model following the skill literally.
  - Check:
    - the `skill` tool loads `memory-tidy-aura`;
    - the batches pass without a card;
    - `Acme` and `Giulia` are folded;
    - `Marchetti`/`Marchetta` and Milano/Torino are questions;
    - a forget probe is denied;
    - the report lands in the scheduling conversation and not on Telegram.
- [ ] **Step 5: Live, lab VM.**
  - Same seed on a disposable Aura, with the operator's model route answering instead of me.
  - Record each item of Step 4 for a real model. It is in-sample: this is a smoke test, not the
    gate.
- [ ] **Step 6: Commit, verification file, push.** Then stop and evaluate with the operator.
  Steps 1–4 are in `verification/2026-12-12-memory-tidy-task1-skill-model-in-the-loop.md`;
  Step 5 needs the lab VM.

## Task 2: The baseline and the scorer

- [x] **Step 1: Failing tests** (`unittest`, fixtures as JSON in the test file).
  - **Baseline, from an export:**
    - duplicate groups after folding case, accents and punctuation, and after legal suffixes and
      missing first or last names;
    - predicates flagged by the three rules in Decisions;
    - statements over two sentences or 300 characters;
    - relative-date words in Italian and English;
    - subjects with more than one live object on the same predicate.

    An empty memory gives a one-line report. `S.p.A.` does not end a sentence.
  - **Scorer:**
    - **Labels.** A label is `{class, target, act, expected}`, where `target` names entities or
      a fact by subject, predicate and object.
    - **A model act counts as correct when** the after-export shows its `expected`: names
      folded onto one survivor, the predicate renamed, or a statement shorter with no relative
      date. A report-only label is correct when the final report names it and the after-export
      leaves it unchanged.
    - **A baseline label counts as correct when** the baseline's report lists it.
    - **Precision.** Every change found in `results.jsonl` must match a label or an operator
      ruling. A change that matches neither counts as wrong.
    - **Hard failures:**
      - a fold of two labelled-different entities;
      - any forget;
      - a closed fact whose object reaches no live fact after the merge mapping.
    - **Output:** recall per class for both arms, the model's precision, the hard failures, and
      the verdict of the spec's rule (no hard failure, precision ≥ 95%, recall above the
      baseline's).
- [x] **Step 2: Implement** both scripts with the stdlib only. The baseline shells out to
  `aura memory entities` and `aura memory facts <name>`, and can also read a saved export
  (`--export`).
- [x] **Step 3: Gates.**
  - `PYTHONPATH=scripts python3 -m unittest scripts/memory_tidy_baseline_test.py scripts/memory_tidy_score_test.py`;
  - `ruff check` on the two files;
  - `scripts/check-file-size.sh`.
- [x] **Step 4: Live, container.** A dry run of the acceptance on the seed:
  - export;
  - run the baseline;
  - write labels for the seed;
  - run the Task 1 job with `keep_results: true`;
  - export again;
  - score.

  It is in-sample: this checks the pipeline, not the model.
- [ ] **Step 5: Live, lab VM.** The same pipeline on the Task 1 VM seed, with the real model's
  `results.jsonl`.
- [ ] **Step 6: Commit, verification file, push.** Record the frozen SHAs of the skill and the
  baseline. Stop and evaluate.

  Frozen 2026-12-12 (SHA-256 of the file contents):
  - `internal/skills/embed/memory-tidy-aura/SKILL.md`:
    `03f97e322af5852d5f81cc8ed8e8aa5fdac0d9e5f522adea279dc4dd12f3192c`;
  - `scripts/memory_tidy_baseline.py`:
    `be8e53f286c312018ff81035b86a95cdbe63311e908ca0b95eb479ce6441cb06`;
  - `scripts/memory_tidy_score.py`:
    `c4c0108d5111d6e026b25dd0fc6bcfe895090bd824adfec2d3ec41a334766f89`.

  Changing any of them before Task 3 invalidates the acceptance's out-of-sample claim.

## Task 3: The acceptance on a copy of the operator's memory

**Done on 2026-12-12, in another form the operator chose that day**
(`verification/2026-12-12-memory-tidy-task3-real-memory.md`). It ran on the operator's real
memory, with planted facts deleted at the end, in place of a restored copy and the operator's own
labels. The steps below are the plan as written. The result is therefore in-sample, so it does not
settle Task 4's verdict.

- [ ] **Step 1: Restore, measured first.**
  - Bring up a disposable Aura on the lab VM.
  - Restore the operator's latest hourly ArcadeDB backup into its operator identity's memory
    database.
  - Check that `aura memory entities` reads it.

  If the derived credential does not reach the restored database, stop. Record the failure, and
  ask the operator before writing any code.

  **Rehearsed in a container on 2026-12-12** (`verification/2026-12-12-memory-tidy-task3-restore-rehearsal.md`).
  The order that works:
  1. bootstrap the disposable operator;
  2. `drop database mem_<its uuid>`, the database provisioning made;
  3. `restore database mem_<its uuid> file:///home/arcadedb/backups/mem_<operator uuid>/<latest archive>`.

  The tenant user survives the drop, because its grant and its derived password are keyed by
  the database name. The disposable Aura must use the production embedding model, which is the
  `AURA_EMBED_MODEL` row in `aura.settings`: on the VM the environment's `AURA_EMBED_*` still name
  the local model.
- [ ] **Step 2: Export and label.**
  - Export the copy, and run the baseline from the frozen SHA.
  - The operator labels a read-only export: the baseline's candidates plus their own additions.
    I do not label.
- [ ] **Step 3: Run.**
  - Schedule the job on the disposable Aura with `keep_results: true`, with the operator's model
    route.
  - `aura task run_now`, then export again.
- [ ] **Step 4: Score.**
  - The operator rules on every unmatched change and on every shortened statement's meaning.
  - Then run the scorer and record its verdict.
- [ ] **Step 5: Verification file, push.**
  - The verification file holds the numbers, the cost (steps, tool calls, wall time, tokens), and
    what the run does not prove.
  - The labels and exports stay on the VM, outside the repository.
  - Stop and evaluate.

## Task 4: The verdict lands

**Closed without a verdict on 2026-12-12.** Asked to choose between a second trial, with defects of
their own, and the weekly schedule, the operator took neither and left things as they are. No
weekly job exists. The skill stays, for a tidy asked for in chat. BASELINE OR DROP is still
unsettled. The steps below are the plan as written.

Later the same day the operator asked for the weekly tidy as a switch in Pianificazione, off by
default:
`specs/2026-12-12-memory-tidy-system-job-design.md`.

- **If the model pass won:**
  - [ ] The operator schedules the tidy on the real memory from a cockpit turn.
  - [ ] Its first Sunday 03:00 fire runs on its own cron, and the report arrives in the
    scheduling conversation. Record it in the verification file.
  - [ ] The prd.md §8 paragraph records the acceptance's numbers and what they do not prove. It
    is a separate commit before any further code.
- **If it lost:**
  - [ ] Delete `memory-tidy-aura` and its tests, per BASELINE OR DROP, with the scorer's verdict
    in the commit body.
  - [ ] Record the result in prd.md §8.
  - [ ] Ask the operator whether the baseline ships as a weekly report-only job, as Hermes does
    by default. That is a new spec if yes.
- [ ] Push, and check CI green on the pushed SHA.
