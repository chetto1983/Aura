-- The operator is told once about each agent_job 0166 paused for its consent, and the consent
-- log records it as an upgrade_notified event (source 'upgrade', actor 'aura'): a notice is owed
-- while the task has an upgraded_paused event, no upgrade_notified event, and is still paused for
-- 'consent' (spec docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md,
-- narrowed 2026-12-03).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0169 was the head.
--
-- 0165 declared the kind CHECK inline, so Postgres named it <table>_<column>_check. Widening a
-- CHECK validates the rows already there, which all hold one of the older kinds; no row is
-- rewritten, so the log's append-only trigger is not involved.
ALTER TABLE aura.scheduler_task_consent_events
    DROP CONSTRAINT scheduler_task_consent_events_kind_check;
ALTER TABLE aura.scheduler_task_consent_events
    ADD CONSTRAINT scheduler_task_consent_events_kind_check CHECK (kind IN
        ('granted', 'added', 'suspended', 'reapproved', 'refused', 'upgraded_paused', 'upgrade_notified'));

COMMENT ON TABLE aura.scheduler_task_consent_events IS
    'Append-only audit of a scheduled task''s consent: grants, additions, suspensions, re-approvals, refusals, upgrade pauses and their notices.';
