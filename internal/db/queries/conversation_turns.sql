-- name: InsertConversationTurn :execrows
-- parent_seq is the turn this one continues, and the caller always names it
-- (appendTurnWrites is the one place that builds these params): seq - 1 for a run
-- appending to itself, an explicit seq for a fork or a send on another branch, NULL for a
-- root. Before it was named, 0017 had given the column no default and every turn appended
-- since carried NULL, so a forked branch reconstructed to the forked turn alone (measured
-- 2026-08-13).
-- branch_id is read here, under the conversation row lock the append path holds: the
-- parent's branch, or a fresh one when the parent already has a child, so siblings never
-- share one and a path keeps one while it grows (spec 2026-10-27, D4). An absent parent
-- falls back to the canonical branch; an explicit parent is checked before this runs.
INSERT INTO aura.conversation_turns (
    conversation_id, seq, role, content, content_sidecar_path,
    tool_call_id, tool_calls, input_tokens, output_tokens, cached_tokens,
    reasoning, reasoning_duration_ms, context_tokens, parent_seq, branch_id, delivery_key,
    attachment_ids, held, interrupted_reason
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
    sqlc.narg(parent_seq)::int,
    CASE
        WHEN EXISTS (
            SELECT 1 FROM aura.conversation_turns sibling
            WHERE sibling.conversation_id = $1
              AND sibling.parent_seq IS NOT DISTINCT FROM sqlc.narg(parent_seq)::int
        ) THEN gen_random_uuid()
        ELSE COALESCE(
            (SELECT parent.branch_id FROM aura.conversation_turns parent
             WHERE parent.conversation_id = $1 AND parent.seq = sqlc.narg(parent_seq)::int),
            '00000000-0000-0000-0000-000000000000'::uuid)
    END,
    sqlc.narg(delivery_key), sqlc.narg(attachment_ids), sqlc.arg(held)::boolean,
    sqlc.narg(interrupted_reason)
)
ON CONFLICT (conversation_id, delivery_key) WHERE delivery_key IS NOT NULL
DO NOTHING;

-- name: LockConversationForTurnAppend :one
SELECT id
FROM aura.conversations
WHERE id = $1
FOR UPDATE;

-- name: NextConversationTurnSeq :one
SELECT (COALESCE(MAX(seq), 0) + 1)::int AS seq
FROM aura.conversation_turns
WHERE conversation_id = $1;

-- name: ListTurnsBySeq :many
-- parent_seq places each turn in the conversation tree: the history snapshot draws every
-- branch from it (spec 2026-10-27, D5). The llm.Message rebuild never reads it.
SELECT conversation_id, seq, role, content, content_sidecar_path,
       tool_call_id, tool_calls, created_at, input_tokens, output_tokens, cached_tokens,
       parent_seq
FROM aura.conversation_turns
WHERE conversation_id = $1
ORDER BY seq ASC;

-- name: LastTurnNotAResultBefore :one
-- The last turn before a seq that is not a tool's result, 0 when there is none: a part of the history
-- never begins between a call and its result (store_display_part.go).
SELECT COALESCE(MAX(seq), 0)::int AS seq
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq < sqlc.arg(before_seq)
  AND role <> 'tool';

-- name: LastCallsBefore :many
-- The last turn before a seq that made calls, or no row: a result written later may answer it.
SELECT seq, tool_calls
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq < sqlc.arg(before_seq)
  AND role = 'assistant'
  AND COALESCE(tool_calls, 'null') NOT IN ('[]', 'null')
ORDER BY seq DESC
LIMIT 1;

-- name: ListAnswersFrom :many
-- The calls that the turns from a seq on answer, up to the next turn that makes calls of its own: past it
-- no result is for a call before the seq. As a bound and not a NOT EXISTS, which reads every result to the
-- end of the chat.
SELECT t.tool_call_id::text AS tool_call_id
FROM aura.conversation_turns t
WHERE t.conversation_id = $1
  AND t.seq >= sqlc.arg(from_seq)
  AND t.role = 'tool'
  AND t.tool_call_id IS NOT NULL
  AND t.seq < COALESCE((
      SELECT c.seq FROM aura.conversation_turns c
      WHERE c.conversation_id = $1
        AND c.seq >= sqlc.arg(from_seq)
        AND c.role = 'assistant'
        AND COALESCE(c.tool_calls, 'null') NOT IN ('[]', 'null')
      ORDER BY c.seq
      LIMIT 1), 2147483647);

