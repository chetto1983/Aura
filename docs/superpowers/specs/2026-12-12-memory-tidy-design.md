# Memory tidy: one skill, one weekly job, and a baseline to beat

Proposed on 2026-12-12 at `ef0ba99`. The demand is the 2026-11-28 memory
(`2026-11-28-memory-write-rules-design.md`): predicates in two languages, paragraph-long
statements, a description coined as an entity. The write rules stop new defects. Nothing removes
the ones already written. Step 0 was measured on 2026-12-11
(`verification/2026-12-11-memory-tidy-model-in-the-loop.md`). Everything else here is a reading of
code, and the acceptance section names the measurements that decide.

The consolidation spec rejected "OpenClaw's nightly dreaming" as "a model call with no baseline"
(`2026-10-09-consolidation-best-of-design.md`, Not taken). This spec answers that objection:
the model pass ships only if it beats a rule-based sweep on the operator's real memory, and is
dropped otherwise (CLAUDE.md, BASELINE OR DROP).

## Agreed with the operator, 2026-12-12

- **Folds only on strong evidence** (open question 1, option b). The skill folds on the evidence
  in Decisions and puts every other candidate in the report as a question. No `SAME_AS` link or
  alias is built in this release.
- **No report on Telegram** (open question 2). The job is scheduled with `notify: stdout`, so the
  report lands in the conversation that scheduled it.
- **Cadence and statement shortening were not answered** (open questions 3 and 4). The defaults
  stand unless the operator objects: weekly, Sunday at 03:00 in the identity's zone, and
  shortening included, with its meaning checked by the operator in acceptance item 4.

Plan: `docs/superpowers/plans/2026-12-12-memory-tidy.md`.

## What step 0 measured (2026-12-11)

These were measured in a cloud container on a synthetic seed of 10 facts, with me playing the model:
- **The tools are enough.** One `agent_job` with the existing tools did the whole tidy, headless
  and with no forget:
  - three duplicate groups folded;
  - two Italian predicates closed onto English ones;
  - a 402-character statement shortened;
  - `Luca Marchetti`/`Luca Marchetta` and the two live `lives_in` values reported as questions.
- **Three defects were fixed the same day**, with the operator's ruling that memory is not
  destructive (prd.md §5 and §8, 2026-12-11):
  - a supersede onto a held fact was dropped silently;
  - `memory_batch` and `memory_merge_entities` needed consent;
  - `S.p.A.` was refused as prose.
- **The rules do not fit in a goal.** An `agent_job` goal is capped at 1,000 characters, so the
  rules belong in a skill that the goal names, as the briefing does.
- **The dumb baseline.** It folds case and accents, looks for Italian markers in predicates, finds
  more than one live object per subject and predicate, and flags statements over two sentences
  or 300 characters. On the seed it found:
  - 1 of 3 duplicate groups;
  - 3 of 3 Italian predicates, an upper bound, because the marker list was written knowing the
    seed;
  - the conflict and the long statement;
  - not the debris entity.

Not measured: any real model's judgement, the operator's real memory, the lab VM, and the
delivery of the report.

## Read in the tree, `ef0ba99`

- **What can be undone:**
  - **A supersede.** It is bitemporal: the closed fact keeps its `valid_to` and is returned by
    `--as-of`, so a wrong supersede is undone by a second one.
  - **A merge.** It is physical. `internal/arcadedb/merge.go` moves each fact onto the survivor,
    rewrites the duplicate's name inside statements, and runs
    `MATCH (s:Entity {name: $source}) DETACH DELETE s`. A wrong merge is not undone by any tool.
    The only way back is the hourly backup (`docker/arcadedb/backup.json`, 60 minutes, `maxFiles`
    60), which loses every write made since that backup.
- **What the model can read:**
  - `memory_digest` returns the whole memory as one line per entity, with `covered: false` when
    the memory is larger than the index (`internal/arcadedb/browse.go`, `Digest`).
  - `memory_entities` returns the entities and the predicates in use with their counts, which are
    the input for normalising predicates.
  - `graph_diagnostics` returns components and degrees.
- **What the model can write:**
  - `memory_upsert_fact` with `supersedes_fact_key`, and `memory_batch` with `supersede_fact` and
    `merge_entities`, both without a card since 2026-12-11.
  - A `memory_batch` that forgets is Destructive, and so is `memory_forget`. A scheduled job that
    did not declare them on its card is denied with `outside_consent`, as run 3 showed.
- **Where the skill would live and how a job reaches it:**
  - Embedded skills are under `internal/skills/embed/<name>/SKILL.md`, and
    `internal/skills/builtin_names_test.go` pins their names.
  - A job reaches a skill through the `skill` tool when its goal names the skill, as
    `briefing-aura` does.
