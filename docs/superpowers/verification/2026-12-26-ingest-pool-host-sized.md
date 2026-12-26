# ingest-pool, Task 3: the pool sized from the host, and the live mode deleted (2026-12-26)

Plan: `docs/superpowers/plans/2026-12-26-ingest-pool.md`, Task 3, deleted at its close (`git show 151087ad7:docs/superpowers/plans/2026-12-26-ingest-pool.md`).

**What changed.**
- With `AURA_INGEST_WORKERS` unset, the supervisor sizes the pool as
  `min(cores, available memory / 512 MiB, 8)`, at least 1, and logs how.
  - The cores are `GOMAXPROCS`, which follows a container's CPU limit rounded up, never below 2
    on a host with two cores or more.
  - The available memory is the smaller of `MemAvailable` and what is left under the memory
    cgroup, v2 or v1.
- **The live mode of `services/ingest` is deleted:**
  - `AURA_INGEST_LIVE`;
  - the change feed's resident loop: polling, `LISTEN`, the in-memory cursor, retries and the
    full-pass timer;
  - the live-only audit cycle and status rewrite;
  - the `compose.yaml` and `.env.example` entries;
  - the e2e script's live assertion.

  Since Task 1 the supervisor had run only one-shot runs, so none of it ran.
- **Orphan removal moved into the full pass.** It used to run only in the live mode. This affects
  a row whose object left the bucket, such as after the 2026-10-19 wipe that restored the index
  without CocoIndex's state. The row is removed once two full passes in a row found it, the same
  two-cycle bound as before. The set is kept between runs in `<state>/<identity>/orphans.json`.
  - The deletion first removed it. Without it, nothing removes such a row, and a deleted file
    stays searchable.

## Tree and stack

- **Tree.** The Task 3 commit.
- **Image.** `aura-ingest:pool-task3`, the shipped image with the new supervisor and
  `services/ingest`.
- **The stack.** The stack of the Task 2 file, with **41 identities**: the operator and
  `persona01`–`persona40`, 24 of them provisioned for this run.

## Results

| Scenario | Result |
|---|---|
| Pool size at start, `AURA_INGEST_WORKERS` unset | `workers=4 cores=4 available_mib=12564 memory_measured=true` |
| Restart with every position saved, 41 identities | 0 runs in 60 s |
| Cold restart, every `position.json` removed | 41 of 41 identities ran a full pass in **18.5 s**, 0 failed |
| Audit after the cold restart | 40 identities with nothing missing; the 41st, `persona02`, has the two broken PDFs of the Task 2 file |
| 4 people at once have the agent write and find a note | 4/4 listed, p50 3.37 s, p95 3.71 s, 4/4 found; 4 changes runs |

### An orphan, live (`persona03`)

The test reproduced the 2026-10-19 case:
1. A note was put straight into the bucket and indexed by a full pass. The audit read 4 objects,
   4 indexed.
2. With `aura-ingest` stopped, CocoIndex's state for the identity was deleted, then the object.
3. The supervisor logged `position has no CocoIndex state beside it; a full pass runs`.
4. The full passes then ran 60 s apart:

| Full pass | Audit | Orphan |
|---|---|---|
| 1 | 3 objects, **4 indexed** | written to `orphans.json` |
| 2 | 3 objects, 4 indexed | `[audit] ORPHAN orfano-aura-misura.md removed` |
| 3 | 3 objects, **3 indexed** | `orphans.json` is `[]` |

## Tests

- **Go.**
  - `go test -race` passed on `internal/ingestsupervisor` and `cmd/aura-ingest-supervisor`, and
    golangci-lint v2.15.0 found 0 issues.
  - `host_test.go` covers:
    - the minimum of cores, memory and 8;
    - a full cgroup;
    - memory that cannot be read;
    - `MemAvailable` against cgroup v2, v2 `max`, v1, v1 unlimited, a cgroup above the host, and
      no `meminfo`;
    - the start log, both ways.
  - `TestIngestSupervisorUsesExistingIdentityGarageBindings` (`cmd/aura`) no longer expects
    `AURA_INGEST_LIVE` in `compose.yaml`.
- **Python.** The full suite gave 275 passed, 26 failed, 12 errors and 3 skipped.
  - The failures and errors are the same tests that fail before the change. They need ArcadeDB,
    the embedder or LibreOffice, and include the restored `remove_document` integration test.
  - `test_remove_document_deletes_the_passages_before_the_document_row` went with the live
    tests and is back in `test_audit.py`, as the Task 3 review asked.
  - Four new tests in `test_audit.py`:
    - two passes before a removal;
    - a removal that fails;
    - no state, or an unreadable file;
    - where the file sits.
  - ruff passed on every touched file.
- **Deleted tests.** These covered the deleted behaviour:
  - `test_audit_cycle.py`, `test_change_rows_listener.py`, and most of `test_status_dedup.py`;
  - the live-loop tests of `test_change_feed.py` and `test_change_rows_integration.py`.

## What this does not prove

- **Not the lab VM.** Not reachable from this session. The plan's E2E on the VM is owed.
- **Not a host with a memory cgroup.** This container's cgroup v1 has no memory controller, so
  the size came from `MemAvailable`. The cgroup branches are covered by the unit tests only.
- **Not the e2e script.** `scripts/ingest_reconcile_e2e.sh` lost its live assertion and was
  checked with `bash -n` only.
