# ingest-pool, Task 2: changes runs and a saved position (2026-12-26)

Plan: `docs/superpowers/plans/2026-12-26-ingest-pool.md`, Task 2, deleted at its close (`git show 151087ad7:docs/superpowers/plans/2026-12-26-ingest-pool.md`).

**What changed.**
- Between full passes, an identity's run applies only the change rows recorded since its last
  good run: `AURA_INGEST_RUN=changes`, over the rows in `(after, until]`. It lists nothing and
  audits nothing.
- A full pass still runs in these cases:
  - first;
  - after a new spec;
  - after a failed changes run;
  - every `AURA_INGEST_FULL_PASS_SEC`.
- After every good run the supervisor saves `<state>/<identity>/position.json`, through a
  temporary file and a rename. It holds the covered seq, when the last good full pass started and
  the spec's fingerprint.
- **A run that completes with objects that failed to index exits 3.** Before, it exited 1, like a
  run that crashed. The supervisor covers that run's position. The next full pass retries those
  objects, as the live mode's cursor did.

## Tree and stack

- **Tree.** The Task 2 commit, on top of `cda499801`.
- **Ingest image.** `aura-ingest:pool-task2`: the shipped image with the new supervisor and
  `services/ingest`.
- **The stack.** The single-host stack in a cloud container with 4 cores and 16 GB:
  - Aura `3fdc652b6`, capped at 3 CPUs and 3 GiB;
  - ArcadeDB 26.12;
  - EmbeddingGemma 300M Q8_0 on llama.cpp's CPU build.
- **17 identities.** The agent is the stand-in model of the Task 1 file (`e2e_llm.py`): it writes a
  note with `shell_exec`, delivers it with `send_file`, then finds it with `document_search`.
- **The 1,000 documents.** Small markdown notes marked `[aura-misura]`, put straight into
  persona01's bucket under `bulk-aura-misura/`. The S3 key was a temporary Garage key made for the
  run, allowed on that bucket only.

## Results

### A restart

| | Before (Task 1) | Now |
|---|---|---|
| Runs started by a restart of `aura-ingest` with 17 identities up to date | 17 full passes | **0** |

All 17 `position.json` files were read back, and none was refused.

### A bucket of 1,006 objects (persona01)

| Run | Elapsed |
|---|---|
| Full pass, first, 1,000 new objects to embed on CPU | 3 min 24 s; audit 1,006 objects, 1,006 indexed, 0 missing |
| Full pass, up to date | 2.12 s, 2.23 s, 2.43 s |
| Changes run, one new note | 1.44 s, 1.18 s, 1.21 s, 1.20 s, 1.15 s |
| Write to listed, one new note | 1.37 s, 1.11 s, 1.14 s, 1.12 s, 1.10 s |

- **Read.** At 1,006 objects the changes run saves about 1 s over a full pass that is up to date.
- **Most of a changes run is fixed:** starting Python, importing `ingest.app` (0.39 s wall,
  0.65 CPU-s) and opening CocoIndex and its clients.
- **The full pass's extra second** is its listing, and it grows with the bucket.

### 16 people writing at once, EmbeddingGemma on CPU

| | Task 1 (full catch-ups) | Task 2 (changes runs) |
|---|---|---|
| Listed and found by the agent | 16/16, 16/16 | 16/16, 16/16 |
| Write to listed, p50 | 12.87 s | 14.30 s |
| Write to listed, p95 | 23.05 s | **23.14 s** |
| Runs at once, at most | 4 | 4 |
| `ingest.app` RSS of all runs, peak | 786 MiB | 778 MiB |

- **All 21 runs were changes runs**, each applying one note.
- **They took 3.2–10.1 s each**, not 1.2 s: 16 agent turns ran on the same 4 cores at the same
  time.
- **The changes run does not lower the p95 here, because the listing was not the cost.** The cost
  is CPU, measured over five runs in a row with the stack otherwise idle. For one note written and
  then searched by the agent:

