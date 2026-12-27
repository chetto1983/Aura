-- One main chat per person (docs/superpowers/specs/2026-12-27-main-chat-and-call-design.md, section 1).
-- The chat is found by the unique index, never by a stored id. No backfill: it is made the first
-- time it is needed.
ALTER TABLE aura.conversations
    ADD COLUMN kind text NOT NULL DEFAULT 'chat' CHECK (kind IN ('chat', 'main'));

CREATE UNIQUE INDEX conversations_one_main_per_identity
    ON aura.conversations (identity_id) WHERE kind = 'main';
