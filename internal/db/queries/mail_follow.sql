-- name: LockMailFollows :exec
-- Holds one identity's follows until the transaction ends, so the open-row cap is counted and
-- filled by one writer at a time.
SELECT pg_advisory_xact_lock(hashtextextended('aura.mail_follows:' || sqlc.arg(identity_id)::text, 0));

-- name: CountOtherOpenMailFollows :one
-- The open follow-ups other than this conversation's, which an upsert does not add to.
SELECT count(*) FROM aura.mail_follows
WHERE identity_id = @identity_id AND state = 'open'
  AND NOT (account = @account AND thread_id = @thread_id);

-- name: UpsertMailFollow :one
-- Following a conversation again reopens it with the new anchor and deadline. line_at never moves
-- back, so a reply already told is not told twice.
INSERT INTO aura.mail_follows (
    identity_id, account, thread_id, anchor_id, counterpart, subject, anchor_at, line_at, deadline,
    origin_conversation_id
) VALUES (
    @identity_id, @account, @thread_id, @anchor_id, @counterpart, @subject, @anchor_at, @line_at,
    @deadline, sqlc.narg(origin_conversation_id)
)
ON CONFLICT (identity_id, account, thread_id) DO UPDATE SET
    anchor_id = EXCLUDED.anchor_id, counterpart = EXCLUDED.counterpart, subject = EXCLUDED.subject,
    anchor_at = EXCLUDED.anchor_at, line_at = GREATEST(aura.mail_follows.line_at, EXCLUDED.line_at),
    deadline = EXCLUDED.deadline, state = 'open', changed_at = now(),
    origin_conversation_id = COALESCE(EXCLUDED.origin_conversation_id, aura.mail_follows.origin_conversation_id)
RETURNING *;

-- name: ListMailFollows :many
-- The open follow-ups by deadline, then those closed after closed_since, the latest first.
SELECT * FROM aura.mail_follows
WHERE identity_id = @identity_id AND (state = 'open' OR changed_at > @closed_since)
ORDER BY (state <> 'open'), CASE WHEN state = 'open' THEN deadline END, changed_at DESC, id;

-- name: TransitionMailFollow :execrows
-- A compare-and-swap on the state. A NULL deadline or line_at leaves the column as it is.
UPDATE aura.mail_follows SET
    state = @to_state, changed_at = now(),
    deadline = COALESCE(sqlc.narg(deadline), deadline),
    line_at = GREATEST(line_at, sqlc.narg(line_at))
WHERE identity_id = @identity_id AND id = @id AND state = @from_state;
