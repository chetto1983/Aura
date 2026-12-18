# Document fields pass gate — lab VM, 2026-12-18

Plan: `docs/superpowers/plans/2026-12-18-document-fields-pass-gate.md`, Task 1.
Spec: `docs/superpowers/specs/2026-12-18-document-fields-pass-gate-design.md`.
PRD: prd.md §11, 2026-12-18.

## Tree and stack

- Lab VM 192.168.101.158, `aura:lab-a1aa28a26`, deployed with `bash scripts/lab_vm_deploy.sh aura`
  from master `a1aa28a26` (not pushed). Before it: `aura:lab-84576edef`, the same code without the
  gate. The VM was free: the peer session that also deploys there confirmed it.
- ArcadeDB `26.12.1-native` (compose pin). The operator's library on the VM holds 20,034 documents.
- The deploy's run also exercised the two prune lines `48fb4537f` added to the deploy script: both
  ran and reclaimed 0 B.

## Method

- **Requests:** a 90 s tcpdump of the requests reaching ArcadeDB's HTTP port, inside its network
  namespace, counted by statement:
  - the due read: `df_passed_at IS NULL`;
  - the two signature reads: `count(*) AS n FROM IndexedDocument` and `max(indexed_at) AS m`;
  - `schema:types`.
- **CPU:** `docker stats` on `aura-arcadedb`, three samples before and three after each capture.
- **Before:** the old binary, at rest. **After:** the new binary, 60 s after it came up healthy,
  at rest.
- **An upload during a capture:** a test file uploaded through the cockpit (Documenti → Carica
  file, driven with Claude in Chrome), with the capture's timestamps.

## Measured

At rest, 90 s:

| | before (`lab-84576edef`) | after (`lab-a1aa28a26`) |
|---|---|---|
| due reads | 90 | **0** |
| `count(*)` signature reads | 0 | 90 |
| `max(indexed_at)` signature reads | 0 | 90 |
| `schema:types` reads | 180 | 180 |
| all requests to ArcadeDB | 504 | 480 |
| `aura-arcadedb` CPU, 6 samples | 15.1–16.8% | 1.1–1.9%, one sample at 6.8% |

Uploads through the cockpit: three test files, `[aura-misura] fattura gate[2|3] 2026-12-18.txt`.

- The first upload was indexed within 10 s, and the overview listed it.
- The second upload happened during a 75 s capture. Its file was read by **the one due read of the
  whole window**, then marked passed.
- The third upload happened during a timed 75 s capture (VM clock, UTC):
  - 09:51:47.906: the first request naming the file (the ingest's writes);
  - 09:51:49.455: the due read, **1.5 s later**;
  - 09:51:49.700: the file marked passed;
  - no other due read in the window.

The 5-minute safety read: a 330 s capture at rest, started after the test files were deleted, saw
exactly one due read, at 09:58:48. That is about 5 minutes after the due reads the deletions
triggered (each deletion changes the count). The capture shows no other due read.

No suggested field appeared on the test files, and none could appear. The VM's operator has no type,
counterparty or tag list ("Ancora niente qui" under Organizzazione → Liste e regole), and a `.txt`
has no header pairs for the extractor. The invoices already in the library (`fattura_2026_*.xlsx`)
show their extractor suggestions ("suggerito: Rossi SRL"), unchanged.

Cleanup: the three test files were moved to the trash, then deleted forever from it. The trash is
empty. No approval card was raised or answered.

## What this does not prove

- Suggestions for a newly indexed document. The pass read and marked the file within 1.5 s, but this
  library has no lists, so it proposed no value. The suggestion logic itself is unchanged and is
  covered by the `arcadedb_integration` tests (`TestPassRunsOverEachNewDocumentOnce` and the rest,
  green against a throwaway ArcadeDB 26.12.1-native with compose's flags).
- The late, older-stamped re-index on the VM. It is exercised only by
  `TestPassReadsALateOlderReindexAfterTheSafetyInterval` with an injected clock.
- The timing of `max(indexed_at)` on the VM's own index. The VM's index is declared without
  `NULL_STRATEGY SKIP`, unlike the one timed locally at 1.0 ms. The CPU drop says the two reads are
  cheap together; neither was timed on its own.
- More than one identity, and any load other than rest plus single uploads.
- That the CPU gain lasts: the samples cover a few minutes after a restart.
