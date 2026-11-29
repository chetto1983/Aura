-- Reverts 0163: a held call's turn reads as an ordinary result again.
ALTER TABLE aura.conversation_turns DROP COLUMN IF EXISTS held;
