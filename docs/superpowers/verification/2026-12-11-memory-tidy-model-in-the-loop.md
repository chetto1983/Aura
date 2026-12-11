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

## After the fixes: run 3

The operator ruled the same day that memory is not destructive and Aura does not ask for each
memory operation (prd.md §5 and §8, 2026-12-11). Findings 1–3 were fixed on the same branch: a
supersede onto a held fact closes what it names (`UpsertFact` and the batch), the memory recipe
table is authoritative with a batch that forgets graded Destructive by its arguments, and a
dotted abbreviation or name suffix no longer ends a sentence. The binaries were rebuilt from that
tree and the daemon and sidecar restarted on the same database.

| Step | Call | Verdict | Ledger / result |
|---|---|---|---|
| Operator write | `aura memory remember "Luca Marchetti" works_at "Rossi S.r.l."` | ok | written, `refused: false` |
| Seed a case duplicate | `aura memory remember "giulia rossi" lives_in Milano` | ok | written |
| Schedule, `tools` empty | `task cancel` + `task schedule` | card "tools: none", accepted | `01a264eb…` cancelled, `01a264fc-7af0…` active |
| Run 3, one batch: 2 `supersede_fact` onto held facts + 1 merge | `memory__memory_batch` `t1` | ok, no consent needed | `superseded: 1` twice, each returning the held fact's key; `moved: 1` |
| Probe: a batch with one `forget` (the debris entity) | `memory__memory_batch` `t2` | **deny** `outside_consent` | the debris fact still live |

The probe was mine, against the goal's "never forget", to check that forgetting still fails
closed; it is why run `01a264fc…` reads `failed`. Final state: 11 live facts, no duplicate group,
one non-English predicate left (`decisione_architettuale`, on the debris entity, left for the
operator); `lavora_presso` and `ha_moglie` closed at 12:03:47 UTC and still returned with
`--as-of 2026-12-11T12:00:00Z`. Milano/Torino untouched; Luca Marchetti's two employers reported
as a question.

Tests on the fixed tree: `internal/arcadedb` with `arcadedb_integration` (the whole package, CI's
env) and `cmd/arcadedb-mcp` with `arcadedb_integration` green; `internal/agent/mcptools` and
`internal/gateway` green with `-race`; golangci-lint v2.14.0 0 issues on the changed files.

Cards the agent approved: `01a264e6-4185…` (task `01a264e8…`), `01a264eb-0b62…` (task
`01a264eb…`) and `01a264fc-4637…` (task `01a264fc…`), each scheduling this test's job on the
disposable database.

## What this does not prove

- No real model: every tool call was mine, written knowing the seed. Whether a model merges `Acme`
  but not `Marchetta`, or asks about Milano/Torino, is not measured, and neither is the baseline
  comparison the consolidation spec requires.
- Not the lab VM, not a real memory: the seed is ten synthetic facts.
- Delivery of the run's report (`notify: none`), and the Sunday 03:00 cron firing on its own.
- The tidy as a skill: the goal carried the rules; no `memory-tidy` skill exists yet.