-- name: ListTurnsBetween :many
-- One part of ListTurnsBySeq, which its column list mirrors: from_seq is in it, before_seq is not.
SELECT conversation_id, seq, role, content, content_sidecar_path,
       tool_call_id, tool_calls, created_at, input_tokens, output_tokens, cached_tokens,
       parent_seq
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq >= sqlc.arg(from_seq) AND seq < sqlc.arg(before_seq)
ORDER BY seq ASC;

-- name: ListManagedHistoryHead :many
-- The protected system root is fetched once, independently of body pagination. :many
-- deliberately represents an empty conversation without pgx.ErrNoRows. The column list
-- mirrors ListTurnsBySeq so turnFromRow projects it unchanged.
SELECT conversation_id, seq, role, content, content_sidecar_path,
       tool_call_id, tool_calls, created_at, input_tokens, output_tokens, cached_tokens,
       parent_seq
FROM aura.conversation_turns
WHERE conversation_id = $1 AND role = 'system'
ORDER BY seq ASC
LIMIT 1;

-- name: CountTurns :one
SELECT count(*) AS turn_count
FROM aura.conversation_turns
WHERE conversation_id = $1;

-- name: ListAssistantTurnReasoning :many
-- Amendment #91 (fix-plan 1.12) display-only read: the reasoning columns for every
-- answer-shaped assistant turn (no tool_calls payload), ordered by seq. Deliberately
-- SEPARATE from ListTurnsBySeq so the llm.Message history rebuild can never select
-- reasoning. Scope mirrors ListTurnsBySeq exactly (conversation-wide, no branch
-- filter); the snapshot merge pairs each row with the message of the same seq.
-- The tool_calls filter mirrors turnToMessage's Go semantics: rows whose tool_calls
-- decode to zero calls ('[]'/'null') count as answer-shaped there too.
SELECT seq, reasoning, reasoning_duration_ms, delivery_key
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq >= sqlc.arg(from_seq) AND seq < sqlc.arg(before_seq)
  AND role = 'assistant'
  AND (tool_calls IS NULL OR tool_calls = '[]'::jsonb OR tool_calls = 'null'::jsonb)
ORDER BY seq ASC;

-- name: ListUserTurnAttachments :many
-- Display-only read, deliberately separate from ListTurnsBySeq for the same reason
-- ListAssistantTurnReasoning is: the llm.Message history rebuild must never select it.
-- Sparse: a long conversation with one attachment costs one row, which the snapshot puts on
-- the message of the same seq.
SELECT seq, attachment_ids
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq >= sqlc.arg(from_seq) AND seq < sqlc.arg(before_seq)
  AND role = 'user'
  AND attachment_ids IS NOT NULL
  AND cardinality(attachment_ids) > 0
ORDER BY seq ASC;

-- name: ListHeldToolTurns :many
-- Display-only read, separate from ListTurnsBySeq like the two above: the tool turns that
-- answer a call held behind a parked one (migration 0163), which the snapshot shows as not
-- run. Sparse: a thread with no held call costs no row.
SELECT seq
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq >= sqlc.arg(from_seq) AND seq < sqlc.arg(before_seq)
  AND held
ORDER BY seq ASC;

-- name: ListInterruptedTurns :many
-- Display-only read like ListHeldToolTurns: the assistant turns a round wrote when it ended with
-- no answer, with the reason code the cockpit translates (migration 0164). The model reads the
-- English content of the same rows through ListTurnsBySeq, which never selects the code. Sparse:
-- a thread with no interrupted round costs no row.
SELECT seq, interrupted_reason::text AS interrupted_reason
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND seq >= sqlc.arg(from_seq) AND seq < sqlc.arg(before_seq)
  AND interrupted_reason IS NOT NULL
ORDER BY seq ASC;

-- name: ListTurnDump :many
-- The owner's raw export (prd.md §7): every persisted column of every turn, all branches,
-- in seq order. Separate from ListTurnsBySeq because that one feeds the llm.Message
-- rebuild, which must never select reasoning; and never pair-repaired, because the orphaned
-- tool result of an interrupted run is exactly what a debugging owner needs to see.
SELECT seq, role, content, content_sidecar_path, tool_call_id, tool_calls,
       reasoning, reasoning_duration_ms, branch_id, parent_seq, attachment_ids,
       delivery_key, input_tokens, output_tokens, cached_tokens, context_tokens, created_at,
       recall_context_key, reasoning_effort, reasoning_effort_requested, reasoning_effort_source,
       reasoning_effort_route_key, reasoning_effort_policy_version, reasoning_effort_origin_ref,
       held, interrupted_reason
FROM aura.conversation_turns
WHERE conversation_id = $1
ORDER BY seq ASC;

