# Ingestion as a pool of one-shot runs — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:**
- The ingestion's memory follows the number of runs at once, not the number of registered people.
- A document Aura writes is searchable within 10 s at p95.

**Architecture:**
- `aura-ingest-supervisor` stops keeping one resident `python -m ingest.app` per identity.
- It runs the program's catch-up mode, `AURA_INGEST_LIVE=false`, at most K at a time, for the
  identities that have work. An identity has work when:
  - it has change rows past the position its last good run covered;
  - its full pass is due;
  - its route changed;
  - or it has not run since the supervisor started.
- `aura.object_changes` is the queue. It is written and notified in the same transaction as each
  bucket write (`internal/objectstore/changes_pg.go`).
- The supervisor listens on `aura_object_changes` and also polls each identity's highest `seq`.
- One run per identity at a time.
- Task 2 makes a run triggered by rows apply only those rows. CocoIndex 1.4.0 supports a run that
  skips the scan: `read_committed_state`, and the skip-scan mode of `oci_object_storage`.
  Measured 2026-12-26 in a prototype outside the repository:
  - a put dispatched with `subscriber.update`, then `mark_ready`, with no `update_all`, ran in
    0.32 s, and the audit gave 10 of 10;
  - the delete ran in 0.15 s, and the audit gave 9 of 9;
  - the 9 documents the run did not mention stayed indexed.

**Tech Stack:** Go (`internal/ingestsupervisor`, `internal/objectstore`, `cmd/aura-ingest-supervisor`), pgx v5; Python 3.15 with CocoIndex 1.4.0 (`services/ingest`).

**Spec:** `docs/superpowers/specs/2026-12-26-hundred-people-design.md`, decisions 2 and 3. Measurements: `docs/superpowers/verification/2026-12-26-ingestion-pool-and-queues.md`.

## Global Constraints

- **Isolation does not change.**
  - Each run is one child process holding one identity's own bucket credentials and state
    (`ProcessSpec`), as today.
  - No run reads another identity's rows: every query sets `app.current_identity`.
- **Nothing is lost.**
  - The position moves only after a run completes: exit 0, or exit 3 when some objects failed
    to index, which the next full pass retries (2026-12-26, the Task 2 review).
  - A change committed during a run is applied by the next run.
  - After a supervisor restart, every identity runs once, until Task 2 saves the position. From
    then on, only identities whose rows moved run (2026-12-26: 0 runs out of 17).
- **No new table and no Redis.** The position is memory in Task 1 and a file in the identity's
  state directory in Task 2, owned by the supervisor.
- **Files stay under 600 lines.** `supervisor.go` (293 lines) is split by concern on touch: specs
  and identities, the pool.
- **Tests.**
  - Go: `go test -race -count=1 -run '<names>' ./internal/ingestsupervisor/ ./internal/objectstore/`.
  - Python: the touched test files, in a throwaway container of the ingest image, as
    `scripts/ingest_suite.sh` runs them.
  - A changed test is named in the commit body with its reason.
- **E2E of each task.**
  - On the appliance stack in this session's container (`/home/user/aura-stack`, 17 identities),
    with the image rebuilt from the task's commit, the agent driven through the cockpit, and the
    stand-in model.
  - The lab VM cannot be reached from this session, so its run is owed and listed in the
    verification file.
  - Results go in `docs/superpowers/verification/2026-12-26-ingest-pool.md`.
- **Stop after each task's E2E** and evaluate it with the operator before the next task
  (CLAUDE.md, 2026-12-01).
- **Push** once, after the last task and the final review.
- **Models:** opus for Tasks 1 and 2 (concurrency), their reviews and the final review; sonnet
  otherwise.
- **Commits:** one per task, by pathspec, without AI attribution.

## Review Focus

1. **Two runs for one identity at once**, from a notification and a tick at the same moment, or
   from a route change during a run. Task 1.
2. **A change committed while its identity's run is listing the bucket:** the next run must
   apply it. A position read after the launch would skip it. Tasks 1 and 2.
3. **A run that fails or is killed:**
   - the position does not move;
   - the identity is retried after a backoff, not in a loop;
   - one failing identity does not hold the others.
   Tasks 1 and 2.
4. **Shutdown with K runs going:** every child is stopped and nothing is left in the state
   directory half written. Task 1.
5. **A changes run whose rows include a key that keeps failing:** it does not spin. The next full
   pass retries it, as the live mode's `_MAX_TRIES` did. Task 2.

## Decisions taken while writing this plan

- **K defaults to 4 in Task 1.** `AURA_INGEST_WORKERS` sets it, and Task 3 derives the default
  from the host. 4 at a time ran 17 identities in 6.0 s and 567 MiB (measured 2026-12-26).
- **The full pass keeps its knob,** `AURA_INGEST_FULL_PASS_SEC` (default 1800, at least 60), now
  read by the supervisor.
- **A failed run is retried after 4 ticks** (60 s at the default tick). A route that cannot be
  read starts nothing new, as today.
- **The listener is a hint and the tick is the truth.** A lost notification or a broken listen
  connection costs at most one tick. The listener reconnects with a 5 s backoff.
- **The catch-up mode now prunes change rows older than 7 days after a pass with nothing
  missing.** Until now only the live mode pruned them (`_after_full_pass`).
