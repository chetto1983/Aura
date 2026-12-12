# A conversation's turns reach ArcadeDB at its own offer, not at the next reconcile (2026-12-11)

Operator, 2026-12-11: "chiudi anche questo". Recorded in prd.md §10, 2026-12-11.

## The symptom, measured on the lab VM

Source: `docs/superpowers/verification/2026-12-11-arcadedb-26-12-1-native.md`, section "Why the
period recall came back short", on `e44671a6a`.

- From the end of a one-word reply to its turns appearing in ArcadeDB (`ConversationTurn`):
  **46 s and 49 s**.
- A `memory_recall` in period mode, asked 26-60 s after a burst of conversations, returned a strict
  prefix of the day: 9 turns of 17, with no next cursor. The same statement run by hand a minute
  later returned all 17.

## The root cause

- **One cursor per identity.** `ConversationProjector` (`internal/runner/runner_memory_projection.go`)
  kept one in-memory `ProjectionCursor{ConversationID, Seq}` per identity. An offer read ONE page
  after it (`ListProjectionTurns`, `internal/conversations/store_projection.go`), ordered by
  `conversation_id::text, seq`.
- **The reconcile parks the cursor at the highest id.** `DeleteReconciler` runs `Reconcile` every
  minute (`cmd/aura/chat_boot.go`). It replays every turn and leaves the cursor at the last
  position: the conversation whose id sorts highest.
- **That id is not the newest.** Chat conversations are UUIDv7 (`01a26…`). The scheduled-task
  conversation is a deterministic UUIDv5: on the VM `03b9c7c2-eb3f-5583-…`, the `pim_digest` one,
  created 2026-12-03, above all 128 v7 conversations. Every new v7 conversation sorts behind the
  cursor, so its offer read an empty page.
- **The same skip anywhere.** A new turn in an older conversation is skipped the same way, on any
  identity, because the cursor has already passed that conversation's id.
- **Result.** Turns landed only at the next minute's reconcile: 46-49 s measured, up to about 60 s
  plus the replay.

**Reproduced as a unit test on the unfixed code** (`589723e7d`, the offer still taking only the
identity): `TestConversationProjectionOfferReachesAConversationSortingBelowTheLast`, with a v5 id
above a v7 one, a reconcile, then a new v7 turn and its offer:

```
--- FAIL: TestConversationProjectionOfferReachesAConversationSortingBelowTheLast (0.00s)
    runner_memory_projection_offer_test.go:49: the offer left the new turn of a conversation sorting below the cursor to the next reconcile
FAIL	github.com/chetto1983/aura/internal/runner	0.044s
```

## What the code says about rewrites at the same seq

- **Edits and branch re-runs do not rewrite seqs.** `AppendTurn` takes `MAX(seq)+1`
  (`NextConversationTurnSeq`) and names the fork through `parent_seq`; no statement updates a turn's
  content or deletes a turn (grep of `internal/` for `UPDATE`/`DELETE` on `aura.conversation_turns`).
- **The user row does change after its own offer.** `appendUserTurn` offers the user turn
  (`internal/runner/runner.go`), and `persistAssistantAnswer` then writes that row's decision
  (`recordTurnDecision`: `recall_context_key` and the effort fields) just before the assistant's
  offer (`internal/runner/runner_persist.go`). The teacher's label rewrites it again later.
  A tail-only read, from a mark past the user row, leaves those fields empty in ArcadeDB until the
  minute reconcile.

## The design

An offer names the conversation, `OfferConversation(identityID, conversationID)`, and the worker
replays that conversation, paged to exhaustion, through the conversation-scoped read
`ListConversationProjectionTurns`: the same SQL as `ListProjectionTurns`, with
`t.conversation_id = $5 AND t.seq > $3` composed in.

- **Where a replay starts.** The projector remembers, per conversation it wrote, the last user
  seq and the last seq (`conversationReplay`, `internal/runner/runner_memory_projection.go`). The
  next replay starts at the last user turn, because its decision is written after its own offer
  (above); a conversation with no user turn starts after its last seq. Each applied page moves
  that start, so a retry after a failed page resumes. After a restart the map is empty and the
  first offer replays from seq 1. Runs on one thread hold its lock (`ErrThreadBusy`,
  `internal/runner/runner_session.go`), so no second user turn lands before the first one's
  decision. The sink's `projected_through_seq` is not used as the start: it
  is the graph's claim for the offload pointer, and the user row's rewrite sits below it.