- **`memory-aura` already has a "Maintenance, when the operator asks" section**
  (`internal/skills/embed/memory-aura/SKILL.md:443`), but it covers only `memory_reembed` and
  `graph_schema`. The tidy does not belong in that 534-line skill: a job loads only what it
  needs, and a 30 KB tool result is the first thing compaction evicts (2026-11-28).

## LibreChat / Hermes

Read at LibreChat `0587a81` and Hermes Agent `002cf073` (shallow clones, 2026-12-12; nothing run).

- **LibreChat** (`packages/api/src/agents/memory.ts:200-366`):
  - Memory is key/value. `set_memory` upserts by key, `delete_memory` removes, and a `tokenLimit`
    over all values refuses a write once the store is full ("Memory storage exceeded").
  - The store is kept small by refusal, never by consolidation. There is no pass that merges or
    rewrites entries.
  - Nothing to take: Aura's memory has no size limit to enforce, and refusing writes is the
    opposite of what the tidy is for.
- **Hermes, memory** (`tools/memory_tool.py:165-218`, `agent/background_review.py`):
  - After a turn, a forked agent reviews the conversation and may write to memory.
  - **An unattended fork may only `add`.** Its `patch` and `remove`, alone or inside a batch, are
    not applied: they are *staged* for the user's approval (`/memory pending`), "because a plain
    denial would drop the consolidation request with no surfacing path at all". If staging
    fails, the call is denied.
  - When memory is full, the model must reissue one batch that shortens or removes entries.
- **Hermes, curator** (`agent/curator.py`;
  `skills/autonomous-ai-agents/hermes-agent/references/background-systems.md:53-78`):
  - The skill lifecycle is a deterministic sweep. It runs after 7 days and once the agent has
    been idle for 2 hours, marks skills stale after 14 days and archives them after 30, and costs
    no tokens.
  - The model pass that consolidates overlapping skills is **off by default**
    (`DEFAULT_CONSOLIDATE = False`) and opt-in per run.
  - "Never deletes — max destructive action is archive", with a tar.gz backup taken before each
    run. Pinned items are exempt.
- **What Aura takes:**
  - **Hermes's order: the deterministic sweep first, the model pass behind a gate.** Here the gate
    is the baseline comparison, not a config flag. If the model loses, the sweep is what remains.
  - **Hermes's "never delete".** It is already Aura's: supersede is the archive, and `--as-of` is
    the restore. Forget stays out of the tidy.
  - **Hermes's staging, only for what cannot be undone.** Aura's ruling is that memory is not
    destructive, so supersedes and folds that are certain run without asking. A merge the skill
    is not certain of is written into the report as a question, where Hermes would stage it: the
    operator answers in conversation, and no new pending store is built.
  - **Not LibreChat's limit**, for the reason above.

## Ecosystem search (2026-12-12)

The searches were "open source agent memory consolidation knowledge graph entity deduplication
background job" and "Letta sleep-time agent memory consolidation; Graphiti entity deduplication;
mem0 memory update merge". Every candidate is tied to its own store, so none can take over an
ArcadeDB tenant database as it is:
- **Neo4j Labs agent-memory** (consolidation how-to): entity dedup defaults to a dry run that only
  lists candidates. When applied, it links the two with `[:SAME_AS {status:'auto_consolidated'}]`
  and writes an audit node, but does not merge or delete. That is the reversible form of a merge,
  and it is open question 1.
- **memharness ConsolidatorAgent:** a scheduled daily run at 03:00 with a similarity threshold of
  0.90. It is evidence of the pattern, and its licence was not checked.
- **Letta sleep-time agents:** a background agent that rewrites memory blocks, which their own
  docs call experimental. They are text blocks, not a graph.
- **MIRIX-2.0 AutoDream and MindMemOS** are papers, not code. Both keep consolidation off the
  write path, bound each pass, and prefer a link over a merge when identity is uncertain.
- **`grandamenium/dream-skill`** (`2286341`) runs four phases (orient, gather signal, consolidate,
  prune and index) on Markdown files:
  - it **deletes** contradicted entries, which is the opposite of Aura's bitemporal model;
  - **its relative-date rule is taken:** "yesterday" becomes an absolute date.

## Threat before defence

- **What is at risk:** the operator's memory, from the model folding two different people or
  companies, or rewriting a statement into something it did not say.
