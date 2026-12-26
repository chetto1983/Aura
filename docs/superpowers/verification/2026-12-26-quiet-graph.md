# Quiet graph: ArcadeDB at rest (2026-12-26)

**Plan:** `docs/superpowers/plans/2026-12-26-quiet-graph.md`.

**Stack:** the appliance stack in this session's container, 4 cores and 16 GB, 41 identities,
37,522 stored turns in 1,888 conversations. Aura `aura:hsl-t8` (built from `16baac4de`), no load.
What ArcadeDB received was captured with tcpdump in its network namespace (port 2480). Its CPU was
read every minute from its cgroup counter. The lab VM cannot be reached from this session.

## Before: what an idle ArcadeDB does

22:35 to 23:05 UTC, from about 8 minutes after the last load ended.

| per 30 minutes | count |
|---|---|
| turn upserts (`UPDATE ConversationTurn … UPSERT`) | 15,646 |
| `CREATE EDGE` (HAS_TURN, NEXT_TURN, reasoning link) | 46,938 |
| conversation upserts | 3,972 |
| aura-ingest commands, in three minutes (schema DDL, `IngestStatus`) | 2,973 |
| per identity per minute: memory reads (embedding sweep, trace expiry, documents, schema check) | about 8, plus 2–3 `exists` |

- The turn writes are the 30-minute full replays (`ReconcileDue`): each identity rewrites every
  turn it holds once per cycle, at its own minute, changed or not. Each turn costs four commands.
- ArcadeDB's CPU follows them. Minutes with no replay: 1.3–2.0 % of a core. The minute with the
  most (2,230 turns, 6,690 edges) reached 16.7 %. Over the 30 minutes ArcadeDB averaged 4.5 %,
  Aura 2.1 %, Postgres 1.5 %.
- aura-ingest's audit pass ran for every identity between 22:54 and 22:56. Each run sent about 70
  `CREATE … IF NOT EXISTS` and 22 `IngestStatus` updates.

Not proven: the capture began 8 minutes after a load run. The minute pass replays only
conversations that moved, and none did in these 30 minutes, so the turn writes came from the
full replays alone.