- **The bound is composed, not optional.** Measured 2026-12-11 on the disposable PostgreSQL 18.7
  with 12000 probe turns, `EXPLAIN (GENERIC_PLAN)`, the plan pgx's statement cache settles on:
  the optional form `($5::uuid IS NULL OR t.conversation_id = $5)` gave a `Seq Scan` over every
  turn; the composed form gave `Index Scan using conversation_turns_pkey`, `Index Cond:
  ((conversation_id = $5) AND (seq > $3))`.
- **One write lock.** The worker's pages, the reconcile's pages, its prune and the deletes run
  under one mutex. Without it, a prune landing inside a page the worker applies deletes the
  `Conversation` vertex, and the rest of the page re-creates turns with no vertex; the prune finds
  conversations by their vertex, so a hard-deleted conversation stayed recallable for good.
- **A reconcile spares what the worker wrote after its replay started.** Each worker page bumps a
  counter and stamps its conversation. The prune keeps a conversation absent from the replay's
  read if its stamp is newer than the replay's start, and the next reconcile judges it.
- **The watermark only rises, after the turns.** `ApplyConversationProjection` now upserts the
  vertex without `projected_through_seq`, writes the turns, then runs `UPDATE Conversation SET
  projected_through_seq = max(ifnull(projected_through_seq, 0), :projected_through_seq)`. The
  two-argument `max()` is not the aggregate (ArcadeDB docs, `sql-functions.adoc`, `max()`),
  checked live on 26.12.1. A failed turn write claims nothing, and a replay of an earlier page
  cannot lower the claim.
- **What a replay costs.** Measured 2026-12-11 on this dev host's `aura-arcadedb` (26.12.1, a
  disposable database, no embedder), `ApplyConversationProjection` of a conversation already
  projected and unchanged, three runs each:

  | turns | first Apply | unchanged re-Apply | one-turn tail |
  |---|---|---|---|
  | 2 | 174 ms | 6.2-6.7 ms | 3.7 ms |
  | 20 | 78 ms | 53-72 ms | 3.7 ms |
  | 200 | 789 ms | 542-584 ms | 4.4 ms |

  About 2.8 ms per turn, all of it the four commands per turn; an unchanged content hash is not
  embedded again. An offer after the first one replays only the rows from the last user turn,
  usually two or three, in the range of the one-turn tail column. The first offer after a boot
  replays the whole conversation, about 2.8 ms per turn of its length.
- **The full reconcile** still replays every turn and prunes: the repair path for crashes,
  outages, deletes and the teacher's later labels; only its prune now spares the worker's newer
  writes. The identity-wide cursor had no other reader and is removed.

## Tests

Run in WSL on 2026-12-11. The `db_integration` tier ran against a disposable Postgres
(`aura_cov` in its own container on `127.0.0.1:5437`, never the live `aura`), and the
`arcadedb_integration` tier against disposable databases on the dev host's `aura-arcadedb`.

- **Unit, `internal/runner`** (`runner_memory_projection_offer_test.go`), over a fake source and a
  sink that keeps one record per seq and counts an embedding only for a new content hash:
  - a v5 id above a v7 one: after a reconcile, the v7 conversation's offer projects its new turn;
  - a new turn in an older conversation reaches the graph through its offer;
  - an offer pages to the end of its conversation, page size 1, and writes no neighbour's turn;
  - a same-seq rewrite (new content and a decision) is re-applied by the next offer, and embedded
    once per content;
  - a write that fails every attempt is reported, the replay stops before the turns after it, and
    the next offer writes them all;
  - after a restart, the new projector's first offer replays the whole conversation;
  - offers without an identity or a conversation are refused, and an empty conversation's offer
    writes nothing;
  - two goroutines offering the same conversation, a third appending, and five concurrent
    reconciles, under `-race`, with the chat's turns appended while the reconciles run:
    every turn in the graph once, embedded once. Run 2000 times with no failure.
