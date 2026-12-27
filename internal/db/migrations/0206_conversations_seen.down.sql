-- The tasks 0206 took out of their "⏰" chats stay out: nothing keeps which chat each one had.
ALTER TABLE aura.conversations DROP COLUMN seen_seq;
