-- The D-06/D-07/D-08 durable steer/delegation-result queue. Push and Drain satisfy a
-- LOCKED interface contract (Push(conv, source, text string) error /
-- Drain(conv string) []Message) that carries neither an identity nor a context.Context,
-- so identity is derived from conv via aura.conversation_owner() (migration 0103) rather
-- than set as an RLS session variable -- see that migration's header for why. The sweep
-- (ListDueSteerRows / MarkSteerRowExpired) DOES have an identity in hand per row (the
-- row's own identity_id column), so its conversation-trace write runs inside
-- db.WithIdentityTx exactly like every other identity-scoped write in the tree.

-- name: PushSteerRow :execrows
-- Guarded insert: 0 rows affected means EITHER conv has no resolvable owner (an unknown
-- or not-yet-created conversation_id -- Go maps this to a wiring error, never silently)
-- OR the (identity, conv) queue is already at cap (Go maps this to steer.ErrQueueFull,
-- preserving the pre-Postgres Inbox's exact per-conversation Max semantic, D-11's
-- catalogue-vs-behavior drift guard). The two are disambiguated in Go by a second,
-- cheap owner-only probe (conversationOwner) only when execrows is 0 -- never a second
-- round trip on the (overwhelmingly common) success path.
WITH owner AS (
    SELECT aura.conversation_owner(sqlc.arg(conversation_id)) AS identity_id
), capacity AS (
    SELECT count(*) AS n
    FROM aura.steer_queue q, owner
    WHERE q.conversation_id = sqlc.arg(conversation_id)
      AND q.identity_id = owner.identity_id
      AND q.drained_at IS NULL
      AND q.expired_at IS NULL
      AND (q.expires_at IS NULL OR q.expires_at > now())
), existing_delivery AS (
    SELECT 1
    FROM aura.steer_queue q, owner
    WHERE q.identity_id = owner.identity_id
      AND q.conversation_id = sqlc.arg(conversation_id)
      AND sqlc.narg(delivery_key)::text IS NOT NULL
      AND q.delivery_key = sqlc.narg(delivery_key)::text
)
INSERT INTO aura.steer_queue (
    identity_id, conversation_id, kind, source, body, expires_at, fanout_key, delivery_key,
    target_worker_id, target_run_id
)
SELECT owner.identity_id, sqlc.arg(conversation_id), sqlc.arg(kind), sqlc.arg(source),
       sqlc.arg(body), sqlc.narg(expires_at), sqlc.narg(fanout_key), sqlc.narg(delivery_key),
       sqlc.narg(target_worker_id), sqlc.narg(target_run_id)
FROM owner, capacity
WHERE owner.identity_id IS NOT NULL
  AND (sqlc.narg(expected_identity_id)::uuid IS NULL OR owner.identity_id = sqlc.narg(expected_identity_id)::uuid)
  AND (capacity.n < sqlc.arg(max_queue)::int OR EXISTS (SELECT 1 FROM existing_delivery))
ON CONFLICT (identity_id, conversation_id, delivery_key) WHERE delivery_key IS NOT NULL
DO UPDATE SET delivery_key = EXCLUDED.delivery_key;

-- name: ConversationOwner :one
-- The disambiguation probe PushSteerRow's Go caller runs only when execrows was 0:
-- NULL means "conv has no resolvable owner" (ErrConversationUnknown-shaped wiring
-- error); a non-NULL result together with a 0-row insert means the queue was full
-- (steer.ErrQueueFull).
SELECT aura.conversation_owner(sqlc.arg(conversation_id))::uuid AS identity_id;

-- name: DrainSteerRows :many
-- The drain IS the claim (the same conditional-update-as-idempotency-key idiom as
-- MarkPausedStateResumed, not a second concurrency story): FOR UPDATE serializes two
-- concurrent Drain calls for the SAME conversation_id rather than racing them, so the
-- second sees zero remaining undrained rows once the first commits -- disjoint sets by
-- construction, matching the in-memory Inbox's mutex-guarded exact-once semantic.
-- identity_id = owner.identity_id is defense in depth (T-51-07): every row for a given
-- conv is written with that conv's TRUE owner by PushSteerRow, so this can only ever
-- exclude a row in the event of data that did not come through Push.
WITH owner AS (
    SELECT aura.conversation_owner(sqlc.arg(conversation_id)) AS identity_id
), candidates AS (
    SELECT q.id
    FROM aura.steer_queue q, owner
    WHERE q.conversation_id = sqlc.arg(conversation_id)
      AND q.identity_id = owner.identity_id
      AND (sqlc.narg(expected_identity_id)::uuid IS NULL OR owner.identity_id = sqlc.narg(expected_identity_id)::uuid)
      AND q.target_run_id IS NOT DISTINCT FROM sqlc.narg(target_run_id)::text
      AND q.drained_at IS NULL
      AND q.expired_at IS NULL
      AND (q.expires_at IS NULL OR q.expires_at > now())
    ORDER BY q.created_at, q.id
    FOR UPDATE
), drained AS (
    UPDATE aura.steer_queue q
    SET drained_at = now()
    FROM candidates c
    WHERE q.id = c.id
    RETURNING q.*
)
SELECT * FROM drained ORDER BY created_at, id;

-- name: ListDueSteerRows :many
-- Unscoped by identity (aura.steer_queue carries no RLS, migration 0103): the sweep is a
-- system-wide background job, not a per-identity request, exactly like
-- ListExpiredPendingApprovals's own cross-tenant caller shape but WITHOUT that method's
-- per-identity enumeration loop -- each returned row already carries its own
-- identity_id, so the Go sweep opens ONE identity-scoped transaction per row rather than
-- one unscoped pass per known identity.
SELECT * FROM aura.steer_queue
WHERE drained_at IS NULL
  AND expired_at IS NULL
  AND expires_at IS NOT NULL
  AND expires_at <= sqlc.arg(cutoff)::timestamptz
ORDER BY expires_at, id
LIMIT sqlc.arg(row_limit);

-- name: MarkSteerRowExpired :execrows
-- WHERE ... AND expired_at IS NULL is the idempotency gate: a second sweep pass over an
-- already-expired row affects 0 rows rather than re-writing a duplicate conversation
-- trace (D-07's "the sweep is idempotent").
UPDATE aura.steer_queue
SET expired_at = now(), expiry_reason = sqlc.arg(expiry_reason)
WHERE id = sqlc.arg(id)
  AND identity_id = sqlc.arg(identity_id)
  AND expired_at IS NULL;

-- name: ListUnnudgedDelegationResults :many
-- Plan 51-10's absent-operator leg: delegation_result rows the operator never drained
-- (drained_at IS NULL), not expired, not already nudged, past the nudge grace window.
-- A drained row is EXCLUDED by construction (the operator already received it inside a
-- turn -- D-04 -- so nudging it would tell them twice). Unscoped by identity like
-- ListDueSteerRows (aura.steer_queue carries no RLS, migration 0103): a system-wide
-- sweep, not a per-identity request -- each returned row carries its own identity_id.
SELECT * FROM aura.steer_queue
WHERE kind = 'delegation_result'
  AND fanout_key IS NOT NULL
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND nudged_at IS NULL
  AND created_at < sqlc.arg(cutoff)::timestamptz
ORDER BY created_at, id
LIMIT sqlc.arg(row_limit);

-- name: ListPendingDelegationResults :many
-- A phone notification does not consume the coordinator's saved input.
SELECT s.* FROM aura.steer_queue s
WHERE s.identity_id = sqlc.arg(identity_id)
  AND kind = 'delegation_result'
  AND fanout_key IS NOT NULL
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND (expires_at IS NULL OR expires_at > now())
  AND EXISTS (
    SELECT 1 FROM aura.ingestion_jobs registered
    WHERE registered.identity_id = s.identity_id
      AND registered.job_type = 'swarm_delegation'
      AND registered.payload->>'fanout_key' = s.fanout_key
      AND registered.payload->>'wake_parent' = 'true'
  )
  AND NOT EXISTS (
    SELECT 1 FROM aura.ingestion_jobs j
    WHERE j.identity_id = s.identity_id
      AND j.job_type = 'swarm_delegation'
      AND j.payload->>'fanout_key' = s.fanout_key
      AND j.status IN ('queued', 'running', 'awaiting_input')
  )
ORDER BY created_at, id
LIMIT sqlc.arg(row_limit);

-- name: MarkFanoutNudged :many
-- The conditional UPDATE is the claim-before-push idempotency key for one complete
-- (identity, fanout_key) set. RETURNING tells the caller which rows THIS pass won: two
-- concurrent sweep passes over the SAME complete fan-out race for the SAME set of
-- unclaimed rows, and the loser's UPDATE matches zero of them (every row already has
-- nudged_at set by the winner), so it returns an empty result and sends nothing.
-- Returning the complete delivery inputs is load-bearing: a sibling result can be
-- inserted after the sweep's candidate SELECT but before this UPDATE. The claim sees
-- and marks that late row, so the renderer must use this atomic result set rather than
-- its stale pre-claim snapshot or the late report is permanently omitted.
UPDATE aura.steer_queue
SET nudged_at = now()
WHERE identity_id = sqlc.arg(identity_id)
  AND fanout_key = sqlc.arg(fanout_key)
  AND nudged_at IS NULL
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND (expires_at IS NULL OR expires_at > now())
RETURNING id, identity_id, conversation_id, body, fanout_key;

-- name: HoldSteerRows :execrows
-- Holds the conversation's queued rows behind an open parked turn: a NULL expires_at never
-- expires (the sweep skips it, Drain and the nudge queries read it as live), so a steer
-- waits for the turn to close instead of lapsing while the operator decides. A worker's row
-- is never held: its own runner reads its expiry (worker.go).
UPDATE aura.steer_queue
SET expires_at = NULL
WHERE conversation_id = sqlc.arg(conversation_id)
  AND identity_id = aura.conversation_owner(sqlc.arg(conversation_id))
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND target_worker_id IS NULL
  AND expires_at IS NOT NULL;

-- name: ReleaseSteerRows :execrows
-- Gives the conversation's held rows their kind's TTL back, counted from now. A kind with no
-- expiry was NULL from its push and is passed NULL here, so it stays NULL.
UPDATE aura.steer_queue
SET expires_at = CASE kind WHEN 'steer' THEN sqlc.narg(steer_expires_at)::timestamptz
                           ELSE sqlc.narg(delegation_result_expires_at)::timestamptz END
WHERE conversation_id = sqlc.arg(conversation_id)
  AND identity_id = aura.conversation_owner(sqlc.arg(conversation_id))
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND target_worker_id IS NULL
  AND expires_at IS NULL
  AND ((kind = 'steer' AND sqlc.narg(steer_expires_at)::timestamptz IS NOT NULL)
    OR (kind = 'delegation_result' AND sqlc.narg(delegation_result_expires_at)::timestamptz IS NOT NULL));

-- name: ConversationHasOpenToolApproval :one
-- Whether a parked call of the conversation is still pending, accepted or running. Run in the
-- row owner's identity transaction: aura.tool_approvals is RLS'd.
SELECT EXISTS (
    SELECT 1 FROM aura.tool_approvals
    WHERE conversation_id = sqlc.arg(conversation_id)::uuid
      AND status IN ('pending', 'accepted', 'running')
)::boolean AS open;
