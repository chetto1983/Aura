# ingest-pool, Task 1: the supervisor runs a pool of catch-up runs (2026-12-26)

Plan: `docs/superpowers/plans/2026-12-26-ingest-pool.md`, Task 1, deleted at its close (`git show 151087ad7:docs/superpowers/plans/2026-12-26-ingest-pool.md`).

**What changed.**
- The supervisor no longer keeps one resident `ingest.app` per identity.
- It runs at most `AURA_INGEST_WORKERS` one-shot catch-up runs at once (4 by default).
- An identity runs when it has work:
  - it has never run clean;
  - its spec changed;
  - a change was recorded or notified past what its last clean run covered;
  - or its full pass is due.
- A run covers the change position read just before its launch.

## Tree and stack

- **Tree.** The Task 1 commit, on top of `a09ad2d1e`.
- **Ingest image.** `aura-ingest:pool-task1`, the shipped image with the new supervisor binary
  and `services/ingest`. The Docker build could not reach the Go module proxy from this container.
- **Aura.** `3fdc652b6`, capped at 3 CPUs and 3 GiB.
- **Host.** The single-host stack in a cloud container with 4 cores and 16 GB.
- **Identities.** 17: the operator and 16 personas.
- **First runs:** embeddings from a stand-in server that returns fixed 768-wide vectors.
- **Second runs:** the real route, EmbeddingGemma 300M Q8_0 on llama.cpp's CPU build, applied
  through `POST /api/settings/embedding-route` after its preview. ArcadeDB 26.12 was real in both.

## Method

- **The agent.** A stand-in model that answers by itself (`e2e_llm.py` in the scratchpad). Each
  person runs two turns through `POST /agent/run`:
  - "SCRIVI": the agent writes `/workspace/<slug>.md` with `shell_exec` and delivers it with
    `send_file`, which stores it as the person's asset and records its change row;
  - "CERCA": the agent calls `document_search` for a token only that document holds.
- **The latency.** Timed from the change row's `queued_at_ms` to the moment `GET /api/documents`
  first lists the file. It was polled every 250 ms, so the figures are high by up to 0.25 s.
- **Memory.** The sum of the `ingest.app` processes' RSS, from the host's `/proc`, every 0.5 s.
  The container's figure is `docker stats`.

## Results

| Run | People writing at once | Listed | Found by the agent | p50 | p95 | max |
|---|---|---|---|---|---|---|
| stand-in embedder | 1 | 1/1 | 1/1 | 0.82 s | | |
| stand-in embedder | 16 | 16/16 | 16/16 | 4.82 s | 9.03 s | 9.15 s |
| EmbeddingGemma | 1 | 1/1 | 1/1 | 1.20 s | | |
| EmbeddingGemma | 16 | 16/16 | 16/16 | 12.87 s | **23.05 s** | 24.04 s |

| Memory | Measured |
|---|---|
| Runs at once, at most | 4, with `AURA_INGEST_WORKERS` unset |
| `ingest.app` RSS, all runs together, peak | 763 MiB (stand-in), 786 MiB (EmbeddingGemma) |
| `aura-ingest` container, peak | 522 MiB, 520 MiB |
| `aura-ingest` with nothing to do | 21–24 MiB: the supervisor alone, no Python process |
| Before this task (`2026-12-26-concurrent-people.md`) | 17 resident processes, 2.0 GiB |

- **The audit.** Every run's audit read 0 missing and 0 errors.
- **The route change.** All 17 identities re-ran on the new space at once, with nothing stopped:
  27 objects, 27 indexed, 0 missing. The operator's 10 documents took 72 s to embed on CPU.
- **No log** of a run failing, a run not starting, or the position not being read.
- **The run time.** 34 runs during the 16-person EmbeddingGemma run: p50 1.75 s, max 7.46 s.
- **Why the p95 is 23 s with the real embedder.** Not the listing, as this file first assumed. Task 2's changes runs list nothing, and the p95 was 23.14 s again. The cause is CPU: about 3.7 CPU-s per note, on the 4 cores that also serve the turns (`2026-12-26-ingest-pool-changes-runs.md`, measured on 2026-12-26).
- **The gate.** The plan's 10 s p95 gate belongs to Task 4, with 40 or more identities. Task 1
  does not meet it with the real embedder.

## Tests

- **Go.** `go test -race` passed, five times, on `internal/ingestsupervisor` and
  `cmd/aura-ingest-supervisor`.
- **Integration.** `go test -race -tags db_integration` passed on `internal/objectstore`, against
  a disposable Postgres. It includes `TestPgChangeLogMaxSeqIsEachIdentitysOwn` and
  `TestPgChangeLogListenWakesOnCommitAndStopsWithItsContext`.
- **Lint.** golangci-lint v2.15.0 found 0 issues on the three packages and the integration tag.
- **Python.** The suite ran in the ingest image without a network.
  - The new tests in `test_audit.py` pass.
  - The 38 failures and errors are the same list on `HEAD` without this change: tests that need
    ArcadeDB, the embedder or LibreOffice.

## Review

One opus review of the whole task, which found no Critical issue.

- **Important, fixed.** A failed run held the identity for the whole backoff, a woken one too. One
  file that always fails would then hold each later upload for 60 s.
  - Now a failed run keeps its position and spec. During the backoff, only something newer runs
    the identity again: a notification, a change row past that position, or a new spec.
  - Test: `TestPoolRunsAFailedIdentityAtOnceForANewChangeANotificationOrASpec`.
- **Minors, fixed in the same commit:**
  - `AURA_INGEST_FULL_PASS_SEC` is refused above a week, where the conversion to a duration could
    also overflow;
  - `AURA_INGEST_WORKERS` is refused above 64;
  - stopping a run is bounded to 15 s;
  - the listener is stopped and then waited for in one deferred function.

## What this does not prove

- **Not the lab VM.** The VM is not reachable from this session. The plan's E2E on the VM is
  owed for this task.
- **Not a real model.** The stand-in only drives the tools.
- **Small corpora.** The largest identity had 10 objects, and a catch-up lists the whole bucket.
- **Not the new run of an identity whose run fails every time** on the real stack. Only the unit
  test covers it.
- **Not 100 identities.** That is Task 4.