-- name: ListConversationCompactions :many
-- Every branch's durable summary, for the raw export alongside ListTurnDump.
SELECT branch_id, covers_through_seq, summary, model, source_turns, created_at, updated_at
FROM aura.conversation_compactions
WHERE conversation_id = $1
ORDER BY branch_id ASC;

-- name: ListSpilledSeqsForConversation :many
-- D-09 (LOOP-09): every seq whose content spilled to a <seq>.content sidecar
-- (content_sidecar_path IS NOT NULL) in one conversation. The crash-orphan GC
-- (orphan_scan.go) reconciles the live .content files against this referenced
-- set, so no ORDER BY is needed. Read-only — no schema change (D-07 holds).
SELECT seq
FROM aura.conversation_turns
WHERE conversation_id = $1
  AND content_sidecar_path IS NOT NULL;

-- name: SearchConversationTurns :many
-- The one conversation search: cockpit, Telegram /search and the CLI share it and differ
-- only in how they render the excerpt. word_similarity compares the query with the best
-- matching extent of the message, so a word is found inside a long message; similarity()
-- compared it with the whole message and found almost nothing (prd.md §7, 2026-10-04).
-- `<%` is strict "greater than" pg_trgm.word_similarity_threshold (0.6), and the planner
-- answers it from the gin_trgm_ops index as `content %> query`.
-- Only user and assistant turns: the thread never shows a tool turn as a message (its text
-- is the result inside the assistant's tool card) nor a system turn, and tool output took
-- half the hits (prd.md §7). Nor the turn of an interrupted round (migration 0164): the thread
-- shows its reason code translated, never its text, which is the model's English record. A turn
-- that predates the column has NULL and stays searchable. The filters stay here, before the LIMIT.
SELECT conversation_id, seq, content, word_similarity(sqlc.arg(query), content) AS sim
FROM aura.conversation_turns
WHERE sqlc.arg(query) <% content
  AND role IN ('user', 'assistant')
  AND interrupted_reason IS NULL
ORDER BY sim DESC, created_at DESC
LIMIT sqlc.arg(max_hits);

-- name: LatestTurnSeq :one
-- The turn written last, which is where a run that names no head continues (a resume, a
-- scheduled delivery, a channel without a branch picker) and where a reload opens. 0 for a
-- conversation with no turns.
SELECT COALESCE(MAX(seq), 0)::int AS seq
FROM aura.conversation_turns
WHERE conversation_id = $1;

-- name: GetTurnByDeliveryKey :one
-- One record, for the notice that quotes it.
SELECT seq, content, content_sidecar_path
FROM aura.conversation_turns
WHERE conversation_id = sqlc.arg(conversation_id) AND delivery_key = sqlc.arg(delivery_key)::text;

-- name: LeafAfterRecords :one
-- The turn a message continues when its writer last saw the turn seq: that one, or the last of the
-- records that follow it. A record is a turn delivered from outside the conversation's own turns, a
-- scheduled run's result, a worker's report or a notice: the only turns with a delivery_key. It steps to an
-- only child: a turn with two has branches, and the one the writer is on is the one they named.
WITH RECURSIVE chain AS (
    SELECT sqlc.arg(seq)::int AS seq
    UNION ALL
    SELECT record.seq
    FROM chain
    JOIN aura.conversation_turns record
      ON record.conversation_id = sqlc.arg(conversation_id)
     AND record.parent_seq = chain.seq
     AND record.delivery_key IS NOT NULL
    WHERE NOT EXISTS (
        SELECT 1 FROM aura.conversation_turns sibling
        WHERE sibling.conversation_id = record.conversation_id
          AND sibling.parent_seq = record.parent_seq
          AND sibling.seq <> record.seq
    )
)
SELECT MAX(chain.seq)::int AS seq FROM chain;

-- name: RecordIsAnswered :one
-- Whether Aura answered the record that carries a delivery key: a last word of hers (no calls, not
-- broken off) stands after it with no message of the person and no other record in between. A record
-- from outside is no answer; the message that stands in for one carries the key with ':said'.
SELECT EXISTS (
    SELECT 1
    FROM aura.conversation_turns record
    JOIN aura.conversation_turns answer
      ON answer.conversation_id = record.conversation_id AND answer.seq > record.seq
    WHERE record.conversation_id = sqlc.arg(conversation_id)
      AND record.delivery_key = sqlc.arg(delivery_key)::text
      AND answer.role = 'assistant'
      AND answer.tool_calls IS NULL
      AND answer.interrupted_reason IS NULL
      AND (answer.delivery_key IS NULL OR answer.delivery_key = record.delivery_key || ':said')
      AND NOT EXISTS (
          SELECT 1 FROM aura.conversation_turns message
          WHERE message.conversation_id = record.conversation_id
            AND (message.role = 'user' OR message.delivery_key IS NOT NULL)
            AND message.seq > record.seq AND message.seq < answer.seq
      )
)::boolean AS answered;

-- name: ListTurnsByBranchPath :many
-- D-09 (CHAT-05): the deterministic leaf->root path walk. Given a selected leaf seq,
-- follow parent_seq up to the root, then return the turns in root->leaf (seq ASC) order
-- so the head (system seq=1 + the always-block) is byte-identical to the linear case —
-- only the body turns differ per branch (Pitfall 3 rule 1). The column list MIRRORS
-- ListTurnsBySeq exactly so turnFromRow rehydrates it unchanged. A leaf seq of 0 (or one
-- not present) yields an empty path. Walk terminates at parent_seq IS NULL (the root).
WITH RECURSIVE path AS (
    SELECT ct.conversation_id, ct.seq, ct.role, ct.content, ct.content_sidecar_path,
           ct.tool_call_id, ct.tool_calls, ct.created_at, ct.input_tokens, ct.output_tokens,
           ct.cached_tokens, ct.branch_id, ct.parent_seq
    FROM aura.conversation_turns ct
    WHERE ct.conversation_id = $1 AND ct.seq = $2
    UNION ALL
    SELECT t.conversation_id, t.seq, t.role, t.content, t.content_sidecar_path,
           t.tool_call_id, t.tool_calls, t.created_at, t.input_tokens, t.output_tokens,
           t.cached_tokens, t.branch_id, t.parent_seq
    FROM aura.conversation_turns t
    JOIN path p
      ON t.conversation_id = p.conversation_id
     AND t.seq = p.parent_seq
)
SELECT path.conversation_id, path.seq, path.role, path.content, path.content_sidecar_path,
       path.tool_call_id, path.tool_calls, path.created_at, path.input_tokens,
       path.output_tokens, path.cached_tokens, path.parent_seq
FROM path
ORDER BY path.seq ASC;

-- name: ListManagedBranchPathPage :many
-- One bounded leaf->root page. Go resumes from the last row's parent_seq, checks strict
-- monotonicity/cycles, and stops only at the exact durable watermark or NULL root.
WITH RECURSIVE path AS (
    SELECT ct.conversation_id, ct.seq, ct.role, ct.content, ct.content_sidecar_path,
           ct.tool_call_id, ct.tool_calls, ct.created_at, ct.input_tokens, ct.output_tokens,
           ct.cached_tokens, ct.branch_id, ct.parent_seq, 1::int AS depth
    FROM aura.conversation_turns ct
    WHERE ct.conversation_id = sqlc.arg(target_conversation_id)
      AND ct.seq = sqlc.arg(cursor_seq)
    UNION ALL
    SELECT t.conversation_id, t.seq, t.role, t.content, t.content_sidecar_path,
           t.tool_call_id, t.tool_calls, t.created_at, t.input_tokens, t.output_tokens,
           t.cached_tokens, t.branch_id, t.parent_seq, p.depth + 1
    FROM aura.conversation_turns t
    JOIN path p
      ON t.conversation_id = p.conversation_id
     AND t.seq = p.parent_seq
    WHERE p.depth < GREATEST(sqlc.arg(page_size)::int, 1)
)
SELECT path.conversation_id, path.seq, path.role, path.content,
       path.content_sidecar_path, path.tool_call_id, path.tool_calls,
       path.created_at, path.input_tokens, path.output_tokens, path.cached_tokens,
       path.parent_seq, path.depth
FROM path
ORDER BY path.depth ASC;

-- name: RecordConversationTurnDecision :execrows
-- Turn recall (migration 0137): one user row's decision provenance, all seven fields in one
-- statement so a retried write never leaves half of one decision beside half of another.
-- The row is addressed by the seq the runner kept when it appended the user turn, never by
-- "newest user turn", and RLS scopes it to the caller's identity. role = 'user' makes a
-- wrong seq a zero-row update rather than a label on an assistant turn.
UPDATE aura.conversation_turns
SET recall_context_key              = sqlc.narg(recall_context_key),
    reasoning_effort                = sqlc.narg(reasoning_effort),
    reasoning_effort_requested      = sqlc.narg(reasoning_effort_requested),
    reasoning_effort_source         = sqlc.narg(reasoning_effort_source),
    reasoning_effort_route_key      = sqlc.narg(reasoning_effort_route_key),
    reasoning_effort_policy_version = sqlc.narg(reasoning_effort_policy_version),
    reasoning_effort_origin_ref     = sqlc.narg(reasoning_effort_origin_ref)
WHERE conversation_id = sqlc.arg(conversation_id)
  AND seq = sqlc.arg(seq)
  AND role = 'user';

-- name: RecordConversationTurnTeacherLabel :execrows
-- Turn recall, amendment 2026-10-07: the background teacher's answer upgrades a recorded
-- seeds or fallback decision to a reusable teacher label. reasoning_effort keeps the effort
-- the turn actually sent. Only those two sources are upgraded, so a row the user decided,
-- one memory decided, one already labelled, or one with no decision is never overwritten;
-- a repeat is a zero-row update, as SetConversationTitleIfNull's is.
UPDATE aura.conversation_turns
SET reasoning_effort_requested = sqlc.arg(reasoning_effort_requested),
    reasoning_effort_source = 'teacher'
WHERE conversation_id = sqlc.arg(conversation_id)
  AND seq = sqlc.arg(seq)
  AND role = 'user'
  AND reasoning_effort_source IN ('seeds', 'fallback');

-- name: GetTurnPointers :one
-- D-09 (CHAT-05): a turn's own branch/parent pointers, used by the fork path to read the
-- diverging turn's parent_seq (the new sibling chains off the SAME parent so it replaces
-- the diverging turn rather than appending after it). Returns pgx.ErrNoRows when the seq
-- is absent (mapped to a clean 404 at the boundary).
SELECT seq, branch_id, parent_seq, role
FROM aura.conversation_turns
WHERE conversation_id = $1 AND seq = $2;

