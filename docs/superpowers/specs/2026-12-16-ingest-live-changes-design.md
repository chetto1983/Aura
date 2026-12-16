# Ingest: react to the files that changed, not re-scan every file every minute

## Why

On the lab VM, 2026-12-16, the identity that holds the benchmark library has about 160,000
objects in its bucket (`indexing.finished` 160,291). The operator's bar: Aura must work well
at that size.

It does not today:

- `aura-ingest` runs `coco.auto_refresh(reconcile, interval=60s)`. CocoIndex 1.4.0's own
  docstring for it: "`process_live(operator)` runs `update_full` once, `mark_ready`, then loops
  `sleep(interval) -> update_full`". Every 60 seconds the whole bucket is listed again and
  `mount_each` checks all 160,000 objects. The files themselves are not re-read
  (`process_file` is `memo=True`), but every object is still listed and mounted.
- Aura's own audit, `audit_cycle()` in `services/ingest/app.py`, runs at the end of every
  cycle. It lists the bucket a second time and reads every `source_key` from ArcadeDB
  (`SELECT source_key FROM IndexedDocument`, `limit -1`).
- What this cost on the VM: the ingest sat at 100% CPU in bursts and ArcadeDB at 100-146%.
  Requests to ArcadeDB timed out: the memory readiness probe every 7 seconds, and the
  ingest's own status row ("ingest status not published: timed out"). One
  `document_search` waited 67 seconds and then failed on "lexical document cards", so the
  question cost an extra model round.

What this does not establish: how the time of a cycle splits between listing, CocoIndex's
mounting and the audit, measured one by one; nor what drove ArcadeDB to 100% for 8 seconds
at 14:39:36, while the ingest was idle. The design does not depend on that split: it removes
the full pass from the minute-by-minute path altogether.

## Goals

- A file Aura writes, moves or deletes reaches the index within seconds, with no full pass.
- Between changes, the ingest and ArcadeDB are idle: no work grows with the size of the
  library.
- A file put in the bucket from outside Aura (`aws s3 cp`, as the benchmark corpus was) is
  still found, by a full pass that now runs rarely.
- A search at 160,000 documents is not slowed by the ingest.

## Non-goals

- Changing what is extracted, chunked or embedded, or the stored rows.
- Making Garage emit events.
- Exactly-once delivery: an event processed twice is harmless, because the item is memoized.

## Ecosystem and inventory

