# A shorter CI cycle on master (design, 2026-12-05)

**Operator's request (2026-12-05):** "Ok, poi fai lo spec del punto 3". It is point 3 of the same
day's review: shorten the CI cycle.

## The review's premises, corrected by measurement

The review said the CI ran "about 2 hours" and proposed "incremental mutation, only on the files a
push touches". It was written before this measurement, and both premises were wrong.
- **The run takes 75 minutes, not 2 hours.** CI run 47515277472 (`610a264`) ran 11:35:50 to
  12:51:10. Over 2026-11-21 to 2026-12-05, the 34 green master runs averaged 69 minutes.
- **Mutation is already incremental.**
  - **Go.** `scripts/go_mutation_cache.py` reuses a scope's measurement when the sha256 of its
    inputs matches. The inputs are the mutated file, the scope's test closure, its modules and
    the toolchain. Each group saves its entries even on a cancelled run (`if: always()`).
  - **Stryker.** It reuses its incremental report: 2 minutes on `610a264`.

## The gap, measured

**1. One job sets the run's length.** Each job's duration on `610a264`:

| Job | Minutes |
|---|---|
| Go mutation (turn-reading) | 70 |
| Go mutation (media) | 32 |
| Web E2E | 31 |
| Go mutation (elicitation-boundaries) | 28 |
| MUSR E2E, Integration tests (`db_integration`) | 16 |
| Every other job | 13 or less |

Inside turn-reading, `610a264` touched `internal/agent/tools` and `internal/documents`. Those sit
in the test closure of 7 of its 8 scopes, so the cache rightly re-measured all 7:

| Scope | Package | Seconds |
|---|---|---|
| `turn_reading` | `internal/agent` | 1202.5 |
| `parked_turn_run` | `internal/runner` | 1130.0 |
| `parked_turn_open` | `internal/runner` | 702.7 |
| `task_message` | `internal/agent/tools` | 573.3 |
| `shell_review` | `internal/agent/tools` | 395.0 |
| `message_fire` | `internal/cron/handlers` | 200.3 |
| `call_review` | `internal/agent/tools` | 15.4 |
| `lapsed_approval` | `internal/cron` | reused (73 measured on 2026-11-26) |

The group runs its scopes one after another, 4219 s in all. The job's own comment already says
why: "one scope cannot be split", so no runner goes under `turn_reading`. The group, however, can
be split.

**2. Most master runs never finish.** Each push cancels the run in progress
(`cancel-in-progress: true` on `ci-${{ github.workflow }}-${{ github.ref }}`).

| Outcome, master pushes 2026-11-21 to 2026-12-05 | Runs |
|---|---|
| Success | 34 |
| Failure | 19 |
| Cancelled | 98 |

- 42 of the 98 were cancelled after 30 minutes or more. Together, the cancelled runs had run
  2460 minutes of wall clock.
- The harm is not runner minutes: the repository is public, so its hosted runners cost nothing.
  The harm is that a commit whose run is cancelled never gets a verdict.
- A red run then names a range of commits, not one, and a fix pushed on top of a red run cancels
  the run that would have shown the next commit's own state.

**3. The reds are real, not flakes.** These are the failed jobs of the 19 red runs:

| Failed job | Runs |
|---|---|
| Critical mutation gate | 10 |
| Test ledger | 8 |
| Web E2E | 5 |
| Coverage, Integration | 2 each |
| Seven other jobs | 1 each |

So a faster cycle shortens the wait for real findings; it does not hide noise.

## Threat before defence

- **What the change protects.** The time from a push on master to its verdict. Every master push
  should get a verdict, or share one with the commits that collapsed into its run.
- **From what.**
  - A run as long as its slowest group.
  - Cancellations that throw away 30 to 70 minutes of a run.
- **What already contains it.** Nothing:
  - the Go cache keeps a cancelled group's finished scopes, but not the run's verdict;
  - the pre-push hook runs only the local gates.

## Decisions

1. **A push to master is never cancelled.**
   - **The change.** `ci.yml` and `skills.yml` set
     `cancel-in-progress: ${{ github.event_name == 'pull_request' }}`.
   - **How GitHub then behaves.** It keeps one run in progress and at most one pending per group,
     and a newer push replaces the pending one. Every run that starts finishes, and the commits
     that land meanwhile collapse into one run of the newest.
     (docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency)
   - **Not `queue: max`.** Since May 2026 that option keeps up to 100 pending runs, one per commit
     (github.blog/changelog/2026-05-07-github-actions-concurrency-groups-now-allow-larger-queues).
     On a busy day that builds a backlog, so the default of one pending is kept.
   - **Pull requests.** A PR keeps cancelling its stale runs: Dependabot rebases them.
   - **The price.** A fix pushed after a red commit waits for the run in progress to end. With
     decision 2 that run takes about 35 minutes, not 75.
