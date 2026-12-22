-- A delivery report is not a reply: the follow-up it closes is kept apart, so that nothing calls it
-- answered (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0191 was the head.
ALTER TABLE aura.mail_follows DROP CONSTRAINT mail_follows_state_check;
ALTER TABLE aura.mail_follows ADD CONSTRAINT mail_follows_state_check
    CHECK (state IN ('open', 'answered', 'expired', 'dropped', 'undelivered'));
