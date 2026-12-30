-- The D-06/D-07/D-08 durable queue of steers and of ended jobs' results. Push and Drain satisfy a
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
-- round trip on the (overwhelmingly common) success path. A job's result takes no place in
-- the cap: the person may write while results wait.
WITH owner AS (
    SELECT aura.conversation_owner(sqlc.arg(conversation_id)) AS identity_id
), capacity AS (
    SELECT count(*) AS n
    FROM aura.steer_queue q, owner
    WHERE q.conversation_id = sqlc.arg(conversation_id)
      AND q.identity_id = owner.identity_id
      AND q.kind = 'steer'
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
    identity_id, conversation_id, kind, source, body, expires_at, delivery_key,
    target_worker_id, target_run_id
)
SELECT owner.identity_id, sqlc.arg(conversation_id), 'steer', sqlc.arg(source),
       sqlc.arg(body), sqlc.narg(expires_at), sqlc.narg(delivery_key),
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
-- A job's result is not a steer: a running answer leaves it alone, and the job's own answer
-- takes it (ListJobResults).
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
      AND q.kind = 'steer'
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
WHERE kind = 'steer'
  AND drained_at IS NULL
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

-- name: HoldSteerRows :execrows
-- Holds the conversation's queued steers behind an open parked turn: a NULL expires_at never
-- expires (the sweep skips it, Drain reads it as live), so a steer waits for the turn to close
-- instead of lapsing while the operator decides. A worker's row is never held: its own runner
-- reads its expiry (worker.go).
UPDATE aura.steer_queue
SET expires_at = NULL
WHERE conversation_id = sqlc.arg(conversation_id)
  AND identity_id = aura.conversation_owner(sqlc.arg(conversation_id))
  AND kind = 'steer'
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND target_worker_id IS NULL
  AND expires_at IS NOT NULL;

-- name: ReleaseSteerRows :execrows
-- Gives the conversation's held steers their time to live back, counted from now.
UPDATE aura.steer_queue
SET expires_at = sqlc.arg(expires_at)::timestamptz
WHERE conversation_id = sqlc.arg(conversation_id)
  AND identity_id = aura.conversation_owner(sqlc.arg(conversation_id))
  AND kind = 'steer'
  AND drained_at IS NULL
  AND expired_at IS NULL
  AND target_worker_id IS NULL
  AND expires_at IS NULL;

-- name: PushJobResult :exec
-- A worker's report waits here until its job's answer is stored: no cap and no expiry, because
-- this row is the only thing that brings the result to the person. The owner is the job's own,
-- so a report outlives a chat deleted meanwhile.
INSERT INTO aura.steer_queue (identity_id, conversation_id, kind, source, body, fanout_key, delivery_key)
VALUES (sqlc.arg(identity_id), sqlc.arg(conversation_id), 'delegation_result', sqlc.arg(source),
        sqlc.arg(body), sqlc.arg(fanout_key)::text, sqlc.arg(delivery_key)::text)
ON CONFLICT (identity_id, conversation_id, delivery_key) WHERE delivery_key IS NOT NULL DO NOTHING;

-- name: ListEndedJobs :many
-- The person's jobs whose answer is owed: a result waits, and no worker of the job is still at
-- work or waits for an answer. Run in the identity's transaction, for the jobs' row security.
SELECT s.conversation_id, s.fanout_key::text AS fanout_key
FROM aura.steer_queue s
WHERE s.identity_id = sqlc.arg(identity_id)
  AND s.kind = 'delegation_result'
  AND s.drained_at IS NULL
  AND s.expired_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM aura.ingestion_jobs j
    WHERE j.identity_id = s.identity_id
      AND j.job_type = 'swarm_delegation'
      AND j.payload->>'fanout_key' = s.fanout_key
      AND j.status IN ('queued', 'running', 'awaiting_input')
  )
GROUP BY s.conversation_id, s.fanout_key
ORDER BY min(s.created_at), s.fanout_key
LIMIT sqlc.arg(row_limit);

-- name: ListJobResults :many
SELECT body FROM aura.steer_queue
WHERE identity_id = sqlc.arg(identity_id)
  AND conversation_id = sqlc.arg(conversation_id)
  AND fanout_key = sqlc.arg(fanout_key)::text
  AND kind = 'delegation_result'
  AND drained_at IS NULL
  AND expired_at IS NULL
ORDER BY created_at, id;

-- name: DrainJobResults :execrows
-- Runs once the job's answer is stored. The rows it takes are its idempotency key: the phone is
-- told in the same transaction, and only by the caller that took some.
UPDATE aura.steer_queue
SET drained_at = now()
WHERE identity_id = sqlc.arg(identity_id)
  AND conversation_id = sqlc.arg(conversation_id)
  AND fanout_key = sqlc.arg(fanout_key)::text
  AND kind = 'delegation_result'
  AND drained_at IS NULL
  AND expired_at IS NULL;

-- name: ConversationHasOpenToolApproval :one
-- Whether a parked call of the conversation is still pending, accepted or running. Run in the
-- row owner's identity transaction: aura.tool_approvals is RLS'd.
SELECT EXISTS (
    SELECT 1 FROM aura.tool_approvals
    WHERE conversation_id = sqlc.arg(conversation_id)::uuid
      AND status IN ('pending', 'accepted', 'running')
)::boolean AS open;
