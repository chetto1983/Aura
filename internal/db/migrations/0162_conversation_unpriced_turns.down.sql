-- Reverts 0162: the total no longer says which turns it leaves out.
ALTER TABLE aura.conversations DROP COLUMN IF EXISTS unpriced_turns;
