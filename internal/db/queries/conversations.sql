-- name: CreateConversation :one
INSERT INTO aura.conversations (id, identity_id, model, status, metadata)
VALUES ($1, $2, $3, 'active', $4)
RETURNING id, title, identity_id, created_at, last_active_at, status, model,
          total_input_tokens, total_output_tokens, total_cached_tokens,
          total_cost_usd, metadata, snapshot_version, delete_reservation,
          delete_phase, delete_reserved_at, delete_worker, delete_lease_expires_at, unpriced_turns, kind, seen_seq;

-- name: GetConversation :one
SELECT id, title, identity_id, created_at, last_active_at, status, model,
       total_input_tokens, total_output_tokens, total_cached_tokens,
       total_cost_usd, metadata, snapshot_version, delete_reservation,
       delete_phase, delete_reserved_at, delete_worker, delete_lease_expires_at, unpriced_turns, kind,
       seen_seq
FROM aura.conversations
WHERE id = $1;

-- name: GetConversationLastInputTokens :one
-- The context-window FILL of the most recent request-bearing turn, for the cockpit's word
-- that a chat is nearly full and the chats' figures in Settings (no live turn to read).
--
-- context_tokens is the occupancy: the prompt of the round's FINAL call. input_tokens is
-- the BILL: the sum of every call in the round, because the provider charges each one and
-- each re-sends the prefix. They are the same number only on a single-call round, which
-- is why serving the bill as the fill went unnoticed — until a tool-heavy round read
-- 353,321 against a 256,000 window (migration 0115).
--
-- Rows written before 0115 have context_tokens = 0, so they fall back to input_tokens:
-- the upper bound the fill has always been, rather than a sudden zero. COALESCE => 0
-- when the conversation has no request-bearing turn yet, or none since the last /clear or summary:
-- the next request is not the one those turns measured.
-- A summary on one branch speaks for all of them.
SELECT COALESCE((
    SELECT CASE WHEN context_tokens > 0 THEN context_tokens ELSE input_tokens END
    FROM aura.conversation_turns turns
    WHERE turns.conversation_id = sqlc.arg(conversation_id) AND (context_tokens > 0 OR input_tokens > 0)
      AND seq > sqlc.arg(cleared_seq)::int
      AND created_at > COALESCE((
          SELECT MAX(c.updated_at) FROM aura.conversation_compactions c
          WHERE c.conversation_id = turns.conversation_id), '-infinity')
    ORDER BY seq DESC
    LIMIT 1
), 0)::int AS last_input_tokens;

-- name: ListConversations :many
SELECT id, title, identity_id, created_at, last_active_at, status, model,
       total_input_tokens, total_output_tokens, total_cached_tokens,
       total_cost_usd, metadata, snapshot_version, delete_reservation,
       delete_phase, delete_reserved_at, delete_worker, delete_lease_expires_at, unpriced_turns, kind,
       seen_seq
FROM aura.conversations
WHERE status <> 'deleted'
  AND (sqlc.arg(include_archived)::boolean OR status = 'active')
ORDER BY last_active_at DESC;

-- name: UpdateConversationStatus :execrows
-- The main chat takes no rename, archive or delete: every such statement excludes it.
UPDATE aura.conversations
SET status = $2,
    last_active_at = now()
WHERE id = $1
  AND kind <> 'main';

-- name: RenameConversation :execrows
UPDATE aura.conversations
SET title = $2
WHERE id = $1
  AND kind <> 'main';

-- name: SetConversationTitleIfNull :exec
UPDATE aura.conversations
SET title = $2
WHERE id = $1
  AND title IS NULL;

-- name: UpdateConversationAggregates :exec
-- cost_usd is the turn's priced cost, 0 when it has none; unpriced_turns is 1 for an
-- assistant turn with no honest price (migration 0162), which total_cost_usd leaves out.
UPDATE aura.conversations
SET last_active_at = now(),
    total_input_tokens = total_input_tokens + sqlc.arg(input_tokens),
    total_output_tokens = total_output_tokens + sqlc.arg(output_tokens),
    total_cached_tokens = total_cached_tokens + sqlc.arg(cached_tokens),
    total_cost_usd = total_cost_usd + sqlc.arg(cost_usd),
    unpriced_turns = unpriced_turns + sqlc.arg(unpriced_turns)
WHERE id = sqlc.arg(id);

-- name: DeleteConversation :execrows
DELETE FROM aura.conversations
WHERE id = $1
  AND delete_reservation IS NULL
  AND kind <> 'main';

-- name: GetConversationForIdentity :one
-- Owner-scoped single-conversation read (Phase 36 MUSR-01 / D-06): GetConversation with
-- an identity_id owner predicate. A miss is the caller's 404 (read hides existence).
-- Routed through db.WithIdentityTx so the RLS owner policy backstops a forgotten filter.
SELECT id, title, identity_id, created_at, last_active_at, status, model,
       total_input_tokens, total_output_tokens, total_cached_tokens,
       total_cost_usd, metadata, snapshot_version, delete_reservation,
       delete_phase, delete_reserved_at, delete_worker, delete_lease_expires_at, unpriced_turns, kind,
       seen_seq
