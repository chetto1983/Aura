-- Reverts 0207: a round ended by an empty account reads as a rejected request again.
UPDATE aura.conversation_turns SET interrupted_reason = 'invalid' WHERE interrupted_reason = 'credit';

ALTER TABLE aura.conversation_turns
    DROP CONSTRAINT conversation_turns_interrupted_reason_check,
    ADD CONSTRAINT conversation_turns_interrupted_reason_check CHECK (
        interrupted_reason IS NULL OR interrupted_reason IN (
            'stopped', 'timeout', 'unavailable', 'permission', 'invalid', 'internal'
        )
    );

COMMENT ON COLUMN aura.conversation_turns.interrupted_reason IS
    'Why the round behind this assistant turn ended with no answer: stopped, timeout, unavailable, permission, invalid or internal. NULL = an ordinary turn, or one that predates migration 0164.';
