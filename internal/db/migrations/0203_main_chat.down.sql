-- The main chats stay, as ordinary chats titled Aura.
DROP INDEX aura.conversations_one_main_per_identity;
ALTER TABLE aura.conversations DROP COLUMN kind;