FROM aura.conversations
WHERE id = $1
  AND identity_id = $2;

-- name: ListConversationsForIdentity :many
-- Owner-scoped conversation list (Phase 36 MUSR-01): ListConversations restricted to one
-- identity. identity_id is NOT NULL (0005) so every conversation is attributable. A chat is unread
-- when Aura's words stand after the last turn its person had on screen, or a card that waits for them:
-- a turn that only holds calls is her work still going on. Long words are in the sidecar file.
SELECT sqlc.embed(c),
       EXISTS (SELECT 1 FROM aura.conversation_turns t
               WHERE t.conversation_id = c.id AND t.seq > c.seen_seq AND t.role = 'assistant'
                 AND (t.content <> '' OR t.content_sidecar_path IS NOT NULL OR EXISTS (
                       SELECT 1 FROM aura.paused_states p
                       WHERE p.conversation_id = c.id AND p.resumed_at IS NULL))) AS unread
FROM aura.conversations c
WHERE c.identity_id = sqlc.arg(identity_id)
  AND c.status <> 'deleted'
  AND (sqlc.arg(include_archived)::boolean OR c.status = 'active')
  -- An empty chat is not listed unless it is the main one.
  AND (kind = 'main' OR EXISTS (
        SELECT 1 FROM aura.conversation_turns t WHERE t.conversation_id = c.id))
ORDER BY kind = 'main' DESC, last_active_at DESC;

-- name: SeeConversationForIdentity :execrows
-- seen_seq alone: last_active_at would move the chat in the list and the version of its snapshot.
UPDATE aura.conversations c
SET seen_seq = GREATEST(c.seen_seq, LEAST(sqlc.arg(seq)::int, (
        SELECT COALESCE(MAX(t.seq), 0) FROM aura.conversation_turns t WHERE t.conversation_id = c.id)))
WHERE c.id = sqlc.arg(id)
  AND c.identity_id = sqlc.arg(identity_id);

-- name: ClearConversation :one
-- /clear: the model reads nothing up to the turn written last, on any branch. It is kept beside the chat and
-- not in conversation_compactions, whose row the next summary of the branch overwrites and a new branch does
-- not have. No row when the chat has no turn.
UPDATE aura.conversations c
SET metadata = jsonb_set(COALESCE(c.metadata, '{}'::jsonb), '{cleared}',
                         jsonb_build_object('seq', last.seq, 'at', now()), true)
FROM (SELECT MAX(t.seq) AS seq FROM aura.conversation_turns t WHERE t.conversation_id = sqlc.arg(id)) last
WHERE c.id = sqlc.arg(id)
  AND last.seq IS NOT NULL
RETURNING last.seq::int AS cleared_seq;

-- name: ClearedSeq :one
-- The turn the last /clear stands after, 0 for none.
SELECT COALESCE((SELECT (c.metadata->'cleared'->>'seq')::int
                 FROM aura.conversations c WHERE c.id = $1), 0)::int AS cleared_seq;

-- name: ListConversationIDsForIdentityPurge :many
SELECT id
FROM aura.conversations
WHERE identity_id = sqlc.arg(identity_id)
ORDER BY id;

-- name: DeleteConversationsForIdentityPurge :execrows
DELETE FROM aura.conversations
WHERE identity_id = sqlc.arg(identity_id);

-- name: CountConversationsForIdentityPurge :one
SELECT count(*)
FROM aura.conversations
WHERE identity_id = sqlc.arg(identity_id);

-- name: DeleteConversationForIdentity :execrows
-- Owner-scoped hard delete (Phase 36 MUSR-01 / D-06): affects a row ONLY when the caller
-- owns it. rows-affected==0 lets the handler split 403 (a known-foreign id) from 404.
DELETE FROM aura.conversations
WHERE id = $1
  AND identity_id = $2
  AND delete_reservation IS NULL
  AND kind <> 'main';

-- name: GetConversationVersionForIdentity :one
SELECT snapshot_version
FROM aura.conversations
WHERE id = $1
  AND identity_id = $2;

-- name: ReserveConversationDeleteForIdentityIfVersion :execrows
-- Cross-process export-delete fence. This must commit before any runtime teardown.
-- Reusing the same deterministic reservation is idempotent after a process retry.
UPDATE aura.conversations
SET delete_reservation = sqlc.arg(reservation),
    delete_phase = COALESCE(delete_phase, 'reserved'),
    delete_reserved_at = COALESCE(delete_reserved_at, now())
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND snapshot_version = sqlc.arg(expected_version)
  AND (delete_reservation IS NULL OR delete_reservation = sqlc.arg(reservation))
  AND kind <> 'main';

