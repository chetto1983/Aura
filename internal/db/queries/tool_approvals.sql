-- name: InsertToolApproval :exec
INSERT INTO aura.tool_approvals (
    identity_id, conversation_id, pause_token, assistant_seq, call_index, tool_call_id, tool_name,
    source, execute_args, execute_fingerprint, review_binding, ran_note, brief, grant_tool, grant_action,
    title, recipients, message_fields
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18);

-- name: DecideToolApproval :one
-- The one-shot decision of a parked call: only a pending record moves, so a second resolve
-- matches no row. Run in the identity transaction that also resumes the pause (migration 0160's
-- trigger needs the record decided first).
UPDATE aura.tool_approvals
SET status = @to_status::text,
    approval_scope = sqlc.narg(approval_scope),
    operator_id = sqlc.narg(operator_id),
    decided_at = now(),
    finished_at = CASE WHEN @to_status::text = 'accepted' THEN NULL ELSE now() END
WHERE pause_token = @pause_token
  AND status = 'pending'
RETURNING *;

-- name: EditToolApproval :one
-- What the operator corrected in a message they accept, written in the transaction that has just
-- accepted it: the record then holds what went out. The row comes back as jsonb stored it, for the
-- caller to check against the fingerprint.
UPDATE aura.tool_approvals
SET execute_args = @execute_args,
    execute_fingerprint = @execute_fingerprint,
    operator_edits = @operator_edits,
    brief = @brief
WHERE id = @id
  AND status = 'accepted'
RETURNING *;

-- name: GetPendingMessage :one
-- The message behind a waiting card, for the editor of its text. RLS scopes the table too; the
-- identity filter is the explicit predicate on top.
SELECT message_fields, execute_args FROM aura.tool_approvals
WHERE identity_id = @identity_id
  AND pause_token = @pause_token
  AND status = 'pending'
  AND message_fields IS NOT NULL;

-- name: TransitionToolApproval :execrows
-- A compare-and-set move; the Go side admits only the pairs of the state table. failed is set by
-- the same move that ends a call, so the outcome lands with the state or not at all.
UPDATE aura.tool_approvals
SET status = @to_status::text,
    failed = @failed::boolean,
    decided_at = COALESCE(decided_at, now()),
    started_at = CASE WHEN @to_status::text = 'running' THEN now() ELSE started_at END,
    finished_at = CASE WHEN @to_status::text IN ('accepted', 'running') THEN finished_at ELSE now() END
WHERE id = @id
  AND status = @from_status::text;

-- name: ListOpenToolApprovals :many
SELECT * FROM aura.tool_approvals
WHERE identity_id = $1
  AND conversation_id = $2
  AND status IN ('pending', 'accepted', 'running')
ORDER BY assistant_seq, call_index;

-- name: ListToolApprovalCalls :many
-- Every parked call of the conversation with its state, keyed by its turn (D20): the snapshot
-- marks the open ones as waiting and every one as parked, and shows what the operator edited.
SELECT assistant_seq, tool_call_id, status, message_fields, operator_edits FROM aura.tool_approvals
WHERE identity_id = $1
  AND conversation_id = $2
ORDER BY assistant_seq, call_index;

-- name: ListToolApprovalsOfTurn :many
SELECT * FROM aura.tool_approvals
WHERE identity_id = $1
  AND conversation_id = $2
  AND assistant_seq = $3
ORDER BY call_index;

-- name: ListStaleAcceptedToolApprovals :many
SELECT * FROM aura.tool_approvals
WHERE identity_id = $1
  AND status = 'accepted'
  AND decided_at < $2
ORDER BY decided_at, id;

-- name: ListRunningToolApprovals :many
SELECT * FROM aura.tool_approvals
WHERE identity_id = $1
  AND status = 'running'
ORDER BY started_at, id;

-- name: HasToolResultAfterSeq :one
SELECT EXISTS (
    SELECT 1 FROM aura.conversation_turns
    WHERE conversation_id = $1
      AND role = 'tool'
      AND tool_call_id = sqlc.arg(tool_call_id)::text
      AND seq > sqlc.arg(after_seq)::integer
)::boolean AS committed;

-- name: SetToolApprovalScope :execrows
-- The scope that took effect for an accepted call: a session or always grant can record less
-- than the operator chose (gateway.RecordGrant), and the call's reservation reports this one.
UPDATE aura.tool_approvals
SET approval_scope = @approval_scope::text
WHERE id = @id
  AND status = 'accepted';

-- name: ListToolApprovalTitles :many
-- The words a pending card's history row will read, for Da decidere: by pause token, the token of
-- its approvals item. RLS scopes the table too; the identity filter is the explicit predicate on top.
-- subject is the start of the first field the person may change, never a writeOnly one or a recipient.
-- It is cut here because the list is polled and a body can be hundreds of kilobytes; 500 characters
-- leave the 120 the line shows after its spaces are folded, and "…" says more was cut.
SELECT pause_token, title, recipients, message_fields,
       COALESCE(left(execute_args ->> message_fields[1], 500)
           || CASE WHEN length(execute_args ->> message_fields[1]) > 500 THEN '…' ELSE '' END, '')::text AS subject
FROM aura.tool_approvals
WHERE identity_id = @identity_id
  AND pause_token = ANY(@pause_tokens::uuid[]);

-- name: ListDecidedToolApprovals :many
-- The Activity panel's decided cards in [from, to). The columns are named: execute_args is the raw
-- call, unmasked, and is never read here. What the panel shows of the arguments is the card's own
-- rendering, writeOnly values masked, kept in the card's pause (resume_context); a pause purged by
-- the operator (CleanupResumedOlderThan) leaves NULL and the panel falls back to the brief. RLS
-- scopes both tables too; the identity filters are the explicit predicates on top.
SELECT ta.id, ta.conversation_id, ta.tool_name, ta.brief, ta.status, ta.approval_scope, ta.decided_at,
       ta.title, ta.recipients, ta.failed, ta.message_fields, ta.operator_edits, ps.resume_context
FROM aura.tool_approvals ta
LEFT JOIN aura.paused_states ps
  ON ps.token = ta.pause_token
 AND ps.identity_id = ta.identity_id
WHERE ta.identity_id = @identity_id
  AND ta.decided_at >= @from_time
  AND ta.decided_at < @to_time
ORDER BY ta.decided_at, ta.id;