| Container | CPU-s per note |
|---|---|
| `aura-ingest`: one run, its Python start included | 1.26 |
| `aura-llama-embed`: the note's passage and card, and the agent's query | 1.97 |
| `aura-arcadedb` | 0.45 |

- **The arithmetic.** About 3.7 CPU-s a note: 16 notes at once are about 59 CPU-s on 4 cores that
  are also serving the turns. That is the 23 s.
- **What would lower it.** Embeddings off this CPU: a GPU, or a cloud route. Then fewer Python
  starts, from a run process that stays up for several identities. Then more cores. The spec's
  host has 8.

### A file that always fails (persona02, a broken PDF written by the agent)

The opus review of this task raised two findings, Important without a measurement. The Before
column was measured on the first build of Task 2.

| | Before the fix | After the fix |
|---|---|---|
| Changes run over the broken PDF | `[changes] 1 applied, 0 failed`, exit 1 | `1 applied, 1 errors`, exit 3, position saved |
| The next run | full pass, audit `4 objects, 3 indexed, 1 missing, 1 errors`, exit 1, nothing saved | changes run |
| A second broken PDF, then a good note | not measured | two changes runs: `1 errors`, exit 3, then `0 errors`, exit 0, position 76 = the identity's last seq |

- **What the Before column shows.**
  - The feed counted 0 failed. CocoIndex 1.4.0 resolves a handle whose file failed, because Aura
    registers no exception handler. The error reaches the run only through CocoIndex's error
    count, which did count it.
  - That made the feed's own count dead code. It was removed.
  - Without the fix, one broken file made every run of the identity a full pass: the cost this
    plan exists to remove.
- **The broken file stays in `missing` and `errors`.** The audit of each full pass reports it, every
  `AURA_INGEST_FULL_PASS_SEC`.

### The review's Minors, fixed in this task

- **A full pass sets the position to the sequence it read.** It no longer keeps the larger of the
  two, so after Postgres is restored from an older backup the position comes back down.
- **Two kinds of `position.json` are no longer trusted:**
  - a full pass dated in the future, which would have held off every full pass;
  - a file whose CocoIndex state is gone.

  Either one logs a warning, and the identity gets a full pass.
- **`test_change_feed.py` was over 600 lines.** The changes-run tests moved to
  `test_changes_run.py`.

## Tests

- **Go.** `go test -race` passed three times on `internal/ingestsupervisor`, and golangci-lint
  v2.15.0 found 0 issues. The new tests in `pool_runs_test.go` cover:
  - the changes range after a good full pass;
  - a full pass after a failed changes run, at the interval, and on a new spec;
  - no launch for a notification already covered;
  - resuming from `position.json` after a restart;
  - no save after a failed run, and no temporary file left behind;
  - a full pass for every position file that cannot be trusted;
  - the run kind in the child's environment, which leaves the fingerprint unchanged;
  - exit 3 as a covered run, in both kinds;
  - a full pass bringing the position down;
  - the two new distrusted files;
  - `EXIT_DOCUMENT_ERRORS` read from `app.py` and compared with Go's constant.
- **Python.** 99 tests passed in `test_change_feed.py`, `test_changes_run.py`, `test_audit.py`
  and `test_audit_cycle.py`, in the ingest image without a network. They cover:
  - a changes run's rows, paging and failures;
  - an unreadable row failing the run;
  - the parsing of the environment;
  - the exit code.
- **ruff.** Passed on the touched files.

## What this does not prove

- **Not the lab VM.** It is not reachable from this session. The plan's E2E on the VM is owed.
- **Not a large bucket.** At 10,000 objects or more, the gap between a changes run and a full
  pass was not measured.
- **Only one kind of failure was seen live.** The broken PDF failed inside the media indexer.
  Two other kinds are covered only by the unit tests and by the code path they share:
  - a `head_file` S3 error;
  - an extraction timeout.

  A crash of the run itself exits 1 and is still a failure.
- **No run timeout.** A handle that never resolves holds a worker. That was already so in Task 1.
- **Not cloud embeddings.** The 3.7 CPU-s per note is a CPU-embedding figure.
