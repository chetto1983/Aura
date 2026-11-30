-- Reverts 0164: an interrupted round's turn is read by its English content alone again.
ALTER TABLE aura.conversation_turns DROP COLUMN IF EXISTS interrupted_reason;