-- name: ClaimConversationDeleteTeardown :execrows
UPDATE aura.conversations
SET delete_phase = 'teardown_started',
    delete_worker = sqlc.arg(worker),
    delete_lease_expires_at = sqlc.arg(lease_expires_at)
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND delete_reservation = sqlc.arg(reservation)
  AND delete_phase IN ('reserved', 'teardown_started')
  AND (delete_worker IS NULL
       OR delete_lease_expires_at <= sqlc.arg(now)
       OR delete_worker = sqlc.arg(worker));

-- name: ReleaseConversationDeleteLease :execrows
UPDATE aura.conversations
SET delete_worker = NULL,
    delete_lease_expires_at = NULL
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND delete_reservation = sqlc.arg(reservation)
  AND delete_worker = sqlc.arg(worker);

-- name: ListReservedConversationDeletes :many
SELECT id, identity_id, snapshot_version, delete_reservation, delete_phase, delete_reserved_at
FROM aura.conversations
WHERE delete_reservation IS NOT NULL
  AND ((delete_phase = 'reserved'
        AND delete_reserved_at <= sqlc.arg(reserved_before))
       OR (delete_phase = 'teardown_started'
           AND (delete_worker IS NULL
                OR delete_lease_expires_at <= sqlc.arg(now))))
ORDER BY delete_reserved_at, id
LIMIT sqlc.arg(batch_size);

-- name: ConversationDeleteCompleted :one
-- A reservation cannot be replaced or released after teardown starts. Once its exact
-- row is absent, the worker holding that reservation committed the terminal delete.
SELECT NOT EXISTS (
  SELECT 1
  FROM aura.conversations
  WHERE id = sqlc.arg(id)
    AND identity_id = sqlc.arg(identity_id)
    AND delete_reservation = sqlc.arg(reservation)
) AS completed;

-- name: DeleteConversationForIdentityIfReservation :execrows
DELETE FROM aura.conversations
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND delete_reservation = sqlc.arg(reservation)
  AND delete_phase = 'teardown_started'
  AND delete_worker = sqlc.arg(worker);

-- name: UpdateConversationStatusForIdentity :execrows
-- Owner-scoped status transition (archive/unarchive, Phase 36 MUSR-01 / D-06). Serves the
-- /archive + /unarchive routes; rows-affected==0 drives the handler's 403-vs-404 split.
UPDATE aura.conversations
SET status = sqlc.arg(status),
    last_active_at = now()
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND kind <> 'main';

-- name: RenameConversationForIdentity :execrows
-- Owner-scoped rename (Phase 36 MUSR-01 / D-06). rows-affected==0 drives the 403-vs-404 split.
UPDATE aura.conversations
SET title = sqlc.arg(title)
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND kind <> 'main';

-- name: UpdateConversationReasoningEffortForIdentity :execrows
-- Owner-scoped reasoning-effort persistence (Phase 37E WEBMODEL-01 / D-06): writes the
-- chosen effort symbol into the EXISTING metadata jsonb — the column exists since
-- 0005_conversations.up.sql, so NO migration is added (numbering unchanged). Mirrors
-- RenameConversationForIdentity: rows-affected==0 = the caller does NOT own the id
-- (foreign OR absent), routed through db.WithIdentityTx so the 0032 RLS owner policy
-- backstops a forgotten predicate. Parameterized jsonb_set (never string concat) — the
-- effort is a symbol validated upstream (plan 06). COALESCE seeds '{}' when metadata is
-- NULL so the first write on a metadata-less row succeeds.
UPDATE aura.conversations
SET metadata = jsonb_set(COALESCE(metadata, '{}'::jsonb), '{reasoning_effort}', to_jsonb(sqlc.arg(effort)::text), true)
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id);

-- name: InsertMainConversation :exec
-- Gives way to a second caller: ON CONFLICT leaves the transaction usable, where catching the
-- unique violation would not. The title is set so the title generator leaves it alone.
INSERT INTO aura.conversations (id, identity_id, title, kind)
VALUES ($1, $2, 'Aura', 'main')
ON CONFLICT (identity_id) WHERE kind = 'main' DO NOTHING;

-- name: GetMainConversationForIdentity :one
SELECT id, title, identity_id, created_at, last_active_at, status, model,
       total_input_tokens, total_output_tokens, total_cached_tokens,
       total_cost_usd, metadata, snapshot_version, delete_reservation,
       delete_phase, delete_reserved_at, delete_worker, delete_lease_expires_at, unpriced_turns, kind,
       seen_seq
FROM aura.conversations
WHERE identity_id = $1
  AND kind = 'main';

-- name: IsMainConversation :one
SELECT EXISTS (SELECT 1 FROM aura.conversations WHERE id = $1 AND kind = 'main') AS is_main;
