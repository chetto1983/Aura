# ingest-pool, Task 4: acceptance with 40 people (2026-12-26)

Plan: `docs/superpowers/plans/2026-12-26-ingest-pool.md`, Task 4, the plan's last, deleted at its close (`git show 151087ad7:docs/superpowers/plans/2026-12-26-ingest-pool.md`).

**What changed in this task.** The first acceptance run found a defect in the pool's order. After
a cold start, every identity's full pass falls due in the same minute, one interval later. The
41 passes then held all four workers, and notes written in that minute took up to 41 s to list.
`internal/ingestsupervisor/pool.go` now does three things:
- **Order.** Identities with something waiting go first: a change row past what was covered, a
  notification, a failure to retry, a new spec, or no full pass yet. A full pass due only for its
  interval ("scheduled") goes last.
- **Scheduled passes leave a worker free.** They hold at most `max(1, workers − 1)` workers.
- **Waiting rows come first.** When an identity's interval is over and change rows are waiting,
  it first gets a changes run over those rows, then its full pass. An identity written to without
  pause still gets its full pass once two intervals have gone by.

The whole-branch review that followed added three fixes:
- **The audit.** It counts an object as missing only if it was in the bucket before and after the
  pass, and as orphaned only if it was in neither. An upload that lands during a full pass no
  longer reads MISSING and keeps the change rows from being pruned.
- **A change position below the covered one** asks for a full pass. That happens after a
  database restored from an older backup, or after every row was pruned.
- **A wake held back by the scheduled cap** is consumed, so its identity is not read again on
  every tick.

One test changed meaning and is renamed. `TestPoolRunsAFullPassWhenItsIntervalIsOverEvenWithChangesWaiting`
became `TestPoolAppliesWaitingChangesBeforeTheFullPassItsIntervalCalledFor`, and
`TestPoolRunsAFullPassAWholeIntervalLateEvenWithChangesWaiting` pins the two-interval bound.

## Tree and stack

- **Tree.** The Task 4 commit.
- **Image.** `aura-ingest:pool-task4`, the shipped image with this supervisor and `services/ingest`.
- **The stack.** The single-host stack of the Task 2 and Task 3 files, in a cloud container with
  4 cores and 16 GB:
  - `compose.yaml` with the CPU overlay;
  - EmbeddingGemma on CPU, one slot and four threads;
  - the real ArcadeDB, Garage and Postgres.
- **Identities.** 41: the operator and `persona01`–`persona40`.
- **The model.** A scripted endpoint on the host
  (`scratchpad/e2e/e2e_llm.py`). It answers `SCRIVI <slug> <token>` with a `write_file` of a note
  and `CERCA <token>` with a `documents` search, after 0.5 s. No real model ran.
- **The load.** `scratchpad/e2e/e2e_accept.py`:
  - 40 people chat at once; every fourth turn of each person writes a note, starting at a random
    turn;
  - between turns a person thinks for a random time around THINK;
  - the harness times a note from its change row to its listing in `/api/documents`, then asks
    the agent to find it;
  - a turn that Aura refuses with 503 "too many live runs" is counted and retried after a pause.
    That cap is Aura's (`AURA_AGUI_RUN_MAX_LIVE`, 16), not the ingest's.

## Results

| Run | Load | Full passes in the window | Change row → listed | Found by the agent | Ingest RSS peak | Runs at once |
|---|---|---|---|---|---|---|
| acc40c, before the fix | 40 people, 0.29 notes/s, THINK 20 s | the 41 of a cold start, due together at 30 min | p50 5.26 s, p95 19.74 s, max 41 s | 139/139 | 829 MiB | 4 |
| acc40f | 40 people, 0.21 notes/s, THINK 45 s, 10 min | none (default interval, 1800 s) | p50 4.31 s, **p95 7.86 s**, max 10.80 s | 125/125 | 814 MiB | 4 |
| acc40e | 40 people, 0.39 notes/s, THINK 20 s, 8 min | none | p50 6.23 s, p95 11.90 s, max 22.12 s | 187/187 | 814 MiB | 4 |
| acc40g | 40 people, 0.20 notes/s, THINK 45 s, 10 min | two waves of 41 (interval 300 s, six times the default) | p50 6.61 s, p95 16.93 s, max 50.95 s | 117/117 | 813 MiB | 4 |
| acc40h, one scheduled pass at a time (not kept) | as acc40g | as acc40g | p50 6.97 s, p95 24.31 s, max 28.16 s | 116/116 | 812 MiB | 4 |