- **Unit, `internal/runner`** (`runner_memory_projection_write_test.go`), the review's findings:
  - `TestConversationProjectionPruneNeverLandsInsideAnApply`: a sink that sleeps inside each
    Apply and Prune counts the calls that overlap; zero across offers racing reconciles;
  - `TestConversationProjectionReconcileSparesAConversationTheWorkerWroteMeanwhile`: a reconcile
    held after its read, an offer writing a new conversation, then the prune: the turn stays;
  - `TestConversationProjectionOfferReplaysFromTheLastUserTurn`: a chat of user 1, answer 2,
    user 3, answer 4, and a digest of two assistant turns, each offered once; then a new user 5
    and a new digest turn 3. The second offers write `[3 4 5 3]`: the chat from its last user
    turn, the digest only its new turn.
- **Unit, `internal/arcadedb`**: `TestConversationProjectionRaisesTheWatermarkOnlyAfterItsTurns`,
  an HTTP server that fails the turn write: no statement carrying `projected_through_seq` is sent.
  Its RED was reasoned, not run: the old upsert carried the watermark ahead of the turns.
- **`arcadedb_integration`, `internal/arcadedb`**:
  `TestProjectedThroughSeqNeverDropsWhenAnEarlierPageIsReplayed` on 26.12.1: pages `{1,2,3}`,
  `{4,5,6}`, then `{1,2,3}` again; the watermark reads 3, 6, 6.
- **Existing unit tests adapted:** two queued offers for one conversation write `[1 2 2]` (the
  second starts at the user turn, seq 2 here), embedded once each; the post-commit test counts
  one offer per eligible commit from the offer's first page; the tracer expects six commands,
  the watermark last.
- **`db_integration`, `internal/conversations`** (`store_projection_integration_test.go`): the
  conversation-scoped read returns only its conversation's user and answer turns (seqs 1, 4, 5;
  not the tool call or the tool result), the spilled turn's sidecar content, and a secret
  configured after the append redacted; paged one at a time it never reaches the conversation
  whose id sorts above (`ffffffff-…`) or below (`00000000-…`). A tool-only, a soft-deleted and an
  empty conversation read nothing; an empty or invalid id is refused rather than read
  identity-wide.
- **`db_integration && arcadedb_integration`, `internal/runner`**:
  `TestConversationProjectionLiveOfferReachesAConversationSortingBelowTheLast` on Postgres and
  ArcadeDB 26.12.1: a conversation with id `ffffffff-ffff-5fff-bfff-…`, a reconcile, a new turn
  in the v7 chat and its offer: 2 of 2 chat turns in `ConversationTurn` after the flush.

Results:

```
RED, unfixed code: --- FAIL: TestConversationProjectionOfferReachesAConversationSortingBelowTheLast
bound removed by hand once: --- FAIL: TestListConversationProjectionTurnsIsBoundedToItsConversation
    projected seqs = [1 1 4 5 1], want the user, the answer and the spilled turn [1 4 5]
go test -race -count=1 ./internal/runner/ ./internal/conversations/ ./cmd/aura/          ok ok ok
go test -tags db_integration -race -count=1 ./internal/conversations/                    ok
go test -tags "db_integration arcadedb_integration" -race -count=1 ./internal/runner/    ok
golangci-lint run ./internal/runner/ ./internal/conversations/ ./cmd/aura/              0 issues

review fixes, RED before each fix:
--- FAIL: TestProjectedThroughSeqNeverDropsWhenAnEarlierPageIsReplayed
    watermark after page [1 2 3] = 3, want 6
--- FAIL: TestConversationProjectionPruneNeverLandsInsideAnApply
    192 graph writes ran inside another
--- FAIL: TestConversationProjectionReconcileSparesAConversationTheWorkerWroteMeanwhile
    turn 1 of 01a26e4b-7c3d-7f00-8a00-000000000001 is not in the graph
--- FAIL: TestConversationProjectionOfferReplaysFromTheLastUserTurn
    second offers wrote seqs [1 2 3 4 5 1 2 3], want [3 4 5 3]
after the fixes:
go test -race -count=1 ./internal/runner/ ./internal/conversations/ ./internal/arcadedb/ ./cmd/aura/   ok x4
go test -race -count=2000 -run TestConversationProjectionOffersRacingEachOtherAndReconcile ./internal/runner/  ok
go test -tags arcadedb_integration -race -count=1 -run "TestProjectedThroughSeq|ConversationProjection" ./internal/arcadedb/  ok
go test -tags db_integration -race -count=1 ./internal/conversations/                    ok
go test -tags "db_integration arcadedb_integration" -race -count=1 ./internal/runner/    ok
golangci-lint run (plain and with both tags) ./internal/runner/ ./internal/conversations/ ./internal/arcadedb/  0 issues
```

