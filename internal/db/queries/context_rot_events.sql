-- name: InsertContextRotEvent :exec
INSERT INTO aura.context_rot_events (
    conversation_id, action, pairs_dropped, tokens_before, tokens_after
) VALUES ($1, $2, $3, $4, $5);

-- name: ListContextRotEvents :many
-- The newest summary that failed and still counts, which is all the cockpit asks: nothing from before the
-- chat's last summary or its last /clear, which put what failed then behind the chat.
-- A summary on one branch speaks for all of them.
SELECT e.ts, e.conversation_id, e.action, e.pairs_dropped, e.tokens_before, e.tokens_after
FROM aura.context_rot_events e
WHERE e.conversation_id = $1
  AND e.action = 'compaction_failed_hard_drop' AND e.pairs_dropped > 0
  AND e.ts > COALESCE(GREATEST(
      (SELECT MAX(c.updated_at) FROM aura.conversation_compactions c WHERE c.conversation_id = e.conversation_id),
      (SELECT (v.metadata->'cleared'->>'at')::timestamptz FROM aura.conversations v WHERE v.id = e.conversation_id)
  ), '-infinity')
ORDER BY e.ts DESC
LIMIT 1;
