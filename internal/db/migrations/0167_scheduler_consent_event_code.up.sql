-- A run's refused consent event names its refusal code. Without it, a `recipient` or `domain`
-- refusal whose arguments could not be read (no recipient, no domain on the row) read the same as
-- an `outside_consent` refusal of the subject, and a later "add to the task" would offer to add
-- the tool instead of its recipient (trial-consent minors sweep, m-t3-2).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0166 was the head.
--
-- NULL on every other kind, and on the refusals written before this migration. Adding a nullable
-- column with no default rewrites no row, so the log's append-only trigger is not involved.
ALTER TABLE aura.scheduler_task_consent_events
    ADD COLUMN code text CHECK (code IN ('outside_consent', 'recipient', 'domain'));

COMMENT ON COLUMN aura.scheduler_task_consent_events.code IS
    'For a refused event, the refusal code: outside_consent, recipient or domain. NULL otherwise.';