## Live on the lab VM

Run on 2026-12-12 on the lab VM (`ba4c8fdc8`, ArcadeDB 26.12.1 native, embeddings on the VM), through
the cockpit's `/agent/run`. All times are UTC. The UUIDv5 conversation that caused the bug is still
there, one against 136 UUIDv7, so the runs exercise the failing case.

**Method.** A poller started on the VM before each message reads `ConversationTurn` every 0.2 s. The
lag is the first time a turn is seen there minus its `created_at` in PostgreSQL, both on the VM's
clock.

**Before,** on `e44671a6a` the same day: 20.0 s for one reply. A second reply took 94.7 s, but Aura was
restarted by an update 45 s after it, so that number is discarded. The day before: 46 s and 49 s.

**After:**

| Turns | Samples | Median | Range |
|---|---|---|---|
| Replies | 13 | 1.7 s | 0.65-9.7 s, 12 of them within 3.5 s |
| User messages | 13 | 2.2 s | 0.6-6.5 s |

- Four samples of each are new chats; nine are new turns of an existing chat, the other shape of
  the bug. Eight of those nine came after a restart of Aura, the first of them replaying the chat
  from seq 1.
- The slowest pair, 6.5 s and 9.7 s, is that first one. It was sent 1 s after an updater tick ended, and
  Aura logged `turn recall failed … embedding_failed` in the same seconds. The embedder being slow is
  the likely cause, not a proved one.

**Recall through the agent:**

| Asked | Answer |
|---|---|
| A code name and a contact, given in a chat that had just ended (period, then recent) | both right, citing that chat's turn |
| The words asked for in the last three test chats, the last one ended less than 20 s before the answer (recent) | all three chats, newest first |

The first answer took 43 s, so it alone does not rule out a reconcile; the lag table does.

**One 502,** at 11:10:05: the updater had restarted Aura 8 s earlier to remount the sidecars it had
replaced. It is the updater's documented behaviour, not the fix's.

**Cleanup.** The 8 test chats were deleted. 90 s later they had no row in PostgreSQL, no `Conversation`
and no `ConversationTurn` in ArcadeDB, and still no turn after a further 75 s. No `Entity` or `FACT`
mentions the test. No approval card was raised.

## What this does not show

- The lag under a heavy load, such as a large ingest. The load was recorded only for the last six
  samples, at 2.0 to 2.5.
- How long a deleted chat stays in ArcadeDB: the first valid check came 90 s after the delete.
- The first replay after a boot of a conversation of thousands of turns: about 2.8 ms per turn by
  the table, linear, not measured at that size. It is resumable page by page, and later offers
  start at the last user turn.
- That nothing else delays a turn: the queue is still one worker, and a full queue still falls back
  to the minute reconcile. A worker page now also waits for a reconcile page or prune that holds
  the write lock.
- Write conflicts with ArcadeDB writers other than the projector: the lock serializes only the
  worker and the reconcile of one process; a conflict there still costs one of the offer's three
  attempts.
- **A delete's window.** An offer that read a conversation just before its delete, soft or hard,
  can write it back after the delete. With the write lock the vertex and its turns land together,
  so the prune of the first reconcile that starts after that write removes both: about one
  reconcile interval, not for good. A hard delete leaves no tombstone; the prune, which finds
  conversations by their vertex, is what removes it.
- **A new conversation during a reconcile** is no longer pruned: the worker's stamp is newer than
  the replay's start, so the prune spares it and the next reconcile reads it. The unit race test
  that showed the deletion 3 times in 1000 runs unseeded, 2000 times, with no failure.
- **The watermark** no longer dips during a multi-page replay: it is raised after the turns and
  never lowered, measured live above. A prune can still land between two pages of a replay, only
  for a conversation its own read found deleted; the next reconcile removes what the later pages
  wrote.
