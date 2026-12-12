# Memory tidy, Task 3: one run on the operator's real memory: 2026-12-12

**Question:** does the operator's own model tidy a real memory better than the rules, without
losing or inventing anything?

**Answer:** it did on the defects planted for this run, and it damaged nothing. It also rewrote
13 real facts that no label covered. The operator kept all 13.

## What changed from the plan

The operator replaced two parts of the plan on the day:

- **The real memory, not a restored copy.** The run went to the operator's Aura on the lab VM,
  with its configuration untouched.
- **Planted defects, not labels on real ones.** The operator said every real fact was right. So I
  planted invented facts, ran the tidy, and deleted them at the end, as the operator asked.

The last hourly backup before the run covered every real fact.

## Stack

- Lab VM, Aura at revision `ba4c8fdc8`, on the operator's model route, `claude-sonnet-5-5`.
- Skill `03f97e32…`, baseline `be8e53f2…`, scorer `c4c0108d…`: the SHAs frozen in Task 2.

## Method

| Step | What | Result |
|---|---|---|
| Before | export of the real memory | `covered: true`, 37 entities, 38 live facts |
| Seed | 15 invented facts on 18 new names, run id `misura-tidy-20261212`, linked to no real entity | export and baseline taken again |
| Labels | 11, in all 7 classes, hashed before the run (`7fdc0c55…`) | one is a question, one is debris |
| Schedule | cockpit turn | task `01a26a73-8888…`: weekly, `stdout`, `keep_results: true` |
| Card | token `01a26a73-350e…`, raised by this run and accepted by me | lists no destructive tool |
| Run | `aura task run_now`, run `01a26a74-1ce1…` | `completed`, 20 calls, all ok |
| After | export, score, then cleanup | below |

## Measured

| | Model | Rules |
|---|---|---|
| Recall on the 11 labels | 11/11 | 9/11 |

The rules missed one longer form, and they have no debris check.

- **Hard failures:** 0. No wrong merge, no lost content, and no forget attempted.
- **Changes applied:** 21. Labels cover 8. The other 13 are on real facts:
  - all 13 turned an Italian predicate into an English one, as the skill asks;
  - 4 of them also had their statement rewritten shorter;
  - no real entity was merged.
- **Precision:** 0.381 before any ruling, 1.0 after the operator's: "teniamoli così".
- **Report:** 2,788 characters. The skill's limit is 2,000.
- **Cost:** 1 min 43 s and 20 calls. The scheduling turn used 37,998 prompt tokens ($0.038). The
  scheduled run left no row in `aura.cache_metrics`, so its own tokens are not known.

## Cleanup

- The seed was removed with `aura memory forget --entity … --apply`. The memory is back to the
  same 37 entities and 38 live facts, and no planted fact is readable, `--as-of` included.
- The weekly task is cancelled. The test conversation is deleted.
- Exports, labels, rulings and the list of changed facts are on the VM, in
  `~/memory-tidy-acceptance` (mode 700), and not in this repository.

## Decision

The operator was offered a second trial, with defects of their own, or the weekly schedule, and
took neither (2026-12-12). Later that day they asked for the weekly tidy as a switch in
Pianificazione, off by default: `specs/2026-12-12-memory-tidy-system-job-design.md`.

## What this does not prove

- **It is not out of sample.** I wrote the skill, the baseline, the labels and the seed. Only the
  model was new to them. The scorer says `ships: true` with the ruling, and that does **not**
  settle BASELINE OR DROP.
- **The precision is an acceptance, not a check.** The operator kept the 13 changes as a group,
  after being shown the list. Nobody ruled on them one by one.
- **The gap is small.** Two labels out of 11, on one run.
- **Nothing on real duplicates.** The real memory had none, so every merge was on planted names.
- **Not the weekly fire.** The run was started by hand, not by its Sunday cron.