2. **The turn-reading group splits by package, into three runners.** The total of each new group
   is taken from `610a264`'s measurements:

   | New group | Scopes | Seconds |
   |---|---|---|
   | `turn-reading` | `turn_reading`, `message_fire`, `lapsed_approval` | about 1475 |
   | `parked-turn` | `parked_turn_run`, `parked_turn_open` | 1833 |
   | `tool-review` | `task_message`, `call_review`, `shell_review` | 984 |

   - **Why by package.** Scopes of one package share its compiled test dependencies, as
     `media_clamp` and `media_watcher` do already.
   - **The effect.** The slowest Go group drops from 70 minutes to about 31 plus setup. The run is
     then bounded by media (32), Web E2E (31) and `parked-turn` (about 31): about 35 to 38
     minutes.
   - **Timeouts.** Each new group's timeout follows the job's 2.7 rule on its cold total.
   - **What stays.** The gate, the cache key shape and `fail-fast: false` stay as they are.
     `mutation_workflow_test.py` already reads the groups from the matrix.
3. **Nothing else changes in this plan.** If decisions 1 and 2 leave a group above 35 minutes,
   the next candidate is test selection for the turn-reading scopes
   (`scripts/go_mutation_test_selection.json`). It cut `pim_secret_fingerprint` from 28.2 s a
   mutant to 6.1 s, but each scope's list must first be derived and its kill set checked, so it
   waits for a measurement that asks for it.

## LibreChat / Hermes

Both were read at `danny-avila/LibreChat@7b580c4` and `NousResearch/hermes-agent@6d31e5c5`, with
`grep -rn cancel-in-progress .github/workflows`.
- **LibreChat.** `.github/workflows/playwright-mock.yml:50-58` sets
  `cancel-in-progress: ${{ github.event_name != 'push' }}`. Its reason: "a cancelling group would
  rarely finish on a busy day … the dev tip always gets a run", and "a red run therefore names a
  range of merges". Its PR workflows (`merge-gate.yml`, `static-checks.yml`) cancel.
- **Hermes.** `.github/workflows/ci.yaml:49-61` cancels only pull requests and dispatches on a
  branch other than `main`: "A push to main … [is] never cancelled". `tests.yml` and `lint.yml`
  never cancel a push.
- **What Aura takes.** Decision 1 is the rule both follow. Neither runs mutation testing in CI, so
  decision 2 has no precedent there.

## Ecosystem search

- **Mutation tools.** Query: "Go mutation testing incremental only changed lines diff CI gremlins
  go-mutesting".
- **Concurrency.** Query: "GitHub Actions concurrency cancel-in-progress false at most one running
  and one pending". GitHub's concurrency page and the 2026-05-07 changelog are the sources of
  decision 1.

| Tool | What it offers | Taken? |
|---|---|---|
| `jonbaldie/go-mutesting/v2` | `--git-diff-lines`: mutates only the lines a diff changed | no |
| `go-gremlins/gremlins` | an internal `diff` package, no documented flag | no |
| `aclfe/gorgon`, `fchimpan/mutest` | a `-diff` mode | no |
| `sivchari/gomu` | file-level incremental analysis | no |

- **Why the line-diff tools are left.** They measure a different thing. Aura's gate (prd.md §18)
  is a per-file floor of 70% killed over the whole boundary file. A diff score says nothing about
  a boundary whose dependency changed, which is exactly what re-measured `turn_reading` on
  `610a264`. Adopting one would mean amending §18 on a measurement nobody has made.
- **Why file-level incremental is left.** Aura's cache already reuses per file, and more
  precisely: it hashes the test closure, not just the file.

## Acceptance

- `mutation_workflow_test.py` and `critical_mutation_gate_test.py` pass with the new groups.
- **Concurrency.** Two master pushes inside one run: the first run is not cancelled, and the
  second runs after it. This is read on GitHub's run list.
- **Length.** On the first push that re-measures the turn-reading scopes, the slowest Go group
  takes 40 minutes or less, and the CI run 45 or less.
- **Gate.** The critical mutation gate gets all 37 boundaries, as before.

## What this does not prove

- **The times are one run's.** Runner variance is unmeasured, and the plan's first run checks
  them.
- **Runner concurrency is unmeasured.** Two more jobs per run add queue pressure. If jobs queue
  behind the account's concurrent-job limit, the 35-minute bound will not hold.
- **No forecast of the collapse.** How often master pushes will collapse into one run depends on
  how often the operator pushes.

## Out of scope

- Moving the mutation into a workflow of its own: decision 1 already stops the cancellations it
  would avoid.
- Running mutants in parallel inside a scope. The Stryker job measured that oversubscription turns
  mutants into timeouts, which count as kills.
- Shortening Web E2E or the media group. At about 31 minutes each, they are the run's new floor.