-- name: GetConversationCompaction :one
-- The durable summary of this branch's earlier turns (migration 0096, HANDOFF 6.1).
-- Returns pgx.ErrNoRows when the branch has never been compacted, which is the normal
-- state of every conversation short enough to fit its window, or when a later /clear stands after
-- all that the summary tells: a compaction that was on its way can still write it.
SELECT conversation_id, branch_id, covers_through_seq, summary, model, source_turns,
       created_at, updated_at
FROM aura.conversation_compactions c
WHERE c.conversation_id = $1 AND c.branch_id = $2
  AND c.covers_through_seq > COALESCE((
      SELECT (v.metadata->'cleared'->>'seq')::int FROM aura.conversations v WHERE v.id = c.conversation_id), 0);

-- name: GetConversationCompactionMadeAt :one
-- The branch's summary together with made_at_seq, the last turn of the conversation that
-- existed when it was written: where the compaction happened in time, and where the cockpit
-- draws its marker. One statement, so a concurrent upsert cannot pair one summary with the
-- next one's position. updated_at, not created_at: the upsert below keeps the row's first
-- created_at when the watermark advances. Seqs are allocated in write order
-- (NextConversationTurnSeq), so the largest seq at or before that instant is the last turn of
-- any branch then. Returns pgx.ErrNoRows when GetConversationCompaction does. The
-- ladder's per-turn read stays GetConversationCompaction, which does not pay for the MAX.
SELECT c.covers_through_seq, c.summary, c.model, c.source_turns,
       COALESCE((
           SELECT MAX(t.seq)
           FROM aura.conversation_turns t
           WHERE t.conversation_id = c.conversation_id AND t.created_at <= c.updated_at
       ), 0)::int AS made_at_seq
