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

## After: a replay writes only what differs (Task 1)

Aura `aura:qg-t1b` (built from `b015a9293`), deployed at 23:24 UTC; captured 23:25 to 00:27,
two whole replay cycles. CPU was read the same way. The first image of the task (`70088ae12`)
ran from 23:15 to 23:24 and is not counted: the review found the lost reasoning link before its
measurement ended, and the fix changed the hash, so every turn was written once more.

| per 30 minutes, after the boot minute | before | after |
|---|---|---|
| turn upserts | 15,646 | 0 |
| `CREATE EDGE` | 46,938 | 0 |
| projection applies (conversation upsert and watermark each) | 1,986 | about 2,250 |
| reads per apply | 1 | 3 (vectors, turn state, unlinked traces) |

- The graph holds 15,646 turns in 1,888 conversations, the whole set each full replay offers. After
  the run, none was without `projection_hash`. The boot minute wrote the turns once: 4,800 of them,
  9,692 edges and 4,801 reasoning links fell inside the capture. The rest went in the minute before
  it began, when ArcadeDB was at 35 % of a core.
- ArcadeDB's own memory reads (embedding sweep, trace expiry, documents, schema check, conversation
  list) did not change.
- The lost reasoning link: no traces were unlinked after the boot minute, so the link statement
  ran 0 times. The live test `TestReasoningGraphLive_AReplayLinksATraceWhoseEdgeWasLost` covers
  the repair. It fails without the fix.

| idle CPU, % of one core | before (30 min, 22:35) | after (60 min, 23:27) |
|---|---|---|
| ArcadeDB mean | 4.79 | 2.28; 2.00 without its backup minute |
| ArcadeDB highest minute | 16.66 (2,230 turns replayed) | 19.26 (its hourly backup); 3.84 otherwise |
| Aura + ArcadeDB + Postgres mean | 9.1 (host-sized-limits' cycle) | 4.69 |

The 19.26 % minute (00:16) is ArcadeDB's `AutoBackupSchedulerPlugin`. `docker/arcadedb/backup.json`
backs up every database each hour: 44 full backups of about 19 MB, all at once. That window held
45 applies and no writes. The baseline windows held no backup (they ran at 22:10, 23:15 and 00:15).

Not proven:
- A real model: the minutes measured had no turns.
- The lab VM.
- A conversation that grows while its replay runs. The unit and live tiers cover the edited,
  missing, unordered and deleted turn, and the turn without a vector.

## Task 2: aura-ingest's schema at every run, measured and not built

Each ingest run is a new process, and its `coco_lifespan` calls `arcade.ensure_schema`: about 70
`CREATE … IF NOT EXISTS` for each identity's run. That code is Aura's own; cocoindex's
`mount_table_target` adds none. Their cost, read from the 22:55 minute of the baseline, which
had 1,676 ingest commands and no replay: ArcadeDB at 3.15 % against 1.3–2.0 % in quiet minutes.
That is about 1.5 % of a core for three minutes every 30, under 0.2 % on average. Under the
threat-before-defence rule, nothing is built. A per-database schema stamp would save that 0.2 %
and add a state that could lie after an index is dropped by hand.

## The gate

The plan's gate compared ArcadeDB's mean and highest minute with 5.3 % and 14.5 %. They were
measured in host-sized-limits' 30-minute cycle; this baseline gave 4.79 % and 16.66 %. After the
change, the mean is 2.28 % and the highest minute 3.84 %, outside the hourly backup. The gate
passes. Over 60 minutes, the backup minute is the only one above 4 %.

## Close

- Reviews: Task 1 by a sonnet reviewer. It found one Important issue: skipping a turn also
  skipped the only retry of a lost `INITIATED_BY`. That is fixed in `b015a9293`, along with two of
  its Minors (the NEXT_TURN check, the hash over the whole turn); the third Minor corrected the
  plan's claim about fields. The final whole-branch review (sonnet) found nothing Critical or
  Important and three Minors, fixed in the close: stale comments, a warning when the
  unlinked-traces read fails, and the live `TestConversationProjectionLive_AnAppliedConversationIsCurrent`,
  which reads ArcadeDB's own shapes for the state query (seqs 1, 2, 4, 9).
- Accepted: a turn with no vector and no refusal (no embedder, route down) is still written on
  every replay, as before, so that its vector is cleared or filled once the embedder answers.
- Owed: the E2E on the lab VM.

## Follow-up 2026-12-27: a current conversation is not written either

After the close, every replay still upserted the conversation, with a new
`projection_updated_at`, and raised its watermark: about 4,500 writes every 30 idle minutes.
Because of them, four hourly backups in a row of each of three idle databases all had
different content. `435cb03bc` reads the conversation's `source_ref` and watermark once. It
upserts the conversation only when the vertex is missing or differs, or just before the first
turn written, and raises the watermark only when the projection reaches past it.

`aura:qg-t4` (built from `435cb03bc`), 09:15 to 09:50 UTC, idle, boot included:

| over 35 minutes | count |
|---|---|
| projection applies (four reads each) | 2,378 |
| conversation upserts, watermark raises, turn upserts, edges | 0 |

- ArcadeDB averaged 1.46 % of a core (2.00 % after the close, 4.79 % before the plan) and peaked
  at 3.50 %. Aura + ArcadeDB + Postgres averaged 3.47 %. No backup ran in the window.
- Two backups of each of two idle databases, triggered 4 minutes apart with `trigger backup`, had
  the same content byte for byte (815,404 and 912,054 bytes). The four archives were deleted
  afterwards.
- The operator kept the hourly backup (2026-12-27). Its cost is recorded in the roadmap.

Not proven: the backup's content over a whole hour that includes a replay of the same identity.
The 35 minutes with no writes stand in for it. The lab VM is still owed.
