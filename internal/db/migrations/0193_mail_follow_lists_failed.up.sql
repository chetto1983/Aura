-- Whether the sweep could not even list the accounts since failing_since: that clock is then about
-- the whole mail, and an account a later list lacks has not been missing for as long
-- (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md, Failures).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0192 was the head.
ALTER TABLE aura.mail_follows ADD COLUMN lists_failed boolean NOT NULL DEFAULT false;