**CPU.** In acc40f, 3.21 of the 4 cores were busy: the embedder used 1.79, ArcadeDB 0.71, Aura
0.31, the ingest 0.29 and Postgres 0.11. In acc40e it was 3.42, with the embedder at 2.22. Above
about 0.2 notes/s the host has no CPU left. As the operator ruled on 2026-12-26, embedding cost is
a matter of hardware, so it does not make the pipeline defective.

**The waves.** A scheduled full pass of an unchanged bucket takes 2–3 s and sends nothing to the
embedder. A one-note changes run that overlaps one takes 10–28 s under the chat load, against
about 4 s without one.
- **Measured without the chat load,** with 4 people writing at once: 8.5–14.8 s with full passes
  running back to back, against 4.6–8.9 s without.
- **The number of passes at once is not the cause.** One scheduled pass at a time (acc40h) kept a
  wave going three times as long and gave a worse p95 than three at a time (acc40g). The code keeps
  `workers − 1`.
- **Not traced.** What a full pass contends for, whether ArcadeDB, Garage or the CPU of the
  process start.
- **How often.** At the default interval, a wave of 41 identities lasts about 35 s every 30
  minutes. The stress runs had one every 5 minutes.

| Gate of the plan | Result |
|---|---|
| Ingestion memory under 1 GiB | **Met.** 829 MiB at peak before the fix, 814 MiB after it, with 4 runs at once |
| A document searchable within 10 s at p95 | **Met** at 0.21 notes/s outside a full-pass wave (7.86 s). **Not met** at 0.39 notes/s (11.90 s, with CPU saturated), nor inside a wave at the stress interval (16.93 s) |
| The audit finds nothing missing | **Met.** The last full pass of all 41 identities read 0 missing and 0 errors. Before it, persona02's two broken test PDFs, which Task 2 had written, were deleted with `DELETE /api/assets/{id}` as persona02 |
| No run left behind after a restart | **Met.** `aura-ingest` was stopped with 3 runs going, during a burst of 12 notes. It stopped in 0.3 s with exit 0 and was started again. Within 20 s, all 12 notes were listed and found, every identity's `position.json` covered its last row in `aura.object_changes` (0 behind), and no `ingest.app` process was left |
| A restart with every position saved | 0 runs at start, as in Task 3 |

## What this does not prove

- **The lab VM.** This session cannot reach it, so the four tasks' E2E there is still owed.
- **100 identities.** Only 41 ran here. The 100-person acceptance is the fourth plan of the
  spec.
- **Embeddings on a GPU or a cloud route.** Every number here is EmbeddingGemma on 4 CPU cores.
  A GPU run with Modal was tried and could not connect: its client needs gRPC, which this
  session's proxy does not carry.
- **A real model.** The model was a scripted endpoint. The agent's tools, the gateway, the
  documents search and the ingest were real.
- **The p95 over a whole hour at the default interval.** At one 35 s wave every 30 minutes,
  about 2% of the notes would fall in a wave, so the p95 should stay at the value outside waves.
  That is arithmetic, not a measurement.
- **A cold start, or a downtime longer than two intervals.** Every full pass is then urgent and
  may hold every worker, as before this change, for about 20 s with 41 identities.
- **Reproducibility from the tree.** The load harness and the scripted model are in the
  session's scratchpad (`e2e_accept.py`, `e2e_llm.py`), not in the repository.
- **Aura's own limit.** The 503s, 0 to 50 per run in the table, come from the 16 live runs Aura allows at
  once. They belong to the host-sized-limits plan.
