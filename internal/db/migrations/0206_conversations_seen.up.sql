-- A dot marks a chat where Aura wrote and the person has not looked
-- (docs/superpowers/specs/2026-12-27-main-chat-and-call-design.md, section 1): the seq of the last
-- turn they had on screen, on any device.
ALTER TABLE aura.conversations ADD COLUMN seen_seq integer NOT NULL DEFAULT 0;

-- What was there before this column counts as seen.
UPDATE aura.conversations c
SET seen_seq = t.last
FROM (SELECT conversation_id, MAX(seq) AS last FROM aura.conversation_turns GROUP BY conversation_id) t
WHERE t.conversation_id = c.id;

-- The chats the scheduler opened for a task ("⏰ …") stay to be read, but nothing is told there any
-- more: their live tasks lose them, and move to the person's main chat at the next run
-- (internal/cron/task_home.go). A task that waits for an approval keeps its chat, where its card is
-- closed, and a quiet job the one it works in.
UPDATE aura.scheduler_tasks t
SET origin_conversation_id = NULL, updated_at = now()
FROM aura.conversations c
WHERE c.id = t.origin_conversation_id
  AND c.title LIKE '⏰ %'
  AND t.status IN ('active', 'paused')
  AND t.kind NOT IN ('memory_tidy', 'proposals');
