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
replays that whole conversation from seq 0, paged to exhaustion, through the conversation-scoped
read `ListConversationProjectionTurns`: the same SQL as `ListProjectionTurns`, with the
conversation as an optional bound. No mark is kept.

- **Why no mark.** The two candidates both fail. The sink's `projected_through_seq` is written
  before the turns of the same Apply (`internal/arcadedb/memory_conversation.go`), so a half-failed
  Apply has already advanced it, and a retry from it would skip the failed turns. An in-memory mark
  past the user row misses the decision written after its offer (above). With no mark, a failed
  write, a restart and two racing offers all reduce to the same idempotent replay.
- **What a replay costs.** Measured 2026-12-11 on this dev host's `aura-arcadedb` (26.12.1, a
  disposable database, no embedder), `ApplyConversationProjection` of a conversation already
  projected and unchanged, three runs each:

  | turns | first Apply | unchanged re-Apply | one-turn tail |
  |---|---|---|---|
  | 2 | 174 ms | 6.2-6.7 ms | 3.7 ms |
  | 20 | 78 ms | 53-72 ms | 3.7 ms |
  | 200 | 789 ms | 542-584 ms | 4.4 ms |

  About 2.8 ms per turn, all of it the four commands per turn; an unchanged content hash is not
  embedded again. The minute reconcile already pays that for every conversation of the identity,
  every minute.
- **The full reconcile** is unchanged: the repair path for crashes, outages, deletes and the
  teacher's later labels. The identity-wide cursor had no other reader and is removed.

## Tests

To be filled in with the commit that lands the fix.

## Live on the lab VM

Left to the controller's run.

## What this does not show

- The lag on the VM after the fix: the cost table is this dev host's, without an embedder or the
  VM's load.
- The cost of a replay for a conversation of thousands of turns: linear by the table, not measured.
- That nothing else delays a turn: the queue is still one worker, and a full queue still falls back
  to the minute reconcile.
