-- A dot marks a chat where Aura wrote and the person has not looked
-- (docs/superpowers/specs/2026-12-27-main-chat-and-call-design.md, section 1): the seq of the last
-- turn they had on screen, on any device.
ALTER TABLE aura.conversations ADD COLUMN seen_seq integer NOT NULL DEFAULT 0;

-- What was there before this column counts as seen.
UPDATE aura.conversations c
SET seen_seq = t.last
FROM (SELECT conversation_id, MAX(seq) AS last FROM aura.conversation_turns GROUP BY conversation_id) t
WHERE t.conversation_id = c.id;
