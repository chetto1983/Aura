-- name: InsertToolApproval :exec
INSERT INTO aura.tool_approvals (
    identity_id, conversation_id, pause_token, assistant_seq, call_index, tool_call_id, tool_name,
    source, execute_args, execute_fingerprint, review_binding, ran_note, brief, grant_tool, grant_action,
    title, recipients
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17);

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

-- name: TransitionToolApproval :execrows
-- A compare-and-set move; the Go side admits only the pairs of the state table.
UPDATE aura.tool_approvals
SET status = @to_status::text,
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
-- marks the open ones as waiting and every one as parked.
SELECT assistant_seq, tool_call_id, status FROM aura.tool_approvals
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

-- name: ListDecidedToolApprovals :many
-- The Activity panel's decided cards in [from, to). The columns are named: execute_args may hold
-- message content and the panel shows none of it. RLS scopes the read too; the identity filter is
-- the explicit predicate on top.
SELECT id, conversation_id, tool_name, brief, status, approval_scope, decided_at, title, recipients
FROM aura.tool_approvals
WHERE identity_id = @identity_id
  AND decided_at >= @from_time
  AND decided_at < @to_time
ORDER BY decided_at, id;