FROM aura.conversation_compactions c
WHERE c.conversation_id = $1 AND c.branch_id = $2
  AND c.covers_through_seq > COALESCE((
      SELECT (v.metadata->'cleared'->>'seq')::int FROM aura.conversations v WHERE v.id = c.conversation_id), 0);

-- name: UpsertConversationCompaction :one
-- Writes the branch's summary, advancing the watermark.
--
-- The WHERE on the DO UPDATE is the whole invariant: a watermark may only move FORWARD.
-- Two turns can compact concurrently (two requests on one conversation), and the loser
-- must not replace a summary covering seq 120 with one covering seq 80 -- that would
-- silently drop forty turns out of the model's view while leaving the ladder believing
-- they were summarized. Zero rows back means "someone else already went further", which
-- the caller treats as success and re-reads.
INSERT INTO aura.conversation_compactions (
    conversation_id, branch_id, covers_through_seq, summary, model, source_turns
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (conversation_id, branch_id) DO UPDATE
   SET covers_through_seq = EXCLUDED.covers_through_seq,
       summary            = EXCLUDED.summary,
       model              = EXCLUDED.model,
       source_turns       = EXCLUDED.source_turns,
       updated_at         = now()
   WHERE conversation_compactions.covers_through_seq < EXCLUDED.covers_through_seq
RETURNING conversation_id, branch_id, covers_through_seq, summary, model, source_turns,
          created_at, updated_at;
