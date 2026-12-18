# Document fields pass: read the library only when it changed

Date: 2026-12-18. Approach chosen by the operator in chat ("sì, vai con la strada A").

## Why

The document fields pass (`cmd/aura/document_fields_pass.go`, `internal/docfields/pass.go`) runs on
the asset worker's cadence, once a second (`runtimeIngestionPollInterval`). For each identity with
documents it runs `documentsDue`, whose predicate (`df_passed_at IS NULL OR df_passed_at <>
indexed_at`) no index can answer. So ArcadeDB scans the whole `IndexedDocument` type every second,
even when nothing changed.

Measured 2026-12-18 on the lab VM (ArcadeDB 26.12.1 native, 20,047 documents, 118 MB type, idle):

- 90 runs of the due query in 90 s, plus 180 `schema:types` reads.
- ArcadeDB at 17-28 % of one core. Its 8 `ParallelScanProducer` threads (the type scan) had about
  11 % of a core over its uptime.

Measured the same day on a throwaway ArcadeDB 26.12.1 native, 20,000 documents of about 6 KB,
warm cache, 16-core host:

| Query | Median |
|---|---|
| The due query, nothing due | 9.7 ms (type scan) |
| `SELECT count(*) FROM IndexedDocument` | 1.1 ms |
| `SELECT max(indexed_at) …`, no index | 8.0 ms (type scan) |
| `SELECT max(indexed_at) …`, NOTUNIQUE index on `indexed_at` | 1.0 ms |
| `ORDER BY indexed_at DESC LIMIT 1`, with the index | 7.5 ms (the index is not used) |

The scan grows with the library: at the 160,000 objects the VM held earlier it costs about eight
times as much, every second.

**What this does not prove:** the local timings are from a 16-core host with a warm cache, not from
the VM. The VM's share of CPU attributed to the pass is inferred from thread names and request
counts, not from a profiler.

## Goals, non-goals

- **Goal:** at rest, the pass costs two indexed reads per identity per second, not a type scan.
  Suggestions for a new upload still appear within a few seconds.
- **Non-goals:** the per-tick `schema:types` read; the pass's cadence; the library completion
  (`completeLibrary`); ArcadeDB's full vector rebuild after a restart (that is ArcadeDB #15649).
- **Anti-goal:** a document that never gets its suggestions because the gate hid it.

## Approaches

- **A (chosen): gate on a change signature.** Before the due read, read `(count(*),
  max(indexed_at))`, about 2 ms with an index on `indexed_at`. Skip the due read when the signature
  equals the one recorded after the last pass that left nothing due. A due read runs at least every
  5 minutes regardless, as a safety net.
- **B: a pass every minute.** One constant to change. But suggestions arrive up to a minute late,
  and the scan stays, growing with the library.
- **C: start the pass from the ingest's status row.** It couples the pass to when and how the
  ingest writes `IngestStatus`, which comes in bursts (978 writes in one minute during a pass, 0 at
  rest). That is more moving parts.

**LibreChat / Hermes** (read at LibreChat `b3701195`, Hermes `fe8f6d84f0`):

- LibreChat marks each document it still has to index (`_meiliIndex`,
  `packages/data-schemas/src/models/plugins/mongoMeili.ts`) and counts the unmarked documents
  through an index. In Aura that would be a flag kept by a trigger on `IndexedDocument`. It is not
  taken: it adds a write to every document update, on a type whose triggers are already delicate
  (`document_fields_triggers.go`).
- Hermes has no document library pass. A search for polling, watermark and count gates found
  nothing comparable.

## Design

1. **The index.** The signature reads use the NOTUNIQUE index on `IndexedDocument.indexed_at` that
   `ensureDocumentFieldsTriggers` (`internal/arcadedb/document_fields_triggers.go`) already creates,
   once the ingest's types exist. Nothing is added. Corrected while implementing the plan, 2026-12-18:
   this paragraph first proposed adding the index, which had been there all along. Without the
   index, `max()` still answers, at scan cost.
2. **The gate, in `Store.RunPass` / `suggestDue`.** The `Store` keeps, per identity and in memory,
   the last signature and the time of the last due read.
   - Read the signature first.
   - Skip the due read when the signature equals the recorded one **and** the last due read is
     less than 5 minutes old.
   - Otherwise run the due read as today. Record the signature read *before* it, but only when the
     due read returned fewer than `passBatch` documents and their marks were written. Otherwise
     there is more to read on the next tick.
3. **Fail toward the work.** If the signature cannot be read, run the due read as today. A restart
   empties the memory, so the first tick runs a due read.
4. **The case the signature misses.** The ingest stamps `indexed_at` before the row becomes
   visible. A re-indexed document (count unchanged) that becomes visible with an `indexed_at` older
   than the current maximum leaves the signature unchanged. The 5-minute due read picks it up, so
   such a document waits up to 5 minutes for its suggestions; the anti-goal holds. The case is not
   rare: a batch re-index makes documents visible out of stamp order (8 of 14 on 2026-10-23).

## Acceptance

- **Integration tests on ArcadeDB, `internal/docfields`:**
  - an unchanged library runs no due read on the second pass;
  - a new document, a re-indexed document and a deleted document each run one;
  - the late, older-stamped re-index is read once the safety interval has passed (with an
    injected clock);
  - a failed signature read falls back to the due read.
- **VM E2E** (`scripts/lab_vm_deploy.sh aura`):
  - at rest, the due query drops from about 90 runs per 90 s to the safety reads only;
  - ArcadeDB's idle CPU is measured before and after;
  - a document uploaded through the cockpit gets its suggested fields within seconds.
- **PRD:** a dated paragraph in §11 records the measurement, before the code.

## Left to the builder

The exact type and field names of the per-identity state in `Store`, the name of the safety
interval constant, and how the test injects the clock.