- **What already contains it:**
  - A rewritten statement is a supersede, undone with `--as-of` and a second supersede.
  - A wrong merge is contained only by the hourly backup.
  - A forget is denied headless by the gateway. (Until later on 2026-12-12: prd.md §5. Since then
    only the skill's rule keeps a tidy from forgetting.)
- **So the only harm that needs a defence is a wrong merge.** The defence is not a gate,
  because the operator ruled that merges run without a card. It is a rule in the skill (fold only
  on the evidence below, report the rest), and an acceptance that fails on a single wrong merge.

## Decisions (proposed)

- **A skill and a scheduled job, no new subsystem.**
  - The skill is an embedded `memory-tidy-aura`.
  - The operator schedules it through `task` like any `agent_job`, with the goal "Tidy my memory:
    load the memory-tidy-aura skill first.", with `notify: stdout` and `tools` empty. The agent
    proposes it at most once and does not create it unasked (as the briefing does).
  - No new tool, table, cockpit page or server code, unless the acceptance measures a need.
- **Six defect classes, each with one act:**

  | Class | Act |
  |---|---|
  | Duplicate entity, same thing under two names | `merge_entities`, only on the evidence below; otherwise a question in the report |
  | Predicate variant (not English snake_case, or a synonym of a predicate already in use) | `supersede_fact` onto the predicate in use, same subject, object and statement |
  | Statement longer than two sentences | `supersede_fact` with one or two sentences that keep every name, number and date |
  | Relative date in a statement ("ieri", "last week") | `supersede_fact` with the absolute date, computed from the fact's `valid_from` |
  | Two live objects on a predicate that holds one (`lives_in`, `works_at`) | report only: which value is current is the operator's knowledge, not the model's |
  | Debris: an entity that is a description, or a fact about a past session | report only: removing it is a forget, and forget is the operator's |

- **Evidence for a fold**, in two passes (amended 2026-12-12 while writing the skill, below):
  - **Same name, two spellings.** Names equal after folding case, accents and punctuation are
    folded with no further evidence, in the first pass. The memory keys an entity by its name,
    so two people both called "Marco Rossi" are already one entity, and a second spelling adds
    no risk.
  - **A name and its longer form.** One name is the other plus a legal suffix (`S.p.A.`,
    `S.r.l.`, `Inc.`) or a surname or first name the other lacks. These are folded only when
    the two share at least one neighbour (the same entity on the same predicate, in the same
    direction) and no fact on one contradicts a fact on the other. This pass runs after the
    predicate variants.

  Anything else (`Marchetti`/`Marchetta`, a nickname, a shared first name alone) is a question.

  **Why two passes.** The first wording required a shared neighbour for every fold. On the
  2026-12-11 seed that deadlocks:
  - `marco rossi` shares a neighbour with `Marco Rossi` only once `Acme` is folded onto
    `ACME S.p.A.`;
  - that fold needs the two Marcos folded first;
  - and `Giulia`/`Giulia Rossi` share `Marco Rossi` only once `ha_moglie` becomes `has_wife`.
- **Bounded and reported.**
  - At most 30 changes per run, one `memory_batch` per pass.
  - The report lists every change with the fact keys it closed, so the operator can read back
    with `--as-of` and reverse it.
  - When `memory_digest` says `covered: false`, the run tidies what it read and says so.
  - It never calls `memory_forget` and never puts `forget` in a batch. The job is scheduled with
    `tools` empty, so the gateway denies a forget whatever the model does.
- **The baseline is the gate.** `scripts/memory_tidy_baseline.py` is the deterministic sweep of
  step 0, turned into a report with the same sections as the model's. It reads through
  `aura memory` and writes nothing.
  - The model pass ships only if it beats the baseline on the operator's memory, which neither
    the skill nor the baseline was written from.
  - If the model does not win, the model pass is dropped. Whether the baseline then ships as its
    own weekly job is a separate decision, Hermes's default.
- **No PRD amendment before the measurement** (§PRD-first). The acceptance's numbers become
  prd.md §8's paragraph.

## Shape

### Skill, `internal/skills/embed/memory-tidy-aura/SKILL.md`

- The frontmatter follows the other embedded skills.
- The body stays under 120 lines:
  - **The reads, in order:** `memory_digest`, then `memory_entities` (with its predicates), then
    `memory_facts_about` for each candidate group.
  - **The six classes** and the act for each, with the evidence rule for a fold.
  - **The write form:** `memory_batch` with `supersede_fact` and `merge_entities`, the same
    statement rules as `memory-aura`'s "Before any write", and the cap of 30 changes.
  - **The report.** Changes with fact keys, then questions, then what was not read, in at most
    2,000 characters. A clean memory is one line.
  - **Forbidden:** forget in any form, inventing a value, and touching a fact outside the six
    classes.
- `builtin_names_test.go` gains the name. A test keeps the skill naming the forbidden acts and
  the fold evidence, as the 2026-11-28 test does for the write rules.

### Baseline, `scripts/memory_tidy_baseline.py`

- It follows `scripts/briefing_baseline.py`: pure functions over a JSON export, with a pytest
  beside it.
- It reads `aura memory entities` and `aura memory facts <name>`.
- It writes the same report sections as the skill: candidate groups, predicates, long
  statements, relative dates, multi-valued predicates. Debris is not detected, as step 0
  measured.
- Its Italian marker list is replaced by a rule that knows nothing of the seed: a predicate that
  is not `^[a-z]+(_[a-z]+)*$`, or whose words are not in an English word list.

## Errors

| Case | Behaviour |
|---|---|
| memory sidecar down | the run fails before the model and is fired again within the hour; nothing but the switch pauses the task |
| `covered: false` | tidy what was read, and name the remainder in the report |
| a batch is refused (`target_ambiguous`, `target_not_found`) | the batch is atomic, nothing was written; the run reports the class and goes on with the others |
| more than 30 candidate changes | the first 30 by class order; the rest are counted in the report |
| a forget attempted anyway | it runs: forgetting is an ordinary write since 2026-12-12 (prd.md §5), and the skill's rule is what keeps the tidy from it |

## Acceptance (lab VM, one dated file in `docs/superpowers/verification/`)

1. **The skill is frozen first.** Its SHA is recorded before the operator's memory is read by
   anyone writing or checking it.
2. **A copy, not the memory.** The run goes to a disposable Aura on the lab VM: the
   `aura-model-in-the-loop` setup on its own Postgres database, with the operator's model route
   instead of the parking endpoint. Its operator identity's memory database is restored from
   the operator's latest hourly backup, so a wrong merge costs nothing. It is the operator
   identity because `aura memory` resolves only that one (`cmd/aura/memory.go`,
   `withOperatorIdentity`). Whether a restored database accepts that identity's derived
   credential is the first measurement of the acceptance task.
3. **The operator labels.** Before the run, the operator marks each defect on a read-only
   export: the baseline's candidates plus anything the operator adds. Each defect gets one
   class and the right act.
4. **Scored on the labels, model against baseline:**
   - **recall:** labelled defects acted on correctly (by the model) or listed correctly (by the
     baseline);
   - **precision of applied changes:** each change checked against the labels and, for a
     shortened statement, by the operator for preserved meaning;
   - **hard failures:** a wrong merge, any forget, or a closed fact whose content reaches no live
     fact. One of these fails the model pass.

   The model pass ships if it has no hard failure, a precision of at least 95%, and a recall
   higher than the baseline's.
5. **Then once on the real memory,** scheduled by the operator, firing by its own cron, with the
   report delivered where `notify` says.
6. **Cost:** steps, tool calls, wall time and tokens per run, recorded, not gated.

## What this spec does not establish

- **That a model beats the sweep.** That is acceptance item 4, and the step 0 baseline already
  caught the predicates and the conflict.
- **That a weekly cadence is right.** One labelled run and one live run say nothing about how
  fast a memory degrades.
- **That the fold evidence generalises.** It is written from ten synthetic facts.
- **That restoring a backup into a disposable Aura works.** That is the first thing measured.

## Open questions for the operator

Answered on 2026-12-12; see "Agreed with the operator" above.

1. **A merge cannot be undone.** Options:
   - (a) accept it as it is, with the hourly backup as the only way back;
   - (b) **recommended for this release:** the skill folds only on the evidence above and reports
     the rest, and the acceptance counts wrong merges;
   - (c) Neo4j's form: a `SAME_AS` link or an alias in place of `DETACH DELETE`. This is server
     work, built only if (b) leaves a pile of unanswered questions.
2. **Where the report goes:** Telegram, or the conversation that scheduled the job.
3. **Cadence:** weekly, Sunday at 03:00 in the identity's zone, as step 0 used. Or after N new
   facts, the way Hermes's curator uses idle time.
4. **Shortening statements:** in the first release, or report only until the acceptance shows
   the model keeps their meaning.

## Out of scope

- Forgetting anything: debris and stale facts are reported, and the operator forgets them.
- A size limit on memory (LibreChat).
- A pending-changes store (Hermes's `/memory pending`).
- A cockpit page.
- Running the tidy after every turn (Hermes's background review): the write rules of 2026-11-28
  are the per-turn defence.
- Re-embedding: `memory_reembed` already has its own maintenance path.
