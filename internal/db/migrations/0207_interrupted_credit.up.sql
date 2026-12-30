-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0206 was the head.
--
-- A model account with no credit left ends a round with a reason of its own: "the provider rejected the
-- request" told nobody to top it up (lab VM, 2026-12-30).
ALTER TABLE aura.conversation_turns
    DROP CONSTRAINT conversation_turns_interrupted_reason_check,
    ADD CONSTRAINT conversation_turns_interrupted_reason_check CHECK (
        interrupted_reason IS NULL OR interrupted_reason IN (
            'stopped', 'timeout', 'unavailable', 'permission', 'credit', 'invalid', 'internal'
        )
    );

COMMENT ON COLUMN aura.conversation_turns.interrupted_reason IS
    'Why the round behind this assistant turn ended with no answer: stopped, timeout, unavailable, permission, credit, invalid or internal. NULL = an ordinary turn, or one that predates migration 0164.';