- **Live mode stays until Task 3,** where it is deleted with everything that reads it:
  - `ChangeFeed`'s loop and the listener in `changes.py`;
  - `AURA_INGEST_LIVE`;
  - `scripts/ingest_reconcile_e2e.sh`'s live flags.
  The supervisor stops using it in Task 1.

## File structure

| File | Task | What |
|---|---|---|
| `internal/objectstore/changes_pg.go` | 1 | `MaxSeq` and `Listen` beside `Record` |
| `internal/ingestsupervisor/supervisor.go` | 1 | the desired specs, as today, without resident children |
| `internal/ingestsupervisor/pool.go` | 1 | new: who has work, K at a time, the result of each run |
| `internal/ingestsupervisor/process.go` | 1 | unchanged: the launcher and its `Process` |
| `cmd/aura-ingest-supervisor/main.go` | 1 | wires the change source, K and the full pass |
| `services/ingest/app.py` | 1, 2 | catch-up prunes; Task 2 adds the changes run |
| `services/ingest/live_source.py` | 2, 3 | the changes run; Task 3 deletes the live loop |
| `compose.yaml`, `.env.example` | 1, 3 | `AURA_INGEST_WORKERS`; Task 3 drops `AURA_INGEST_LIVE` |
| `prd.md` | 3 | the dated amendment that records the measurement |

## Tasks

### Task 1: the supervisor runs a pool of catch-up runs

- [x] **Change source.** `PgChangeLog.MaxSeq(ctx, identityID)` reads
      `coalesce(max(seq), 0)` under the identity's RLS. `Listen(ctx, wake)` holds one pool
      connection on `LISTEN aura_object_changes` and calls `wake(payload)`. Tests:
      `db_integration` against the disposable database, for a row's seq, RLS (another identity
      reads 0), and a notification after `Record` commits.
- [x] **Pool.** For each desired identity, the pool keeps:
      - the spec fingerprint of its last good run;
      - the position that run covered;
      - when it last succeeded and when it last failed;
      - whether it is running, and whether it was woken while running.

      `due()` is the rule above. `dispatch()` launches due identities, at most K at a time, the
      longest-waiting first. The position is the `MaxSeq` read before launch.
- [x] **Unit tests with a fake launcher and a fake change source:**
      - at most K runs at a time;
      - never two runs for one identity;
      - a wake during a run starts one more run after it, not two;
      - a failure is retried after the backoff and does not hold the others;
      - an identity removed during its run is stopped;
      - a route change reruns everyone;
      - shutdown stops every child;
      - the position read before launch is the one recorded, even when rows commit during the
        run.
- [x] **Child environment.** `ProcessSpec.Environment` sets `AURA_INGEST_LIVE=false`.
      `main.go` reads `AURA_INGEST_WORKERS` and `AURA_INGEST_FULL_PASS_SEC`. `compose.yaml`
      forwards `AURA_INGEST_WORKERS`, and `.env.example` documents it.
- [x] **Python.** After a catch-up pass with nothing missing, prune rows older than 7 days
      (`ChangeRows.prune`). Test in `test_audit.py` or a new test file.
- [x] **E2E.**
      1. Rebuild `aura-ingest` and recreate it.
      2. Check that no `ingest.app` process stays resident.
      3. The agent writes a document in a turn, and `document_search` finds it. Measure from
         write to searchable.
      4. 20 uploads to different identities while 4 runs are busy, with p95 latency.
      5. Ingestion memory, peak and idle.
      6. The audit lines.

### Task 2: a run triggered by rows applies only those rows

- [x] `AURA_INGEST_RUN=changes` with `AURA_INGEST_CHANGES_AFTER` and `AURA_INGEST_CHANGES_UNTIL`.
      Rows in `(after, until]` are dispatched as the live loop does, every handle is awaited,
      then `mark_ready`, with no `update_all` and no audit. The run exits 1 if any handle failed.
      Measured: a failed handle still resolves, so a failure shows in CocoIndex's error count,
      and a run that completes with one exits 3, not 1.
- [x] The supervisor sends a changes run when the last good run was a full pass within the
      interval, with the same fingerprint. After a failed changes run, the next run is a full
      pass.
- [x] The position and the time of the last full pass are written to
      `<state>/<identity>/position.json` after exit 0, atomically (temp file and rename), so a
      restart does not run 100 full passes.
- [x] E2E: a bucket of 1,000 small documents. Measure a changes run against a full pass, and a
      document's latency. `docs/superpowers/verification/2026-12-26-ingest-pool-changes-runs.md`.

### Task 3: K from the host, and the live mode deleted

- [x] The default K is `min(cores, available memory / 512 MiB, 8)`, at least 1, logged at start.
- [x] Delete the live mode and all its readers (decision above). Add a PRD amendment in the
      ingestion section, dated and citing both verification files. The live-only orphan removal
      moved into the full pass instead of going with it.
- [x] E2E: a supervisor restart with 17 identities, and the time until every identity is
      covered. Run with 41: 0 runs with positions saved, 18.5 s cold.
      `docs/superpowers/verification/2026-12-26-ingest-pool-host-sized.md`.

### Task 4: acceptance

- [ ] As many identities as the host takes, at least 40, with documents uploaded during a chat
      load (the `scratchpad/load` harness).
- [ ] Gates: ingestion memory under 1 GiB; a document searchable within 10 s at p95; the audit
      finds nothing missing; no run left behind after a restart.
- [ ] The verification file is closed, the roadmap row removed, and the push made, with CI green.
