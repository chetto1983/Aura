-- When the sweep first failed to read a follow-up's account, NULL while it reads: an outage is told
-- after an hour (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md, Failures).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0190 was the head.
ALTER TABLE aura.mail_follows ADD COLUMN failing_since timestamptz;
