# Ingest follows recorded changes — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A file Aura writes or deletes reaches the document index within 10 seconds, and between
changes the ingest and ArcadeDB do no work that grows with the library (160,000 objects on the
lab VM).

**Architecture:** Every write Aura makes to an identity's bucket appends one row to
`aura.object_changes` (RustFS's `access` notification format, plus `seq` and `identity_id`) and
sends `NOTIFY aura_object_changes`. The Python ingest replaces `coco.auto_refresh` with a
CocoIndex `LiveMapView`: a full pass at start and every 30 minutes, and between passes one
`update` or `delete` per row. The audit runs only after a full pass.

**Tech Stack:** Go (pgx, `internal/objectstore`, `internal/assets`), Postgres RLS + LISTEN/NOTIFY,
Python CocoIndex 1.4.0 (`LiveMapView`, `LiveMapSubscriber`), asyncpg (already in the image through
`cocoindex[postgres]`), Garage 2.6.

**Spec:** `docs/superpowers/specs/2026-12-16-ingest-live-changes-design.md`

## Global Constraints

- Garage stays the store (operator, 2026-12-16). No Garage-specific code is added.
- The table's columns are RustFS 1.0.7's `access` format: `event_id` unique, `event_name`,
  `key` = `<bucket>/<object key>`, `value jsonb`, `queued_at_ms bigint`, plus `seq bigserial`
  and `identity_id uuid`. Event names: `s3:ObjectCreated:Put`, `s3:ObjectCreated:Copy`,
  `s3:ObjectRemoved:Delete`.
- RLS on `aura.object_changes` follows 0165's two policies (owner isolation + require identity).
- Full pass every `AURA_INGEST_FULL_PASS_SEC`, default `1800`; it replaces
  `AURA_INGEST_INTERVAL_SEC` everywhere (compose, `.env.example`, CI compose, scripts).
- Between passes the ingest wakes on `NOTIFY` and polls every 30 s anyway.
- Rows older than 7 days are deleted by the ingest, for its own identity, after a full pass.
- Migration number: `ls internal/db/migrations/ | tail -1` at landing, the next one. Never copied
  from this plan.
- Files ≤ 600 LOC; `services/ingest/app.py` is at 574, so new ingest code goes in new files.
- Go tests run in WSL only, by `-run`, on the touched package; web gates do not apply.
- One atomic commit per task, by pathspec, from WSL with the lefthook recipe. No push without the
  operator's word (2026-12-16: "committa ma non pushare").
- Each task closes with its own E2E on the lab VM, then stop and evaluate with the operator.

## Review Focus

1. **A write made with a context that carries no identity.** `ingest_agent.go` resolves the
   store with a stamped context, then calls `objects.Put(ctx, …)` with the caller's. The row
   must carry the identity the store was resolved for. Pinned by
   `TestResolveObjectsRecordsTheResolvedIdentity` (Task 1).
2. **A recorder that fails.** The object is already written; the write must still succeed, the
   failure is logged at Warn, and the next full pass indexes the file. Pinned by
   `TestRecordChangesKeepsAWriteWhenTheLogFails` (Task 1).
3. **A row for an object the ingest must not read** (a folder marker `a/`, a key under Aura's
   reserved layout, a Studio project, another bucket's key). It is skipped, never mounted. Pinned
   by `test_feed_skips_keys_the_walker_would_skip` (Task 2).
4. **A put row whose object is already gone** (uploaded then deleted before the ingest woke).
   It becomes a `delete`, not a crash. Pinned by `test_put_row_for_a_gone_object_deletes`
   (Task 2).
5. **Postgres unreachable for a while.** The feed logs, waits, and reads again from the same
   cursor; it never exits and never skips rows. Pinned by `test_feed_survives_a_read_error`
   (Task 2).

## Decisions taken while writing this plan

- **The decorator goes in `assets.resolveObjects`.** Every daemon path that touches an identity
  bucket resolves its store there (asset service, file manager through `ResolveForIdentity`,
  `document_open`, the agent ingest). It knows the identity from the resolve context, which is
  stamped even when the later write context is not.
- **A presigned upload is recorded at acceptance.** The browser writes the bytes; Aura's
  `accept()` only HEADs them. After `MarkAccepted` succeeds, `accept` records one
  `s3:ObjectCreated:Put`.
- **The recorder never fails a write.** The harm of a lost row is a file indexed at the next full
  pass, which the pass already covers; failing the user's upload over it would be worse.
- **NOTIFY from the writer**, in the same transaction as the insert (`pg_notify` is delivered on
  commit). No trigger.
- **Cursor in memory** (spec, Design): the highest `seq` taken before the startup pass.
- **`value` is `'{}'`** for Aura's rows: the reader uses only `event_name` and `key`; RustFS's
  full event record would fill it after a switch.
- **The local/shared principal** (an identity that is not a UUID) is not recorded: no ingest
  runs for it (`ingestsupervisor` starts children only for `user` identities).

## File structure

| File | Responsibility |
|---|---|
| `internal/db/migrations/NNNN_object_changes.up.sql` / `.down.sql` | Table, index, RLS, grants |
| `internal/objectstore/changes.go` | `ChangeLog` interface, event names, `RecordChanges` decorator |
| `internal/objectstore/changes_pg.go` | `PgChangeLog`: insert + `pg_notify` under the identity |
| `internal/assets/object_resolver.go`, `service.go`, `service_accept.go` | Wrap resolved stores; record an accepted upload |
| `cmd/aura/…` (where `PerIdentityStore` is set) | Wire `objectstore.NewPgChangeLog(pool)` |
| `services/ingest/changes.py` | `ChangeRows`: read, wait, prune over asyncpg |
| `services/ingest/live_source.py` | `ChangeFeed`: the `LiveMapView` |
| `services/ingest/source.py` | `included_key`, `head_file` |
| `services/ingest/app.py` | `app_main` mounts the feed; status only on change |
| `compose.yaml`, `.env.example`, `.github/compose.ci-web-e2e.yaml`, `scripts/ingest_reconcile_e2e.sh` | `AURA_INGEST_FULL_PASS_SEC` |

---

### Task 1: Aura records every write to an identity bucket

**Files:**
- Create: `internal/db/migrations/NNNN_object_changes.up.sql`, `NNNN_object_changes.down.sql`
- Create: `internal/objectstore/changes.go`, `internal/objectstore/changes_test.go`
- Create: `internal/objectstore/changes_pg.go`, `internal/objectstore/changes_pg_integration_test.go` (`//go:build db_integration`, as `identity_store_integration_test.go`)
- Modify: `internal/assets/object_resolver.go`, `internal/assets/service.go`, `internal/assets/service_accept.go`, their tests
- Modify: the `cmd/aura` files that set `PerIdentityStore` (`grep -rn "PerIdentityStore" cmd/aura`)

**Interfaces:**
- Produces (Go): `objectstore.ChangeLog interface { Record(ctx context.Context, identityID string, ref ObjectRef, eventName string) error }`;
  constants `EventPut = "s3:ObjectCreated:Put"`, `EventCopy = "s3:ObjectCreated:Copy"`,
  `EventDelete = "s3:ObjectRemoved:Delete"`;
  `func RecordChanges(store Store, identityID string, log ChangeLog) Store`;
  `func NewPgChangeLog(pool *pgxpool.Pool) *PgChangeLog`.
- Produces (SQL, read by Task 2): `aura.object_changes(seq bigserial PRIMARY KEY, identity_id uuid NOT NULL, event_id text NOT NULL UNIQUE, event_name text NOT NULL, key text NOT NULL, value jsonb NOT NULL DEFAULT '{}', queued_at_ms bigint NOT NULL)`,
  index `(identity_id, seq)`; `aura_app` gets `SELECT, INSERT, DELETE`, `USAGE` on the sequence;
  channel `aura_object_changes`, payload = identity id.

- [x] **Step 1: Write the failing unit tests** in `changes_test.go`, over `objectstore.NewFake()`
  and a recording fake `ChangeLog`:
  - `TestRecordChangesRecordsSucceededWrites`: `Put` → `(id, {b,k}, EventPut)`; `Copy(src, dst)` →
    `(id, dst, EventCopy)`; `Delete` → `(id, ref, EventDelete)`; `Get`, `Head`, `List`,
    `GetFrom`, `PresignPut` → nothing.
  - `TestRecordChangesSkipsAFailedWrite`: a `Put` the fake store refuses records nothing.
  - `TestRecordChangesKeepsAWriteWhenTheLogFails`: the log returns an error, `Put` returns the
    store's attrs and `nil`.
  - `TestRecordChangesLeavesANonUUIDIdentityUnwrapped`: `RecordChanges(s, "local", log)` returns
    `s` itself; so does a nil log.
- [x] **Step 2: Run them, watch them fail.**
  Run (WSL): `go test -race -count=1 -run 'TestRecordChanges' ./internal/objectstore/`
  Expected: FAIL, `undefined: RecordChanges`.
- [x] **Step 3: Implement `changes.go`.** A struct embedding `Store`, overriding `Put`, `Copy`,
  `Delete`; record only after the inner call returned `nil`; a `Record` error goes to
  `slog.Warn("object change not recorded", …)` with identity, key and error.
- [x] **Step 4: Run them, watch them pass.** Same command. Expected: PASS.
- [x] **Step 5: Write the failing integration test** `TestPgChangeLogRecordsAndNotifies`
  (db_integration): with two identities A and B seeded as the other integration tests seed them,
  `LISTEN aura_object_changes` on a raw connection; `Record(A, {bucket-a, x/one.txt}, EventPut)`
  → one notification with payload A; under A's identity the row reads
  `key = 'bucket-a/x/one.txt'`, `event_name = EventPut`, `value = '{}'`, `queued_at_ms > 0`,
  `event_id` non-empty; under B's identity zero rows. Then the migration, then `changes_pg.go`:
  `db.WithIdentityTxRaw(ctx, pool, identityID, …)` running the `INSERT` (event_id
  `uuid.NewString()`, `queued_at_ms` `time.Now().UnixMilli()`) and
  `SELECT pg_notify('aura_object_changes', $1)`.
  Run: `go test -race -count=1 -tags db_integration -run 'TestPgChangeLog' ./internal/objectstore/`
  with the composed DSNs exported. Expected: FAIL before, PASS after.
- [x] **Step 6: Write the failing assets tests:**
  - `TestResolveObjectsRecordsTheResolvedIdentity`: resolve under identity X (a UUID), then
    `Put` with `context.Background()` → the fake log holds `(X, …)`.
  - `TestAcceptRecordsTheUpload`: `ProcessAccepted` on a presigned asset whose object exists →
    one `EventPut` for its ref; a refused upload (over the size limit) records its `EventDelete`
    only.
  Run: `go test -race -count=1 -run 'TestResolveObjectsRecords|TestAcceptRecords' ./internal/assets/`.
  Expected: FAIL.
- [x] **Step 7: Implement.** `resolveObjects` gains a `changes objectstore.ChangeLog` parameter
  and returns `objectstore.RecordChanges(st, identityctx.IdentityID(ctx), changes)` on both the
  shared and the per-identity branch; `Service.Changes` and `ObjectResolverBundle.Changes` carry
  it. `accept` records `EventPut` after `MarkAccepted` succeeds, Warn on error. Wire
  `objectstore.NewPgChangeLog(pool)` beside every `PerIdentityStore` assignment in `cmd/aura`.
  Re-run Step 6's command. Expected: PASS.
- [x] **Step 8: Inventory.** Run
  `grep -rnE "\.(Put|Copy|Delete)\(" --include=*.go internal cmd | grep -v _test` and check that
  every write to an identity bucket goes through a store from `resolveObjects`. Name, in the
  commit message, each write that does not (share bundles and owner exports write the shared
  bucket; `aura objectstore restore` is a CLI write the full pass covers).
- [x] **Step 9: Commit** (pathspec, WSL recipe): "Record every write to an identity bucket in
  aura.object_changes". Read the pre-commit output.
- [x] **Step 10: VM E2E.** With the operator's yes to deploy: the lab binary procedure
  (`build_bin.sh`, `deploy_bin.sh`), migration applied. In the cockpit, as the operator: upload
  `[aura-misura] cambi.txt` to Documenti, rename it in the file manager, then delete it; ask Aura
  in chat to save a short note in the library. Read the identity's rows (`psql` as `aura_migrate`,
  newest 10): expected `ObjectCreated:Put` for the upload, `Copy` + `Delete` for the rename,
  `Delete` for the delete, `Put` for the note, all with the operator's identity. Delete the note.
  Write the first section of `docs/superpowers/verification/2026-12-16-ingest-live-changes.md`.
  Stop and evaluate with the operator.

### Task 2: The ingest follows the rows

**Files:**
- Create: `services/ingest/changes.py`, `services/ingest/live_source.py`
- Create: `services/ingest/tests/test_change_feed.py`, `services/ingest/tests/test_change_rows_integration.py`
- Modify: `services/ingest/source.py`, `services/ingest/app.py`
- Modify: `compose.yaml`, `.env.example`, `.github/compose.ci-web-e2e.yaml`, `scripts/ingest_reconcile_e2e.sh`, and the `ingest-test` target in `Makefile` if it does not start Postgres

**Interfaces:**
- Consumes: Task 1's table and channel.
- Produces (Python):
  - `changes.Change(seq: int, op: Literal["put", "delete"], key: str)` — `key` without the
    `<bucket>/` prefix; rows of other buckets and other event families are dropped by the reader.
  - `changes.ChangeRows(dsn: str, identity_id: str, bucket: str)` with
    `async max_seq() -> int`, `async after(seq: int, limit: int = 500) -> list[Change]`,
    `async wait(timeout_s: float) -> None` (returns on a notification for this identity or on
    timeout), `async prune(older_than_days: int = 7) -> int`. Every query runs in a transaction
    that first does `SELECT set_config('app.current_identity', $1, true)`.
  - `source.included_key(config: S3Config, key: str) -> str | None` (the walker's relative key,
    or `None` for what the walker skips: outside the prefix, a folder marker, `path_matcher()`
    exclusions) and `async source.head_file(client, config, key: str) -> S3File | None`
    (`None` on 404), building the `S3FilePath` as `S3Walker.items()` does.
  - `live_source.ChangeFeed(walker, rows, head_file, full_pass_s, after_full_pass, clock=time.monotonic)`
    implementing `__aiter__` (the walker's items) and `watch(subscriber)`, guarded by
    `SingleWatcherGuard`.

- [x] **Step 1: Write the failing feed tests** in `test_change_feed.py`, with a fake subscriber
  recording calls, a fake `rows`, a fake `head_file` and an injected clock:
  - `test_feed_takes_the_cursor_before_the_first_pass`: call order is `max_seq`, `update_all`,
    `after_full_pass`, `mark_ready`, then `after(<max_seq>)`.
  - `test_put_row_updates_with_the_head_file`, `test_delete_row_deletes`,
    `test_put_row_for_a_gone_object_deletes`.
  - `test_feed_skips_keys_the_walker_would_skip`: `a/`, a reserved-layout key, a Studio project
    key → no subscriber call.
  - `test_rows_apply_in_seq_order_and_the_cursor_advances`: rows 5, 6, 7 → calls in that order,
    the next `after` asks from 7.
  - `test_full_pass_repeats_after_the_interval`: with `full_pass_s=1800`, advancing the clock past
    it triggers `update_all` then `after_full_pass` again; `wait` is never asked for more than 30 s.
  - `test_feed_survives_a_read_error`: `after` raises once, then returns rows → logged, the same
    cursor is read again, rows applied.
  Run: `make ingest-test` (or its pytest line, `-k change_feed`). Expected: FAIL, import error.
- [x] **Step 2: Implement** `source.included_key`, `source.head_file` and `live_source.ChangeFeed`.
  Re-run. Expected: PASS.
- [x] **Step 3: Write the failing integration test** `test_change_rows_integration.py` against
  the live Postgres (`AURA_DB_URL`; under `$CI` a missing one fails, as the other live ingest
  tests): rows written for identity A (through SQL as Task 1's writer does) come back from
  `ChangeRows(A).after(0)` mapped to `put`/`delete` with the bucket prefix stripped; B's rows and a
  row with another bucket's key do not; `wait(5)` returns early after a `pg_notify` for A;
  `prune(7)` deletes a row backdated 8 days and keeps a fresh one. Implement `changes.py`.
  Expected: FAIL, then PASS.
- [x] **Step 4: Wire `app.py`.** Remove `reconcile` and `auto_refresh`; `app_main` mounts
  `coco.mount_each(process_file, ChangeFeed(...), identity_id, table, documents)`.
  `after_full_pass` runs `asyncio.to_thread(audit_cycle)` then `rows.prune()` in live mode and
  nothing in catch-up mode (where `mark_ready` ends `watch` and `__main__` runs `audit_pass`).
  `_INTERVAL_S` becomes `_FULL_PASS_S` from `AURA_INGEST_FULL_PASS_SEC` (default `1800`); the
  DSN is `AURA_DB_URL`, inherited from the supervisor's environment (`process.go`: `os.Environ()`).
  Replace `AURA_INGEST_INTERVAL_SEC` in the four files listed above, keeping each one's value
  (CI web E2E `10`, the reconcile script `5`). Update the module docstring.
- [x] **Step 5: Run the ingest suite** touched by the change: `make ingest-test` with
  `-k 'change or audit'`. Expected: PASS, including `test_audit_cycle.py` unchanged.
- [x] **Step 6: Commit**: "Follow recorded changes in the ingest instead of re-listing the bucket
  every minute".
- [x] **Step 7: VM E2E** (needs the new ingest image: push with the operator's yes, wait for the
  edge image, VM updated). In the cockpit: upload `[aura-misura] cambi live.txt` with a unique
  phrase; time until `document_search` for the phrase finds it (target ≤ 10 s). Delete it; time
  until the search no longer returns it (≤ 10 s). Copy a file into the bucket from outside Aura
  (an `aws s3 cp` container with the identity's key, read from the VM's database by script, never
  printed), with `AURA_INGEST_FULL_PASS_SEC=300` set for this check only; it is found after the
  next pass; then restore the default. Delete the test files. Update the verification file. Stop
  and evaluate with the operator.

### Task 3: Quiet between changes, measured at 160,000 objects

**Files:**
- Modify: `services/ingest/app.py` (`_publish_status`), `services/ingest/tests/` (new test file)
- Modify: `prd.md` §11, `docs/superpowers/verification/2026-12-16-ingest-live-changes.md`

- [x] **Step 1: Write the failing test** `test_status_published_only_on_change`: three snapshots
  with the same `(status, in_progress, finished, errors)` → one `record_status` call; a fourth
  with a different `finished` → a second call.
  Expected: FAIL (today every snapshot publishes).
- [x] **Step 2: Implement** with a module-level last-published tuple in a new small module if
  `app.py` would pass 600 lines. Expected: PASS.
- [x] **Step 3: Commit**: "Publish the ingest status only when it changes".
- [x] **Step 4: VM acceptance at 160,000 objects** (identity 448ddbe1's library):
  Done 2026-12-17 at **20,041 objects** (the bucket's real size); the ingest met the idle bar,
  ArcadeDB did not (20 % mean), see the verification file.
  - With no change for 10 minutes, sample `docker stats` every 10 s for the identity's ingest
    container and ArcadeDB: mean CPU of each under 5 %, no sample at 100 %.
  - Five `document_search` calls from the benchmark's questions, run through the cockpit: none
    times out, none waits more than 10 s. This spends model tokens: ask the operator first.
  - Upload and delete once more, timed, as in Task 2.
- [x] **Step 5: Record.** The verification file gets every number with what it does not prove
  (one VM, one identity at 160k, no concurrent uploads, the full pass's own cost not measured
  under load). `prd.md` §11 gets the dated bold amendment citing it. Commit both: "Record the
  ingest at 160,000 objects".
- [x] **Step 6: Stop with the operator.** The benchmark can resume.
