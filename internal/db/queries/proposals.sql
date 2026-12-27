-- name: SeeProposals :one
-- The page was opened: the person's row, made by their first opening.
INSERT INTO aura.proposals (identity_id, seen_at) VALUES (@identity_id, @seen_at)
ON CONFLICT (identity_id) DO UPDATE SET seen_at = EXCLUDED.seen_at
RETURNING *;

-- name: GetProposals :one
SELECT * FROM aura.proposals WHERE identity_id = @identity_id;

-- name: LockProposals :one
-- A look that ends while the person sets a proposal aside: each waits for the other's write.
SELECT * FROM aura.proposals WHERE identity_id = @identity_id FOR UPDATE;

-- name: SaveProposals :exec
UPDATE aura.proposals SET items = @items, gone = @gone, looked_at = @looked_at
WHERE identity_id = @identity_id;

-- name: MarkProposalsLooked :exec
-- A look that left nothing usable is over too, and the last proposals stay.
UPDATE aura.proposals SET looked_at = @looked_at WHERE identity_id = @identity_id;

-- name: ListRecentChats :many
-- The cockpit chats the person wrote in since then, with their last words and the last answer. A
-- conversation a scheduled task opened holds no turn of theirs, and a Telegram thread's id is the
-- account's UUIDv5.
SELECT COALESCE(c.title, '')::text AS title, asked.content::text AS asked,
       COALESCE(answered.content, '')::text AS answered
FROM aura.conversations c
JOIN LATERAL (
    SELECT left(COALESCE(t.content, ''), 400) AS content, t.created_at
    FROM aura.conversation_turns t
    WHERE t.conversation_id = c.id AND t.role = 'user'
    ORDER BY t.seq DESC LIMIT 1
) asked ON asked.created_at > @since::timestamptz
LEFT JOIN LATERAL (
    SELECT left(t.content, 400) AS content
    FROM aura.conversation_turns t
    WHERE t.conversation_id = c.id AND t.role = 'assistant' AND t.tool_calls IS NULL AND t.content <> ''
    ORDER BY t.seq DESC LIMIT 1
) answered ON true
WHERE c.identity_id = @identity_id AND c.status = 'active' AND c.last_active_at > @since::timestamptz
  AND substring(c.id::text FROM 15 FOR 1) <> '5'
ORDER BY asked.created_at DESC
LIMIT 10;
