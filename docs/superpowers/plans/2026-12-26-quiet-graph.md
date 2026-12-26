# Quiet graph: ArcadeDB at rest — implementation plan

**Goal:** an idle installation stops rewriting its graph. Measured on 2026-12-26 (verification file
below): over 30 idle minutes Aura sent ArcadeDB 15,646 turn upserts, 46,938 `CREATE EDGE`s and
3,972 conversation upserts. Each identity's full replay rewrites every turn it holds every 30
minutes, changed or not. ArcadeDB sat at 1.3–2 % of a core in a minute without a replay and
reached 16.7 % in the minute with the most replays. aura-ingest's audit pass adds about 3,000
commands every 30 minutes: schema DDL and status updates for every identity.

**Architecture:** `ApplyConversationProjection` reads its conversation's turns from the graph
once, then writes only a turn that is missing, holds other fields, has lost an edge, is marked
deleted, or still needs a vector. The fields a turn carries are summed into one
`projection_hash`, stored with the turn.

**Tech Stack:** Go, ArcadeDB SQL over HTTP, Python (aura-ingest, cocoindex).

**Spec:** `specs/2026-12-26-hundred-people-design.md` (limits sized from the host; the idle cost).

## Global Constraints

- PostgreSQL stays authoritative. The graph is rebuildable, and a full replay still repairs a
  graph that lost a turn or an edge, its reasoning link included. A field changed in the graph
  under an intact hash is not seen: only Apply writes these turns.
- Measured on the stack in this session's container; the lab VM run is owed.

## Review Focus

- A turn skipped by the replay must be exactly what the graph would hold after writing it:
  the same fields, both edges, not deleted, its vector answered.
- The NEXT_TURN into a skipped turn must come from the seq just below it.
- A trace whose INITIATED_BY is missing is linked even when its turn is skipped (final review
  of Task 1: the projector's attempt is the edge's only retry).

## Decisions taken while writing this plan

1. One stored hash over every written field rather than a field-by-field compare: ArcadeDB
   answers a DATETIME at millisecond precision, and Go writes nanoseconds.
2. `in('HAS_TURN').size()` and `in('NEXT_TURN').turn_seq` read the edges in the same query, and
   `out('INITIATED_BY').size() = 0` finds the unlinked traces (checked on ArcadeDB 26.12.1,
   2026-12-26).
3. A turn written before this change has no hash, so its first replay rewrites it once.

## File structure

- `internal/arcadedb/memory_conversation.go`: the read, the hash, the skip.
- `internal/arcadedb/memory_conversation_test.go`, `memory_conversation_live_test.go`.

## Task 1: a replay writes only what differs

- [ ] Unit: a second Apply of an unchanged conversation writes no turn; an edited turn, a turn
      without its edges, a deleted turn and a turn without a vector are written.
- [ ] Live (arcadedb_integration): a turn whose HAS_TURN was removed gets it back on replay.
- [ ] E2E on the stack: 30 idle minutes, the projection's commands and ArcadeDB's CPU per minute.

## Task 2: aura-ingest's audit pass without per-run schema

- [ ] Inventory first: what cocoindex's `mount_table_target` runs at each mount, and whether it
      offers a setup once. Build nothing the library already does.

## Task 3: the gate and the close

- [ ] Idle: ArcadeDB's mean over 30 minutes and its highest minute, against 5.3 % and 14.5 %.
- [ ] Review, verification file, ROADMAP, plan deleted, push, CI green.
