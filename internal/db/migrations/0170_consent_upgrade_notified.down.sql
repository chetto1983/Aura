-- Reverse 0170: the upgrade_notified events go, then the kind leaves the CHECK as 0165 made it.
-- The log's append-only trigger refuses a DELETE while the task row exists, for the table's owner
-- too, so the down lifts it around this one DELETE. A start after the down owes the notices again.
ALTER TABLE aura.scheduler_task_consent_events
    DISABLE TRIGGER scheduler_task_consent_events_no_update_delete;
DELETE FROM aura.scheduler_task_consent_events WHERE kind = 'upgrade_notified';
ALTER TABLE aura.scheduler_task_consent_events
    ENABLE TRIGGER scheduler_task_consent_events_no_update_delete;

ALTER TABLE aura.scheduler_task_consent_events
    DROP CONSTRAINT scheduler_task_consent_events_kind_check;
ALTER TABLE aura.scheduler_task_consent_events
    ADD CONSTRAINT scheduler_task_consent_events_kind_check CHECK (kind IN
        ('granted', 'added', 'suspended', 'reapproved', 'refused', 'upgraded_paused'));

COMMENT ON TABLE aura.scheduler_task_consent_events IS
    'Append-only audit of a scheduled task''s consent: grants, additions, suspensions, re-approvals, refusals and upgrade pauses.';
