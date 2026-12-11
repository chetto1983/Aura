# A scheduled memory tidy, driven live: 2026-12-11

**Question:** can Aura's existing tools carry a periodic memory consolidation of the kind
`grandamenium/dream-skill` (`2286341`) does on file memory, headless, without deleting? The
consolidation spec rejected "OpenClaw's nightly dreaming" for want of a baseline
(`specs/2026-10-09-consolidation-best-of-design.md`, Not taken); this is step 0, the measurement,
before any spec.

## Tree and stack

- Branch `claude/hopeful-rubin-pkr3zi` at `549d563`. A cloud container, not the lab VM: `aura serve`
  and `arcadedb-mcp` natively against `aura-postgres`, `aura-arcadedb` and `aura-llama-embed` from
  `compose.yaml` + `.github/compose.ci-cache.yaml`, on the disposable database `aura_e2e`
  (146 migrations), profile `single_user_hardened`. Garage and the sandbox image were absent (the
  mirror answered 429 for `aura-sandbox:latest`); neither is on this path.

## Method

The `aura-model-in-the-loop` skill: the LLM is `hand_llm.py`, answered by hand. The run's writes
were made by me playing the model, so **nothing here measures a model's judgement**.

1. **Seed** (`aura memory remember … --run seed-dream-20261211`, operator writes): the defect classes
   of the 2026-11-28 memory (`specs/2026-11-28-memory-write-rules-design.md`): a case duplicate
   (`marco rossi`), short-form duplicates (`Acme`, `Giulia`), Italian predicates (`lavora_presso`,
   `ha_moglie`, `decisione_architettuale`), two live `lives_in` (Milano, Torino), a near-name trap
   (`Luca Marchetti` / `Luca Marchetta`), a 402-character statement and a session-debris entity
   (`debug di Aura dall'interno`). 15 entities, 10 live facts, 7 predicates.
2. **Baseline, no model:** casefold/ASCII name equality, an Italian-marker list on predicates, >1
   live object per subject+predicate, statements over two sentences or 300 characters.
3. **A scheduled `agent_job`**, created from a cockpit turn and its consent card, run with
   `aura task run_now`, twice.

## Measured

Baseline on the seed: 1 of 3 duplicate groups (`marco rossi` only; `Acme`, `Giulia` missed), 3 of 3
Italian predicates (the marker list was written knowing the seed, so this is an upper bound), the
`lives_in` conflict, the long statement; the debris entity missed. It proposes no correction.

| Step | Call | Verdict | Ledger / result |
|---|---|---|---|
| Schedule, goal over 1,000 chars | `task schedule agent_job` | refused before the card | "goal is longer than its approval card shows (1000 characters)" |
| Schedule, goal 625 chars, `tools` empty | `task schedule` | card "tools: none", accepted | task `01a264e8…` active |
| Card accept without an option | `POST /api/approvals/<token>/resolve {"action":"accept"}` | 400 | "accept one of the card's options" (skill text corrected) |
| Run 1, one batch: 3 supersedes, 1 upsert, 3 merges | `memory__memory_batch` | **deny** `outside_consent` | `b1` error |
| Run 1, same corrections one by one | `memory__memory_upsert_fact` + `supersedes_fact_key` | ok | long statement: `superseded: 1`; `lavora_presso`→`works_at`, `ha_moglie`→`has_wife`: **`superseded: 0`, `refused: false`** |
| Run 1, merges | `memory__memory_merge_entities` ×3 | **deny** `outside_consent` | run `01a264e8-a171…` `failed`, last_error lists the four refusals |
| Reschedule with `tools: [memory__memory_merge_entities]` | `task cancel` + `task schedule` | card "tools: - memory__memory_merge_entities", accepted | old task `cancelled`, `01a264eb…` active |
| Run 2, merges | `memory__memory_merge_entities` ×3 | ok | `moved: 1` each; run `completed` |
| Run 2, predicates again, keys re-read after the merge | `memory__memory_upsert_fact` + `supersedes_fact_key` | ok | again **`superseded: 0`**; both Italian facts still live |

Final state: 13 entities, 11 live facts, no duplicate group left; `lavora_presso`, `ha_moglie`,
`decisione_architettuale` still live; Milano/Torino untouched; Marchetti/Marchetta not merged; the
402-character statement retrievable with `--as-of 2026-12-11T11:40:00Z`, `valid_to` set. Nothing
was forgotten.

## Findings

1. **A supersede onto a fact that already exists is dropped silently.** `UpsertFact`
   (`internal/arcadedb/memory.go`) returns from the attach branch before it reads `Supersedes`, so
   `supersedes_fact_key` naming another fact answers `superseded: 0, refused: false` and closes
   nothing. A duplicate under a second predicate therefore cannot be retired without `forget`.
   Reproduced twice. `memory_batch`'s `supersede_fact` was not reached (denied), so its behaviour
   is not measured.
2. **`memory_batch` and `memory_merge_entities` are Destructive in practice.** `bridge_risk.go`
   tables them as `mcpActionMutate`, but both carry `DestructiveHint: true` from the server and
   `classifyToolRisk` lets an explicit destructive hint win. Headless, they run only if declared on
   the card. A batch with no `forget` is graded as one with `forget`.
3. **`looksLikeProse` refuses Italian company names.** An object ending in `.` is prose, so
   `ACME S.p.A.` (and any `S.r.l.`, `Inc.`) cannot be written as an object; the seed used
   `ACME SpA`.
4. **The goal cap is 1,000 characters.** The tidy rules do not fit in a goal; they belong in a skill
   the goal names, as the briefing does.

Cards the agent approved: `01a264e6-4185…` (task `01a264e8…`) and `01a264eb-0b62…` (task
`01a264eb…`), both scheduling this test's job on the disposable database.

## What this does not prove

- No real model: every tool call was mine, written knowing the seed. Whether a model merges `Acme`
  but not `Marchetta`, or asks about Milano/Torino, is not measured, and neither is the baseline
  comparison the consolidation spec requires.
- Not the lab VM, not a real memory: the seed is ten synthetic facts.
- `memory_batch` atomicity and its `supersede_fact` path, delivery of the run's report (`notify:
  none`), and the Sunday 03:00 cron firing on its own.