- **CocoIndex 1.4.0** (installed in `aura-ingest`, read 2026-12-16, plus the docs pages
  [live mode](https://cocoindex.io/docs/programming_guide/live_mode/),
  [live components](https://cocoindex.io/docs/advanced_topics/live_component/),
  [Amazon S3](https://cocoindex.io/docs/connectors/amazon_s3/) and
  [OCI Object Storage](https://cocoindex.io/docs/connectors/oci_object_storage/)):
  - The live components page says a full scan each cycle fits a dataset "small enough to
    scan fully each cycle". For large datasets it recommends a live component that "reacts
    to individual changes without rescanning everything".
  - The protocol for that is `LiveMapView`: `__aiter__()` for the full scan, plus
    `watch(subscriber)`. A typical `watch()` runs `update_all()`, then `mark_ready()`, then
    calls `subscriber.update(key, value)` and `subscriber.delete(key)` for each change. Those
    mount or delete one child without a full scan, serialized with `update_all()`.
    `SingleWatcherGuard` (`cocoindex.connectorkits`) enforces the single subscriber.
  - The `amazon_s3` connector has no live mode: no `watch()`, no SQS. `list_objects` takes
    only `prefix`, `path_matcher` and `max_file_size`.
  - `oci_object_storage` is the model to copy. Its `list_objects(..., live_stream=...)`
    returns a `LiveMapView` that scans once and then applies object create, update and
    delete events from a stream (OCI Events through Kafka), "without a full rescan".
- **Garage 2.6** ([S3 compatibility](https://garagehq.deuxfleurs.fr/documentation/reference-manual/s3-compatibility/)):
  `GetBucketNotificationConfiguration` and `PutBucketNotificationConfiguration` are
  "❌ Missing" and answer 501. Versioning, bucket logging and inventory are missing too, and
  `ListObjectsV2` has no modified-since filter. Nothing in Garage can tell the ingest what
  changed.
- **Aura already knows.** Every write to an identity's bucket made through Aura goes through
  `objectstore.Store` (`Put`, `Copy`, `Delete`), or through a presigned PUT that Aura then
  accepts (`assets.Service.ProcessAccepted`). The ingest already holds `AURA_DB_URL` (role
  `aura_app`) and `asyncpg` (the `cocoindex[postgres]` extra).

## LibreChat / Hermes

Read 2026-12-16: LibreChat at `b3701195`, Hermes at `fe8f6d84f0`.

- **LibreChat** pushes at write time. An upload posts the file to the RAG API's `/embed`
  right away (`packages/api/src/files/rag/upload.ts:79`), and nothing re-scans storage.
- **Hermes** has no document library and no ingest.

Aura takes LibreChat's push at write time, and keeps CocoIndex as the one writer of the
index. Aura does not embed in the request path, the way LibreChat does: the ingest stays the
only place that extracts and embeds.

## Approaches

1. **Keep `auto_refresh` and raise the interval** (for example to 15 minutes). One line, but a
   file uploaded from the cockpit then waits up to 15 minutes before it can be searched, and
   every pass still costs what a library of 160,000 costs.
2. **Chosen: a live source fed by Aura's own writes, through Postgres.** Aura appends one row
   per change to `aura.object_changes`. The ingest's `LiveMapView` reads the rows after its
   cursor, woken by `LISTEN`, and calls `update` or `delete` for each key. A full pass runs
   rarely, for files written from outside Aura. The rows survive a restart of either side,
   and a change made while the ingest is down is applied when it comes back.
3. **Aura calls the ingest over HTTP.** It is the same push, but the supervisor runs one
   process per identity with no stable address. A call made while the ingest is down is
   lost and waits for the next full pass. It also needs an authenticated endpoint that does
   not exist today.

## Design

- **The change rows.** A new table, `aura.object_changes`, holds `seq bigserial` and
  `identity_id`, plus the columns of RustFS's PostgreSQL notification target in its `access`
  format: `event_id` (unique), `event_name` (`s3:ObjectCreated:Put`, `s3:ObjectCreated:Copy`,
  `s3:ObjectRemoved:Delete`), `key` (`<bucket>/<object key>`), `value jsonb` and
  `queued_at_ms` (read in `crates/targets/src/target/postgres.rs` at RustFS 1.0.7). Given that
  shape, if Aura moves to RustFS (probed in a container on 2026-12-16: per-bucket keys, CORS
  and notifications that survive a dead receiver and a restart), only the writer of the rows
  changes. RLS follows the other per-identity tables. The writer sends
  `NOTIFY aura_object_changes` in the same transaction, with the identity id as payload. The
  migration number is assigned at landing.
- **Retention.** The ingest deletes its own identity's rows older than 7 days after each full
  pass. The retention job's sweepers run without an identity, which the table's RLS refuses;
  the ingest is already bound to one.
- **Aura writes the rows.** The writer is one decorator around `objectstore.Store` for the
  identity buckets, recording `Put` and the destination of `Copy` as `put`, and `Delete` as
  `delete`. An accepted presigned upload records `put` when Aura accepts it, because the
  browser wrote the bytes and Aura never saw a `Put`. A write that fails records nothing. A
  row written for an object that then fails is harmless: the ingest's `update` finds the
  object or treats it as a delete.
- **The ingest reads them.** A `LiveMapView` in `services/ingest/source.py` wraps the
  existing walker:
  - `__aiter__()` is the current listing.
  - `watch()` first takes the highest `seq` as its cursor, then runs `update_all()` (the
    full pass at start) and `mark_ready()`. It then loops: read the identity's rows with `seq`
    greater than its cursor, in order; for an `s3:ObjectCreated:*` row, build the file with a
    HEAD (the connector's `amazon_s3.get_object(client, bucket, key)`) and call
    `update(key, S3File)`, or call `delete(key)` if the object is gone; for an
    `s3:ObjectRemoved:*` row, call `delete(key)`.
  - The cursor lives in memory. A restart runs the full pass again, which covers every change
    made while the ingest was down, so no cursor needs to survive it. A change made during the
    pass is applied again after it, which is harmless.
  - It wakes on `NOTIFY`, and polls every 30 seconds anyway in case a notification is lost.
- **The rare full pass.** `update_all()` runs again every `AURA_INGEST_FULL_PASS_SEC` (default
  1800 s, a new knob that replaces `AURA_INGEST_INTERVAL_SEC`). It catches files written
  from outside Aura, and deletions nobody recorded. The audit runs only after a full pass, as
  the end of a cycle does today. Between passes nothing lists the bucket or reads every key.
- **Status.** The ingest publishes its status row when the state changes (a pass starts or
  ends, a change is applied), not on every snapshot.
- **Tests and E2E.**
  - Units: the decorator records exactly the writes that succeeded; the source turns rows
    into `update`/`delete` in `seq` order and resumes from its cursor.
  - VM, at 160,000 objects:
    - an upload from the cockpit is searchable within 10 seconds;
    - a deleted file is gone within 10 seconds;
    - between changes, ingest CPU and ArcadeDB CPU stay idle;
    - a file copied into the bucket with `aws s3 cp` appears after the next full pass;
    - the benchmark's `document_search` calls do not time out.

## Acceptance

- The VM checks above, written to
  `docs/superpowers/verification/YYYY-MM-DD-ingest-live-changes.md`, with what they do not
  prove.
- prd.md gets the measured amendment in the section that owns the ingest.

## Left to the builder

- The decorator's file and name.
- Keeping the change path's file identical to the walker's, or the memo key differs and every
  changed file is extracted twice (once from the change, once from the next full pass). Read in
  `connectors/amazon_s3/_source.py` (1.4.0): both build the fingerprint with
  `_etag_to_fingerprint`, but `_s3file_from_head` sets the path to the whole key while
  `S3Walker.items()` sets it to the key relative to the prefix. They match while
  `AURA_INGEST_S3_PREFIX` is empty, its default; with a prefix the source builds the
  `S3FilePath` itself, as the walker does. A row's key also passes the same `path_matcher()`
  and size limit as the walker, or an excluded file gets in through a change.
- The inventory of every `objectstore.Store` that writes to an identity bucket. The
  decorator must wrap all of them, and a test lists them.
