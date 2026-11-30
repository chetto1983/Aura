-- Source: the 2026-11-29 lab VM run, where the Italian cockpit showed the English notice of a
-- round that ended with no answer. Lands at 0164, the slot after `ls internal/db/migrations/ | tail -1`
-- (0163) at landing time.
--
-- When a round ends with no answer the runner writes an assistant turn whose content is an
-- English sentence naming the reason. The model reads that sentence in its history, so it stays.
-- interrupted_reason records the same reason as a bounded code beside it, so the cockpit says it
-- in the reader's language by asking the column instead of the text. Nullable with no default,
-- like 0137 on the same table: every existing turn reads NULL and nothing is backfilled, because
-- the only record of an old turn's reason is its text, and the text is never parsed.
ALTER TABLE aura.conversation_turns
    ADD COLUMN interrupted_reason text,
    ADD CONSTRAINT conversation_turns_interrupted_reason_check CHECK (
        interrupted_reason IS NULL OR interrupted_reason IN (
            'stopped', 'timeout', 'unavailable', 'permission', 'invalid', 'internal'
        )
    );

COMMENT ON COLUMN aura.conversation_turns.interrupted_reason IS
    'Why the round behind this assistant turn ended with no answer: stopped, timeout, unavailable, permission, invalid or internal. NULL = an ordinary turn, or one that predates migration 0164.';
